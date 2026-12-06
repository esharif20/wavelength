package core

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/esharif20/wavelength/services/api/internal/store"
	"github.com/esharif20/wavelength/services/api/internal/tailor"
)

const maxCoverKitText = 12000

var docID = regexp.MustCompile(`^https://docs\.google\.com/document/d/([A-Za-z0-9_-]{20,100})(?:[/?#].*)?$`)

// CoverKit returns the owner's saved cover letter routine (empty if none).
func (s *Service) CoverKit(ctx context.Context, uid string) (store.CoverKit, error) {
	p, err := s.Store.GetProfile(ctx, uid)
	if errors.Is(err, store.ErrNotFound) || (err == nil && p.Status == store.ProfileDeleting) {
		return store.CoverKit{}, s.profileNotFound(uid)
	} else if err != nil {
		return store.CoverKit{}, err
	}
	if p.Cover == nil {
		return store.CoverKit{}, nil
	}
	return *p.Cover, nil
}

// SetCoverKit saves the prompt, example letter and Docs template (JR-52).
// The template may be given as a Docs link; only its document id is kept,
// so the web builds the /copy link and no other URL is stored.
func (s *Service) SetCoverKit(ctx context.Context, uid string, k store.CoverKit) (store.CoverKit, error) {
	k.Prompt, k.Example, k.DocTemplate = strings.TrimSpace(k.Prompt), strings.TrimSpace(k.Example), strings.TrimSpace(k.DocTemplate)
	if utf8.RuneCountInString(k.Prompt) > maxCoverKitText || utf8.RuneCountInString(k.Example) > maxCoverKitText {
		return k, errf("invalid", "prompt and example are at most %d characters each", maxCoverKitText)
	}
	if k.DocTemplate != "" {
		if m := docID.FindStringSubmatch(k.DocTemplate); m != nil {
			k.DocTemplate = m[1]
		} else if !regexp.MustCompile(`^[A-Za-z0-9_-]{20,100}$`).MatchString(k.DocTemplate) {
			return k, errf("invalid", "doc_template is a Google Docs link (https://docs.google.com/document/d/...)")
		}
	}
	defer s.lockUser(uid)()
	p, err := s.Store.GetProfile(ctx, uid)
	if errors.Is(err, store.ErrNotFound) || (err == nil && p.Status == store.ProfileDeleting) {
		return k, s.profileNotFound(uid)
	} else if err != nil {
		return k, err
	}
	// The file's name stays only while the example is still the file's text.
	if p.Cover == nil || p.Cover.Example != k.Example || p.Cover.ExampleFile == "" {
		k.ExampleFile = ""
	} else {
		k.ExampleFile = p.Cover.ExampleFile
	}
	p.Cover = &k
	return k, s.Store.PutProfile(ctx, p)
}

// CoverChecker checks a finished letter's sentences (tailor /cover/check).
type CoverChecker interface {
	CoverCheck(ctx context.Context, uid, eventID, text string) ([]store.SentenceCheck, error)
}

const maxPastedLetter = 8000

// CoverAxer measures a letter on its job's steering axes (cover v3 C2+C3).
type CoverAxer interface {
	CoverAxes(ctx context.Context, uid, eventID, text string) (json.RawMessage, error)
}

// CoverAxes is the job's steering axes and where the letter sits on each: tailor's JSON as it is (labels, values,
// evidence bullets of this owner's own CV). The embedder only: no model call, not metered.
func (s *Service) CoverAxes(ctx context.Context, uid, eventID, text string) (json.RawMessage, error) {
	text = strings.TrimSpace(text)
	if text == "" || utf8.RuneCountInString(text) > maxPastedLetter {
		return nil, errf("invalid", "the letter is 1 to %d characters", maxPastedLetter)
	}
	return s.coverAxes(ctx, uid, eventID, text)
}

// CoverOutline is cover v4 D1: the plan before prose (each paragraph's requirement, CV bullet and at most one fact),
// read from the job's axes with no text and no model call.
func (s *Service) CoverOutline(ctx context.Context, uid, eventID string) (json.RawMessage, error) {
	return s.coverAxes(ctx, uid, eventID, "")
}

