package core

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"strings"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/store"
	"github.com/esharif20/wavelength/services/api/internal/tailor"
)

// CoverStreamer starts a cover note generation (tailor /cover/stream).
type CoverStreamer interface {
	CoverStream(ctx context.Context, req tailor.CoverRequest) (io.ReadCloser, error)
}

const (
	maxCoverPrefix = 4000
	coverTimeout   = 3 * time.Minute
	maxSSELine     = 1 << 20
)

// StreamCover relays tailor's cover note events to emit in order. The done
// event is forwarded only after the note is stored, so a client that saw it
// can read the note back. An emit error means the client is gone: the body
// is closed so tailor stops generating.
func (s *Service) StreamCover(ctx context.Context, uid, eventID string, dials store.CoverDials, prefix string, emit func(event string, data []byte) error) error {
	return s.StreamCoverEdit(ctx, uid, eventID, dials, CoverEdit{Prefix: prefix}, emit)
}

// CoverEdit is what a cover stream writes: the note from Prefix (Mode "" or note), a dwell pre-write that is
// never stored (prefetch), one sentence between Prefix and After (sentence), or Prefix itself, stored with no
// model call (restore: an Undo, or a swap to a pre-written band), or up to four endings for the sentence at the
// knob after Prefix (variants: the scrubber, never stored).
type CoverEdit struct {
	Prefix, After, Mode string
	// Fresh: a Regenerate. Without it, a draft from nothing serves the stored letter (no model call, no letter counted).
	Fresh bool
	// Lean (cover v3 C2+C3): Para, the paragraph between Prefix and After, rewritten toward (Pull > 0) or away from
	// the job's axis Axis on the fast model. Never stored: the web keeps it with restore once the owner sees it.
	Para string
	Axis int
	Pull float64
	// Aim (cover v4, the bar #2): Para is the span between Prefix and After to rewrite with Evidence, the owner's pick
	// ("bullet:<id>" or "fact:<n>"); the rest of the letter is untouched. Never stored, like a lean.
	Evidence string
	// Prefer (cover v4, the bar #7): bullet ids the owner swapped into earlier letters; a first draft leads with them.
	Prefer []string
	// Plan (cover v4 D1): the outline the owner settled on, one entry per body paragraph; a first draft follows it.
	Plan []PlanPara
	// Themes (cover v4 F emphasis): spans the owner highlighted, as the letter should allude to them. Gist makes one
	// from Para; meter measures the letter (Prefix) against them. Neither is stored.
	Themes []Theme
	// Fast (cover v5): a first draft from nothing on Cerebras, offered once the day's letters are spent.
	Fast bool
	// Locked (cover v7 select): sentences the owner locked; a selection never rewrites them.
	Locked []string
	// Leads and Controls (Spaceship parity): key phrases and controls steering a note continuation.
	Leads    []tailor.Lead
	Controls []tailor.Control
}

// Theme is one emphasis: the span, its gist, where it came from (cv, letter, ad, research: the licence), its weight
// (touch, thread, motif) and the meter's anchors.
type Theme struct {
	Span   string   `json:"span"`
	Gist   string   `json:"gist,omitempty"`
	Source string   `json:"source"`
	Weight string   `json:"weight,omitempty"`
	Low    *float64 `json:"low,omitempty"`
	High   *float64 `json:"high,omitempty"`
}

// PlanPara is one paragraph of the outline: the requirement it answers, the CV bullet id it uses and the company fact
// (its index among the outline's facts, or -1 for none).
type PlanPara struct {
	Requirement string `json:"requirement"`
	Bullet      string `json:"bullet"`
	Fact        int    `json:"fact"`
}

