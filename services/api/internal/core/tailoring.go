package core

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/store"
	"github.com/esharif20/wavelength/services/api/internal/tailor"
)

// Renderer compiles a tailoring to a PDF (tailor /render).
type Renderer interface {
	Render(ctx context.Context, uid, eventID string, choices, alts map[string]int) (pdf []byte, pages, overflowLines int, err error)
	// RenderCV compiles the owner's own CV as uploaded (JR-42).
	RenderCV(ctx context.Context, uid string) (pdf []byte, pages int, err error)
}

// CVPDFResult is what POST /profile/cv/pdf returns.
type CVPDFResult struct {
	PDFURL string `json:"pdf_url"`
	Pages  int    `json:"pages"`
}

func cvPDFKey(uid string) string { return privatePrefix(uid) + "cv.pdf" }

// RenderCV compiles the owner's CV and returns a 10-minute signed link to the PDF. The PDF sits under
// private/{uid}/, so DELETE /profile removes it with the rest.
func (s *Service) RenderCV(ctx context.Context, uid string) (CVPDFResult, error) {
	var res CVPDFResult
	if _, err := s.CV(ctx, uid); err != nil {
		return res, err
	}
	pdf, pages, err := s.Render.RenderCV(ctx, uid)
	switch {
	case errors.Is(err, tailor.ErrNotFound):
		return res, s.profileNotFound(uid)
	case errors.Is(err, tailor.ErrInvalid):
		return res, errf("invalid", "%s", err.Error())
	case err != nil:
		return res, err
	}
	key := cvPDFKey(uid)
	if err := s.Blob.Put(ctx, key, pdf); err != nil {
		return res, err
	}
	if p, err := s.Store.GetProfile(ctx, uid); errors.Is(err, store.ErrNotFound) || (err == nil && p.Status == store.ProfileDeleting) {
		if derr := s.Blob.Delete(ctx, key); derr != nil {
			return res, derr
		}
		return res, s.profileNotFound(uid)
	} else if err != nil {
		return res, err
	}
	url, err := s.Blob.SignedURL(ctx, key, pdfURLTTL)
	if err != nil {
		return res, err
	}
	return CVPDFResult{PDFURL: url, Pages: pages}, nil
}

// RenderResult is what POST /tailorings/{event_id}/render returns.
type RenderResult struct {
	PDFURL        string `json:"pdf_url"`
	Pages         int    `json:"pages"`
	OverflowLines int    `json:"overflow_lines"`
}

const pdfURLTTL = 10 * time.Minute

func jobTextKey(eventID string) string { return "archive/jobs/" + eventID + ".json" }
func tailoredPDFKey(uid, eventID string) string {
	return privatePrefix(uid) + "tailored/" + eventID + ".pdf"
}

// putJobText stores the job ad where the tailor service reads it.
func (s *Service) putJobText(ctx context.Context, eventID, title, company, text string, reqs []string) error {
	if reqs == nil {
		reqs = []string{}
	}
	b, _ := json.Marshal(map[string]any{"event_id": eventID, "title": title, "company": company, "text": text, "requirements": reqs})
	return s.Blob.Put(ctx, jobTextKey(eventID), b)
}

// GetTailoring returns the owner's tailoring for a job.
func (s *Service) GetTailoring(ctx context.Context, uid, eventID string) (store.Tailoring, error) {
	t, err := s.Store.GetTailoring(ctx, store.UserDocID(uid, eventID))
	if errors.Is(err, store.ErrNotFound) {
		return t, errf("not_found", "no tailoring for job %s", eventID)
	}
	// A ready tailoring with no requirements was made before tailor read them from a pasted ad's text (live
	// 2026-12-06: no chips, ever, since only the first shortlist publishes). Opening it asks tailor to rebuild; tailor
	// skips the rebuild when the ad still yields none, so a repeat ask costs one message and no model call.
	// Asked once per doc (review 3777793 #2): the mark is claimed in a transaction before the publish, so opens,
	// polls, renders and steers of a tailoring whose ad yields no requirements publish nothing more.
	if err == nil && t.Status == "ready" && len(t.Requirements) == 0 && t.HealAttemptedAt == nil && s.TailorReq != nil {
		won, cerr := s.Store.ClaimTailoringHeal(ctx, t.ID, s.now().UTC())
		if cerr != nil {
			slog.WarnContext(ctx, "tailoring heal mark", "id", t.ID, "err", cerr)
		}
		if won {
			b, _ := json.Marshal(tailorRequest{UID: uid, EventID: eventID})
			if perr := s.TailorReq.Publish(ctx, b); perr != nil {
				slog.WarnContext(ctx, "tailoring rebuild request", "id", t.ID, "err", perr)
			}
		}
	}
	return t, err
}

