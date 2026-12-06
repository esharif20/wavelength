// Package tailor calls the tailor service's POST /parse, which turns a CV
// .tex into bullets and profile fields without running TeX.
package tailor

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/esharif20/wavelength/services/api/internal/store"
)

// ErrInvalid wraps a 400 from tailor: the .tex could not be parsed.
var ErrInvalid = errors.New("tailor: invalid cv")

// ErrNotFound is a 404 from /render: tailor has no such tailoring.
var ErrNotFound = errors.New("tailor: not found")

// ErrBudget is a 429 from /cover/stream: the daily model budget is spent.
var ErrBudget = errors.New("tailor: budget exhausted")

// ErrLetters is a 429 from /cover/stream whose code is "letters": today's letters are used (Cover v3).
var ErrLetters = fmt.Errorf("%w: letters", ErrBudget)

// LettersError is ErrLetters with the day's allowance, for the owner's "15 of 15 letters used".
type LettersError struct{ Limit int }

func (e LettersError) Error() string { return ErrLetters.Error() }
func (e LettersError) Unwrap() error { return ErrLetters }

// ErrUnavailable is a 502 or 503 from /cover/stream: the model is down or
// another run holds the job; the caller may try again.
var ErrUnavailable = errors.New("tailor: model unavailable")

type Parsed struct {
	Bullets    []store.Bullet `json:"bullets"`
	Skills     []string       `json:"skills"`
	Seniority  string         `json:"seniority"`
	Locations  []string       `json:"locations"`
	VisaNeeded *bool          `json:"visa_needed"`
	// TargetRole is a title from the CV's role lines (JR-43); nil if none.
	TargetRole *string `json:"target_role"`
}

type Client struct {
	URL  string
	HTTP *http.Client
	// Stream carries /cover/stream. It must have no whole-request timeout
	// (the HTTP client's would cut a long generation); the caller's ctx
	// bounds it. Nil means HTTP.
	Stream *http.Client
}

// CoverRequest asks for a cover note; Prefix is text the note must begin with.
type CoverRequest struct {
	UID     string           `json:"uid"`
	EventID string           `json:"event_id"`
	Dials   store.CoverDials `json:"dials"`
	Prefix  string           `json:"prefix"`
	// Mode is note (default), prefetch, sentence (rewrite one sentence between Prefix and After) or
	// restore (store Prefix as the note, no model call).
	Mode  string `json:"mode,omitempty"`
	After string `json:"after,omitempty"`
	Fresh bool   `json:"fresh,omitempty"`
	// Lean (cover v3 C2+C3): the paragraph to rewrite, the job axis and the pull (-1 to 1).
	Para string  `json:"para,omitempty"`
	Axis int     `json:"axis"`
	Pull float64 `json:"pull,omitempty"`
	// Aim (cover v4): the evidence the span is rewritten with ("bullet:<id>" or "fact:<n>").
	Evidence string `json:"evidence,omitempty"`
	// Prefer (cover v4, the bar #7): bullet ids the owner chose in earlier letters.
	Prefer []string `json:"prefer,omitempty"`
	// Plan (cover v4 D1): the owner's outline, one entry per body paragraph.
	Plan []PlanPara `json:"plan,omitempty"`
	// Themes (cover v4 F emphasis): the owner's highlighted spans.
	Themes []Theme `json:"themes,omitempty"`
	// Fast (cover v5): a first draft on Cerebras when the day's letters are spent; never a letter.
	Fast bool `json:"fast,omitempty"`
	// Locked (cover v7 select): sentences a selection never rewrites.
	Locked []string `json:"locked,omitempty"`
	// Spaceship parity: key phrases (the keyword in [brackets]) and controls a note continuation is steered with.
	Leads    []Lead    `json:"leads,omitempty"`
	Controls []Control `json:"controls,omitempty"`
}

// Lead is a key phrase the next words depend on, with its keyword.
type Lead struct {
	Phrase  string `json:"phrase"`
	Keyword string `json:"keyword"`
	// Source (cover feel 2): "letter" (the default when empty), "ad" (a phrase selected in the job ad) or "cv" (a CV
	// evidence line).
	Source string `json:"source,omitempty"`
}