// StreamCoverEdit is StreamCover for any CoverEdit.
func (s *Service) StreamCoverEdit(ctx context.Context, uid, eventID string, dials store.CoverDials, ed CoverEdit, emit func(event string, data []byte) error) error {
	prefix := ed.Prefix
	switch ed.Mode {
	case "", "note", "prefetch", "sentence", "variants", "prewrite":
	case "lean":
		if strings.TrimSpace(ed.Para) == "" || len(ed.Para) > maxCoverPrefix || !(ed.Pull >= -1 && ed.Pull <= 1) || ed.Pull == 0 {
			return errf("invalid", "lean needs the paragraph and a pull between -1 and 1")
		}
	case "spokes":
		// Cover v6: one continuation per fan spoke for the text after the knob (Prefix), each with other material.
		if strings.TrimSpace(prefix) == "" || len(ed.Para) > maxCoverPrefix {
			return errf("invalid", "spokes needs the text up to the knob")
		}
	case "select":
		// Cover v7: a selection in the letter (Para, the sentences at it) or an ad phrase (a theme with source "ad";
		// the tailor picks the nearest sentences of the whole letter in Prefix). Never stored, like a lean.
		hasAd := false
		for _, t := range ed.Themes {
			hasAd = hasAd || t.Source == "ad" || t.Source == "research" // a research hook: the map's "Why here" pin
		}
		if len(ed.Themes) == 0 || (strings.TrimSpace(ed.Para) == "" && !hasAd) || len(ed.Para) > maxCoverPrefix {
			return errf("invalid", "select needs a highlight and the sentences at it, or an ad phrase")
		}
		if len(ed.Locked) > 20 {
			return errf("invalid", "at most 20 locked sentences")
		}
		for _, l := range ed.Locked {
			if len(l) > 600 {
				return errf("invalid", "a locked sentence is at most 600 bytes")
			}
		}
	case "gist":
		if strings.TrimSpace(ed.Para) == "" || len(ed.Para) > 300 {
			return errf("invalid", "gist needs the highlighted span (at most 300 bytes)")
		}
	case "meter":
		if strings.TrimSpace(prefix) == "" || len(ed.Themes) == 0 {
			return errf("invalid", "meter needs the letter and its themes")
		}
	case "alts":
		if strings.TrimSpace(ed.Para) == "" || len(ed.Para) > maxCoverPrefix {
			return errf("invalid", "alts needs the paragraph")
		}
	case "aim":
		if strings.TrimSpace(ed.Para) == "" || len(ed.Para) > maxCoverPrefix || strings.TrimSpace(ed.Evidence) == "" || len(ed.Evidence) > 160 {
			return errf("invalid", "aim needs the span and the evidence to use")
		}
	case "restore":
		if strings.TrimSpace(prefix) == "" {
			return errf("invalid", "restore needs the note text")
		}
	default:
		return errf("invalid", "mode is note, prefetch, sentence, variants, prewrite, lean, aim, alts, gist, meter, spokes, select or restore")
	}
	if ed.Fast && ((ed.Mode != "" && ed.Mode != "note") || strings.TrimSpace(prefix) != "") {
		return errf("invalid", "a fast draft is a first draft: mode note and no text")
	}
	if len(ed.Prefer) > 5 {
		return errf("invalid", "prefer names at most 5 bullets")
	}
	for _, p := range ed.Prefer {
		if p == "" || len(p) > 64 {
			return errf("invalid", "each prefer entry is a bullet id of 1 to 64 bytes")
		}
	}
	if len(ed.Themes) > 6 {
		return errf("invalid", "at most 6 themes")
	}
	for _, t := range ed.Themes {
		if strings.TrimSpace(t.Span) == "" || len(t.Span) > 300 || len(t.Gist) > 200 ||
			!(t.Source == "cv" || t.Source == "letter" || t.Source == "ad" || t.Source == "research") ||
			!(t.Weight == "" || t.Weight == "touch" || t.Weight == "thread" || t.Weight == "motif") {
			return errf("invalid", "a theme is a span of at most 300 bytes, a gist of at most 200, a source and a weight")
		}
	}
	if err := checkSteering(ed); err != nil {
		return err
	}
	if len(ed.Plan) > 4 {
		return errf("invalid", "the outline has at most 4 paragraphs")
	}
	for _, p := range ed.Plan {
		if p.Bullet == "" || len(p.Bullet) > 64 || len(p.Requirement) > 200 || p.Fact < -1 || p.Fact > 9 {
			return errf("invalid", "each outline paragraph names a bullet id, a requirement of at most 200 bytes and a fact index")
		}
	}
	if afterMax := map[bool]int{true: maxPastedLetter, false: maxCoverPrefix}[ed.Mode == "select"]; len(ed.After) > afterMax {
		return errf("invalid", "after is longer than %d bytes", afterMax)
	}
	for _, d := range []float64{dials.Warmth, dials.Technical, dials.Length} {
		if !(d >= 0 && d <= 1) {
			return errf("invalid", "dials must each be between 0 and 1")
		}
	}
	// Live 2026-12-04: restore keeps the whole letter, and meter reads it, so they take a letter's size, not a
	// rewrite prefix's: a 4.2 KB letter answered 400 and the web lost the owner's edits without a word.
	limit := maxCoverPrefix
	if ed.Mode == "restore" || ed.Mode == "meter" || ed.Mode == "select" {
		limit = maxPastedLetter
	}
	if len(prefix) > limit {
		return errf("invalid", "the text is longer than %d bytes", limit)
	}
	if err := s.coverProfileOK(ctx, uid); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, coverTimeout)
	defer cancel()
	body, err := s.Cover.CoverStream(ctx, tailor.CoverRequest{UID: uid, EventID: eventID, Dials: dials, Prefix: prefix, Mode: ed.Mode, After: ed.After, Fresh: ed.Fresh,
		Para: ed.Para, Axis: ed.Axis, Pull: ed.Pull, Evidence: ed.Evidence, Prefer: ed.Prefer, Plan: planOf(ed.Plan), Themes: themesOf(ed.Themes), Fast: ed.Fast, Locked: ed.Locked, Leads: ed.Leads, Controls: ed.Controls})
	switch {
	case errors.Is(err, tailor.ErrNotFound):
		return errf("not_found", "no tailoring for job %s", eventID)
	case errors.Is(err, tailor.ErrInvalid):
		return errf("invalid", "%s", err.Error())
	case errors.Is(err, tailor.ErrLetters):
		var le tailor.LettersError
		if errors.As(err, &le) && le.Limit > 0 {
			return errf("letters", "all %d of today's letters are used", le.Limit)
		}
		return errf("letters", "today's letters are used")
	case errors.Is(err, tailor.ErrFastSpent):
		return errf("fast_spent", "the fast model's share for today is spent; back at 00:00")
	case errors.Is(err, tailor.ErrBudget):
		return errf("budget_exhausted", "the daily model budget is spent")
	case errors.Is(err, tailor.ErrUnavailable):
		return errf("model_unavailable", "the model is unavailable; try again in a minute")
	case err != nil:
		return err
	}
	defer body.Close()

	// Review cover-v3-B #1: a note that ends before done (closed, timed out, an error) used to leave nothing stored,
	// so the next open wrote, and counted, another letter. What it wrote is stored instead (ctx may be gone: a
	// short context of its own).
	var written strings.Builder
	sawDone := false
	if ed.Mode == "" || ed.Mode == "note" {
		defer func() {
			text := strings.TrimSpace(prefix + written.String())
			if sawDone || written.Len() == 0 || text == "" {
				return
			}
			sctx, stop := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
			defer stop()
			payload, _ := json.Marshal(map[string]any{"text": text, "dials": dials, "model": "partial"})
			if err := s.storeCover(sctx, uid, eventID, payload); err != nil {
				slog.Warn("cover partial store", "event", eventID, "err", err)
			}
		}()
	}

	sc := bufio.NewScanner(body)
	sc.Buffer(make([]byte, 0, 64<<10), maxSSELine)
	var event string
	var data []string
	for sc.Scan() {
		line := sc.Text()
		switch {
		case line == "":
			if event == "" && len(data) == 0 {
				continue
			}
			payload := []byte(strings.Join(data, "\n"))
			name := event
			event, data = "", nil
			// A prefetch is a guess at a band the owner may never pick: the saved note stays as it was.
			// Variants (the scrubber) are alternatives the owner may never take: nothing to store either.
			// A pre-write fills the tailor's cache for a stop; its text is a preview the owner may never take: nothing to store.
			if name == "chunk" {
				var c struct {
					Text string `json:"text"`
				}
				if json.Unmarshal(payload, &c) == nil {
					written.WriteString(c.Text)
				}
			}
			if name == "done" {
				sawDone = true
			}
			// A lean is one paragraph the owner may never keep: the web stores the letter with restore if they do.
			if name == "done" && ed.Mode != "prefetch" && ed.Mode != "variants" && ed.Mode != "prewrite" && ed.Mode != "lean" && ed.Mode != "aim" && ed.Mode != "alts" && ed.Mode != "gist" && ed.Mode != "meter" && ed.Mode != "spokes" && ed.Mode != "select" {
				if err := s.storeCover(ctx, uid, eventID, payload); err != nil {
					return err
				}
			}
			if err := emit(name, payload); err != nil {
				return err
			}
			if name == "done" || name == "error" {
				return nil
			}
		case strings.HasPrefix(line, ":"):
		case strings.HasPrefix(line, "event:"):
			event = strings.TrimSpace(line[len("event:"):])
		case strings.HasPrefix(line, "data:"):
			data = append(data, strings.TrimPrefix(line[len("data:"):], " "))
		}
	}
	if ctx.Err() != nil {
		// The client went away or the cap hit; nobody is left to tell, or
		// the cap makes the early end the user-visible failure below.
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return emit("error", []byte(`{"code":"error","message":"the note stream timed out"}`))
		}
		return ctx.Err()
	}
	return emit("error", []byte(`{"code":"error","message":"the note stream ended early"}`))
}

