package core

import (
	"context"
	"encoding/json"
	"errors"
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
		if n < 0 || n > 4 {
			return res, errf("invalid", "choice for bullet %s must be 0 to 4", id)
		}
	}
	for id, j := range alts {
		if _, ok := choices[id]; !ok || j < 0 || j > 2 {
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