// Control is one steering knob: a dimension, its value and a strength (slight, moderate or strong).
type Control struct {
	Dimension string `json:"dimension"`
	Value     string `json:"value"`
	Strength  string `json:"strength"`
}

// CoverStream starts a cover note generation and returns the SSE body. The
// caller closes it; closing early cancels generation in tailor.
func (c *Client) CoverStream(ctx context.Context, cr CoverRequest) (io.ReadCloser, error) {
	body, _ := json.Marshal(cr)
	req, err := http.NewRequestWithContext(ctx, "POST", c.URL+"/cover/stream", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	hc := c.Stream
	if hc == nil {
		hc = c.HTTP
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == 200 {
		return resp.Body, nil
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case 404:
		return nil, ErrNotFound
	case 429:
		var e struct {
			Code  string `json:"code"`
			Limit int    `json:"limit"`
		}
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		if json.Unmarshal(b, &e) == nil && e.Code == "letters" {
			return nil, LettersError{Limit: e.Limit}
		}
		if e.Code == "fast_unavailable" {
			return nil, ErrFastSpent
		}
		return nil, ErrBudget
	case 502, 503:
		return nil, ErrUnavailable
	case 400, 422:
		var e struct {
			Message string `json:"message"`
		}
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		_ = json.Unmarshal(b, &e)
		return nil, fmt.Errorf("%w: %s", ErrInvalid, e.Message)
	}
	return nil, fmt.Errorf("tailor /cover/stream: HTTP %d", resp.StatusCode)
}

// WarmCover asks the tailor to build its model clients and open its connections, so the first rewrite after the
// Cover tab opens does not pay for them (cover-budget: 4.3 s on the first stream of a fresh process).
func (c *Client) WarmCover(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, "GET", c.URL+"/warm", nil)
	if err != nil {
		return err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("tailor /warm: HTTP %d", resp.StatusCode)
	}
	return nil
}

// CoverResearch asks the tailor to start the company search for a job the owner opened (cached 7 days), so the
// Cover's first word does not wait for it. The tailor answers at once with its state: started, running, cached,
// cap or none.
func (c *Client) CoverResearch(ctx context.Context, uid, eventID string) (string, error) {
	body, _ := json.Marshal(map[string]string{"uid": uid, "event_id": eventID})
	req, err := http.NewRequestWithContext(ctx, "POST", c.URL+"/cover/research", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("tailor /cover/research: HTTP %d", resp.StatusCode)
	}
	var out struct {
		State string `json:"state"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<10)).Decode(&out); err != nil {
		return "", err
	}
	return out.State, nil
}

// CoverCheck runs the claim check over a letter written elsewhere (JR-52).
func (c *Client) CoverCheck(ctx context.Context, uid, eventID, text string) ([]store.SentenceCheck, error) {
	body, _ := json.Marshal(map[string]string{"uid": uid, "event_id": eventID, "text": text})
	req, err := http.NewRequestWithContext(ctx, "POST", c.URL+"/cover/check", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case 200:
		var out struct {
			Checks []store.SentenceCheck `json:"checks"`
		}
		if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&out); err != nil {
			return nil, fmt.Errorf("tailor /cover/check: %w", err)
		}
		return out.Checks, nil
	case 404:
		return nil, ErrNotFound
	case 429:
		return nil, ErrBudget
	case 502, 503:
		return nil, ErrUnavailable
	case 400, 422:
		return nil, fmt.Errorf("%w: the letter is 1 to 8000 characters", ErrInvalid)
	}
	return nil, fmt.Errorf("tailor /cover/check: HTTP %d", resp.StatusCode)
}

// CoverAxes is the job's steering axes and where `text` sits on each (cover v3 C2+C3): tailor's JSON as it is.
// The embedder only, no model call.
func (c *Client) CoverAxes(ctx context.Context, uid, eventID, text string) (json.RawMessage, error) {
	body, _ := json.Marshal(map[string]string{"uid": uid, "event_id": eventID, "text": text})
	req, err := http.NewRequestWithContext(ctx, "POST", c.URL+"/cover/axes", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case 200:
		raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		if err != nil || !json.Valid(raw) {
			return nil, fmt.Errorf("tailor /cover/axes: bad body")
		}
		return raw, nil
	case 404:
		return nil, ErrNotFound
	case 502, 503:
		return nil, ErrUnavailable
	case 400, 422:
		return nil, fmt.Errorf("%w: the letter is 1 to 8000 characters", ErrInvalid)
	}
	return nil, fmt.Errorf("tailor /cover/axes: HTTP %d", resp.StatusCode)
}

func (c *Client) Parse(ctx context.Context, tex string) (Parsed, error) {
	var out Parsed
	body, _ := json.Marshal(map[string]string{"tex": tex})
	req, err := http.NewRequestWithContext(ctx, "POST", c.URL+"/parse", bytes.NewReader(body))
	if err != nil {
		return out, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return out, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == 400 || resp.StatusCode == 422 {
		var e struct {
			Message string `json:"message"`
			Detail  any    `json:"detail"`
		}
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		_ = json.Unmarshal(b, &e)
		return out, fmt.Errorf("%w: %s", ErrInvalid, e.Message)
	}
	if resp.StatusCode != 200 {
		return out, fmt.Errorf("tailor /parse: HTTP %d", resp.StatusCode)
	}
	err = json.NewDecoder(resp.Body).Decode(&out)
	return out, err
}

// Render compiles the tailoring with one ladder rung chosen per bullet and
// returns the PDF with its page count and the lines over the one-page budget.
func (c *Client) Render(ctx context.Context, uid, eventID string, choices, alts map[string]int) ([]byte, int, int, error) {
	// A nil map marshals as null, which tailor's dict fields reject (e2e-live P0 #1): send {}.
	if choices == nil {
		choices = map[string]int{}
	}
	if alts == nil {
		alts = map[string]int{}
	}
	body, _ := json.Marshal(map[string]any{"uid": uid, "event_id": eventID, "choices": choices, "alts": alts})
	req, err := http.NewRequestWithContext(ctx, "POST", c.URL+"/render", bytes.NewReader(body))
	if err != nil {
		return nil, 0, 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, 0, 0, err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case 200:
	case 404:
		return nil, 0, 0, ErrNotFound
	case 400, 422:
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, 0, 0, fmt.Errorf("%w: %s", ErrInvalid, errorText(b))
	default:
		return nil, 0, 0, fmt.Errorf("tailor /render: HTTP %d", resp.StatusCode)
	}
	// A PDF of a one-page CV is tens of KB; the cap stops a runaway body.
	pdf, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, 0, 0, err
	}
	pages, err := strconv.Atoi(resp.Header.Get("X-Pages"))
	if err != nil {
		return nil, 0, 0, fmt.Errorf("tailor /render: bad X-Pages %q", resp.Header.Get("X-Pages"))
	}
	over, err := strconv.Atoi(resp.Header.Get("X-Overflow-Lines"))
	if err != nil {
		return nil, 0, 0, fmt.Errorf("tailor /render: bad X-Overflow-Lines %q", resp.Header.Get("X-Overflow-Lines"))
	}
	return pdf, pages, over, nil
}

// RenderCV compiles the owner's own CV as uploaded (JR-42) and returns the PDF with its page count.
func (c *Client) RenderCV(ctx context.Context, uid string) ([]byte, int, error) {
	body, _ := json.Marshal(map[string]string{"uid": uid})
	req, err := http.NewRequestWithContext(ctx, "POST", c.URL+"/render-cv", bytes.NewReader(body))
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case 200:
	case 404:
		return nil, 0, ErrNotFound
	case 400, 422:
		var e struct {
			Message string `json:"message"`
		}
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		_ = json.Unmarshal(b, &e)
		return nil, 0, fmt.Errorf("%w: %s", ErrInvalid, e.Message)
	default:
		return nil, 0, fmt.Errorf("tailor /render-cv: HTTP %d", resp.StatusCode)
	}
	pdf, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, 0, err
	}
	pages, err := strconv.Atoi(resp.Header.Get("X-Pages"))
	if err != nil {
		return nil, 0, fmt.Errorf("tailor /render-cv: bad X-Pages %q", resp.Header.Get("X-Pages"))
	}
	return pdf, pages, nil
}

// errorText reads tailor's error body: {"message": ...} from its own handlers, or FastAPI's
// validation {"detail": [{"loc": [...], "msg": ...}]}, so a 422 never reads as an empty reason.
func errorText(b []byte) string {
	var e struct {
		Message string          `json:"message"`
		Detail  json.RawMessage `json:"detail"`
	}
	_ = json.Unmarshal(b, &e)
	if e.Message != "" {
		return e.Message
	}
	var items []struct {
		Loc []any  `json:"loc"`
		Msg string `json:"msg"`
	}
	if json.Unmarshal(e.Detail, &items) == nil && len(items) > 0 {
		parts := make([]string, 0, len(items))
		for _, it := range items {
			loc := make([]string, 0, len(it.Loc))
			for _, l := range it.Loc {
				loc = append(loc, fmt.Sprint(l))
			}
			parts = append(parts, strings.Join(loc, ".")+": "+it.Msg)
		}
		return strings.Join(parts, "; ")
	}
	var s string
	if json.Unmarshal(e.Detail, &s) == nil && s != "" {
		return s
	}
	return "the request was not valid"
}

// PlanPara is one paragraph of a cover outline (cover v4 D1).
type PlanPara struct {
	Requirement string `json:"requirement"`
	Bullet      string `json:"bullet"`
	Fact        int    `json:"fact"`
}

// Theme is one emphasis of a cover letter (cover v4 F).
type Theme struct {
	Span   string   `json:"span"`
	Gist   string   `json:"gist,omitempty"`
	Source string   `json:"source"`
	Weight string   `json:"weight,omitempty"`
	Low    *float64 `json:"low,omitempty"`
	High   *float64 `json:"high,omitempty"`
}

// ErrSteerOff is a 404 from /tailor/steer whose code is "off": TAILOR_FAST is not on.
var ErrSteerOff = errors.New("tailor: live steering is off")

// ErrFastSpent is a 429 from /tailor/steer whose code is "fast_unavailable": the Cerebras share is spent or busy.
var ErrFastSpent = errors.New("tailor: fast model share spent")

// Steer rewrites one bullet toward one requirement, or shorter, on the fast model (tailor v2): tailor's JSON as it is.
func (c *Client) Steer(ctx context.Context, uid, eventID, bulletID string, requirement int, mode string) (json.RawMessage, error) {
	body, _ := json.Marshal(map[string]any{"uid": uid, "event_id": eventID, "bullet_id": bulletID, "requirement": requirement, "mode": mode})
	req, err := http.NewRequestWithContext(ctx, "POST", c.URL+"/tailor/steer", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	if err != nil {
		return nil, err
	}
	var e struct {
		Code string `json:"code"`
	}
	_ = json.Unmarshal(raw, &e)
	switch resp.StatusCode {
	case 200:
		if !json.Valid(raw) {
			return nil, fmt.Errorf("tailor /tailor/steer: bad body")
		}
		return raw, nil
	case 404:
		if e.Code == "off" {
			return nil, ErrSteerOff
		}
		return nil, ErrNotFound
	case 429:
		if e.Code == "fast_unavailable" {
			return nil, ErrFastSpent
		}
		return nil, ErrBudget
	case 502, 503:
		return nil, ErrUnavailable
	case 400, 422:
		return nil, fmt.Errorf("%w: bad steer request", ErrInvalid)
	}
	return nil, fmt.Errorf("tailor /tailor/steer: HTTP %d", resp.StatusCode)
}

// CoverParity relays one of tailor's Spaceship-parity calls (lookahead, links, relevance, realize): the body as built
// by the caller (uid and event_id included), tailor's JSON back as it is.
func (c *Client) CoverParity(ctx context.Context, route string, body map[string]any) (json.RawMessage, error) {
	b, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, "POST", c.URL+"/cover/"+route, bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case 200:
		raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		if err != nil || !json.Valid(raw) {
			return nil, fmt.Errorf("tailor /cover/%s: bad body", route)
		}
		return raw, nil
	case 404:
		return nil, ErrNotFound
	case 429:
		return nil, ErrFastSpent
	case 502, 503:
		return nil, ErrUnavailable
	case 400, 422:
		return nil, fmt.Errorf("%w: tailor refused the request", ErrInvalid)
	}
	return nil, fmt.Errorf("tailor /cover/%s: HTTP %d", route, resp.StatusCode)
}