func (s *Service) coverProfileOK(ctx context.Context, uid string) error {
	p, err := s.Store.GetProfile(ctx, uid)
	if errors.Is(err, store.ErrNotFound) || (err == nil && p.Status == store.ProfileDeleting) {
		return s.profileNotFound(uid)
	}
	return err
}

func (s *Service) storeCover(ctx context.Context, uid, eventID string, payload []byte) error {
	var done struct {
		Text   string                `json:"text"`
		Dials  store.CoverDials      `json:"dials"`
		Checks []store.SentenceCheck `json:"checks"`
		Model  string                `json:"model"`
		Letter *store.CoverLetter    `json:"letter"`
		// Served: the stored letter sent back as it was; storing it again would only move its date.
		Served bool `json:"served"`
	}
	if err := json.Unmarshal(payload, &done); err != nil {
		return errf("error", "bad done event from tailor: %v", err)
	}
	if done.Served {
		return nil
	}
	// Under the user lock so a DELETE /profile cascade cannot run between the
	// check and the write and leave a tailoring behind.
	defer s.lockUser(uid)()
	if err := s.coverProfileOK(ctx, uid); err != nil {
		return err
	}
	return s.Store.SetCover(ctx, uid, eventID, store.CoverNote{Text: done.Text, Dials: done.Dials,
		Checks: done.Checks, Model: done.Model, Letter: done.Letter, CreatedAt: s.now().UTC()})
}