// RenderTailoring compiles the tailoring with the chosen rung per bullet (and,
// in alts, which of that rung's alternatives) and returns a short-lived link to
// the PDF. The tailor service checks an alternative's index against the rung.
func (s *Service) RenderTailoring(ctx context.Context, uid, eventID string, choices, alts map[string]int) (RenderResult, error) {
	var res RenderResult
	t, err := s.GetTailoring(ctx, uid, eventID)
	if err != nil {
		return res, err
	}
	if t.Status != "ready" {
		return res, errf("invalid", "tailoring is not ready")
	}
	known := map[string]bool{}
	for _, b := range t.Bullets {
		known[b.BulletID] = true
	}
	for id, n := range choices {
		if !known[id] {
			return res, errf("invalid", "choice for unknown bullet %s", id)
		}
		// -1 is the live draft tailor kept for this bullet (SteerBullet); tailor refuses it when there is none.
		if n < -1 || n > 4 {
			return res, errf("invalid", "choice for bullet %s must be -1 to 4", id)
		}
	}
	for id, j := range alts {
		if n, ok := choices[id]; !ok || n < 0 || j < 0 || j > 2 {
			return res, errf("invalid", "alternative for bullet %s must be 0 to 2 with a choice", id)
		}
	}
	// No user lock here: a compile takes seconds and would block the owner's
	// other requests. The profile check after the Put covers a DELETE that
	// ran meanwhile.
	pdf, pages, over, err := s.Render.Render(ctx, uid, eventID, choices, alts)
	switch {
	case errors.Is(err, tailor.ErrNotFound):
		return res, errf("not_found", "no tailoring for job %s", eventID)
	case errors.Is(err, tailor.ErrInvalid):
		return res, errf("invalid", "%s", err.Error())
	case err != nil:
		return res, err
	}
	key := tailoredPDFKey(uid, eventID)
	if err := s.Blob.Put(ctx, key, pdf); err != nil {
		return res, err
	}
	// A profile marked deleting counts as gone: its cascade may already have
	// removed private/{uid}/, so this PDF would outlive it.
	if p, err := s.Store.GetProfile(ctx, uid); errors.Is(err, store.ErrNotFound) || (err == nil && p.Status == store.ProfileDeleting) {
		if derr := s.Blob.Delete(ctx, key); derr != nil {
			return res, derr
		}
		return res, s.profileNotFound(uid)
	} else if err != nil {
		return res, err
	}
	url, err := s.Blob.SignedURL(ctx, key, pdfURLTTL)
	if err != nil {
		return res, err
	}
	return RenderResult{PDFURL: url, Pages: pages, OverflowLines: over}, nil
}

// BulletSteerer rewrites one bullet live on the fast model (tailor /tailor/steer).
type BulletSteerer interface {
	Steer(ctx context.Context, uid, eventID, bulletID string, requirement int, mode string) (json.RawMessage, error)
}

// SteerBullet is tailor v2's live row: one bullet toward one requirement ("steer") or shorter ("shorten"), on
// Cerebras inside its money share, with the claim check on Gemini. It never counts as a letter. A draft that
// passed both checks is kept by tailor and printed by RenderTailoring as choice -1.
func (s *Service) SteerBullet(ctx context.Context, uid, eventID, bulletID string, requirement int, mode string) (json.RawMessage, error) {
	if mode != "steer" && mode != "shorten" {
		return nil, errf("invalid", "mode is steer or shorten")
	}
	if requirement < 0 || requirement > 64 {
		return nil, errf("invalid", "requirement must be 0 to 64")
	}
	t, err := s.GetTailoring(ctx, uid, eventID)
	if err != nil {
		return nil, err
	}
	if t.Status != "ready" {
		return nil, errf("invalid", "tailoring is not ready")
	}
	known := false
	for _, b := range t.Bullets {
		known = known || b.BulletID == bulletID
	}
	// A CV bullet outside the tailoring may be steered too (tailor takes it in), but only one of this owner's own
	// profile bullets: an id from anyone else's CV is not_found, so no other user's text reaches the rewrite.
	if !known && mode == "steer" {
		p, err := s.Store.GetProfile(ctx, uid)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return nil, err
		}
		for _, b := range p.Bullets {
			known = known || b.ID == bulletID
		}
	}
	if !known {
		return nil, errf("not_found", "no bullet %s", bulletID)
	}
	c, ok := s.Cover.(BulletSteerer)
	if !ok {
		return nil, errf("steer_off", "live bullet steering is off")
	}
	raw, err := c.Steer(ctx, uid, eventID, bulletID, requirement, mode)
	switch {
	case errors.Is(err, tailor.ErrSteerOff):
		return nil, errf("steer_off", "live bullet steering is off")
	case errors.Is(err, tailor.ErrFastSpent):
		return nil, errf("fast_spent", "the fast model's share is spent for today; the written versions (Gemini) still work")
	case errors.Is(err, tailor.ErrNotFound):
		return nil, errf("not_found", "no such bullet or requirement")
	case errors.Is(err, tailor.ErrBudget):
		return nil, errf("budget_exhausted", "today's claim checks are spent; try again after 00:00")
	case errors.Is(err, tailor.ErrInvalid):
		return nil, errf("invalid", "%s", err.Error())
	case errors.Is(err, tailor.ErrUnavailable):
		return nil, errf("model_unavailable", "the model is unavailable; try again in a minute")
	}
	return raw, err
}