func (s *Service) coverAxes(ctx context.Context, uid, eventID, text string) (json.RawMessage, error) {
	if err := s.coverProfileOK(ctx, uid); err != nil {
		return nil, err
	}
	c, ok := s.Cover.(CoverAxer)
	if !ok {
		return nil, errf("model_unavailable", "the axes are not configured")
	}
	raw, err := c.CoverAxes(ctx, uid, eventID, text)
	switch {
	case errors.Is(err, tailor.ErrNotFound):
		return nil, errf("not_found", "no job %s", eventID)
	case errors.Is(err, tailor.ErrInvalid):
		return nil, errf("invalid", "%s", err.Error())
	case errors.Is(err, tailor.ErrUnavailable):
		return nil, errf("model_unavailable", "the embedder is unavailable; try again in a minute")
	}
	return raw, err
}

// CheckCover runs the paragraph claim check over a letter the owner wrote
// elsewhere and pasted back, so unsupported sentences are marked before
// export (JR-52).
func (s *Service) CheckCover(ctx context.Context, uid, eventID, text string) ([]store.SentenceCheck, error) {
	text = strings.TrimSpace(text)
	if text == "" || utf8.RuneCountInString(text) > maxPastedLetter {
		return nil, errf("invalid", "the letter is 1 to %d characters", maxPastedLetter)
	}
	if err := s.coverProfileOK(ctx, uid); err != nil {
		return nil, err
	}
	c, ok := s.Cover.(CoverChecker)
	if !ok {
		return nil, errf("model_unavailable", "the claim check is not configured")
	}
	checks, err := c.CoverCheck(ctx, uid, eventID, text)
	switch {
	case errors.Is(err, tailor.ErrNotFound):
		return nil, errf("not_found", "no job %s", eventID)
	case errors.Is(err, tailor.ErrInvalid):
		return nil, errf("invalid", "%s", err.Error())
	case errors.Is(err, tailor.ErrBudget):
		return nil, errf("budget_exhausted", "the daily model budget is spent")
	case errors.Is(err, tailor.ErrUnavailable):
		return nil, errf("model_unavailable", "the model is unavailable; try again in a minute")
	}
	return checks, err
}

// CoverParityer relays tailor's Spaceship-parity calls.
type CoverParityer interface {
	CoverParity(ctx context.Context, route string, body map[string]any) (json.RawMessage, error)
}

// parityFields are the body fields each parity route takes from the browser; uid and event_id are never among them.
var parityFields = map[string][]string{
	"lookahead": {"text", "taken", "reveal"},
	"links":     {"text", "focus"},
	"relevance": {"text", "tip", "leads"},
	"realize":   {"controls", "sentences", "reqs"},
}

// CoverParity relays lookahead, links, relevance or realize to tailor with the owner's uid and the job's event_id
// injected. Only the route's own fields pass; tailor checks their shape and meters the models behind them.
func (s *Service) CoverParity(ctx context.Context, uid, eventID, route string, in map[string]json.RawMessage) (json.RawMessage, error) {
	fields, ok := parityFields[route]
	if !ok {
		return nil, errf("invalid", "unknown cover call %q", route)
	}
	body := map[string]any{"uid": uid, "event_id": eventID}
	for _, f := range fields {
		if v, ok := in[f]; ok {
			body[f] = v
		}
	}
	if t, ok := in["text"]; ok && len(t) > 2*maxCoverPrefix {
		return nil, errf("invalid", "the text is longer than %d bytes", maxCoverPrefix)
	}
	if err := s.coverProfileOK(ctx, uid); err != nil {
		return nil, err
	}
	c, ok := s.Cover.(CoverParityer)
	if !ok {
		return nil, errf("model_unavailable", "the cover look-ahead is not configured")
	}
	raw, err := c.CoverParity(ctx, route, body)
	switch {
	case errors.Is(err, tailor.ErrNotFound):
		return nil, errf("not_found", "no job %s", eventID)
	case errors.Is(err, tailor.ErrInvalid):
		return nil, errf("invalid", "%s", err.Error())
	case errors.Is(err, tailor.ErrFastSpent):
		return nil, errf("fast_spent", "the fast model's share for today is spent; back at 00:00")
	case errors.Is(err, tailor.ErrUnavailable):
		return nil, errf("model_unavailable", "the model is unavailable; try again in a minute")
	}
	return raw, err
}