func planOf(ps []PlanPara) []tailor.PlanPara {
	if len(ps) == 0 {
		return nil
	}
	out := make([]tailor.PlanPara, len(ps))
	for i, p := range ps {
		out[i] = tailor.PlanPara{Requirement: p.Requirement, Bullet: p.Bullet, Fact: p.Fact}
	}
	return out
}

func themesOf(ts []Theme) []tailor.Theme {
	if len(ts) == 0 {
		return nil
	}
	out := make([]tailor.Theme, len(ts))
	for i, t := range ts {
		out[i] = tailor.Theme(t)
	}
	return out
}

// checkSteering bounds the leads and controls of a note continuation (tailor checks them again).
func checkSteering(ed CoverEdit) error {
	if len(ed.Leads) == 0 && len(ed.Controls) == 0 {
		return nil
	}
	if ed.Mode != "" && ed.Mode != "note" {
		return errf("invalid", "leads and controls steer a note continuation (mode note)")
	}
	if len(ed.Leads) > 5 || len(ed.Controls) > 3 {
		return errf("invalid", "at most 5 leads and 3 controls")
	}
	for _, l := range ed.Leads {
		if strings.TrimSpace(l.Phrase) == "" || len(l.Phrase) > 200 || strings.TrimSpace(l.Keyword) == "" || len(l.Keyword) > 40 {
			return errf("invalid", "a lead is a phrase of at most 200 bytes and a keyword of at most 40")
		}
		if l.Source != "" && l.Source != "letter" && l.Source != "ad" && l.Source != "cv" {
			return errf("invalid", "a lead's source is letter, ad or cv")
		}
	}
	for _, c := range ed.Controls {
		if c.Dimension == "" || len(c.Dimension) > 32 || c.Value == "" || len(c.Value) > 32 ||
			!(c.Strength == "slight" || c.Strength == "moderate" || c.Strength == "strong") {
			return errf("invalid", "a control is a dimension and a value of at most 32 bytes and a strength: slight, moderate or strong")
		}
	}
	return nil
}
