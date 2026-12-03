package cvedit

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/blob"
	"github.com/esharif20/wavelength/services/api/internal/core"
)

// Profile's "As it prints" used to compile the CV on every open (about 2 s
// with latex warm, 6 s cold). The compiled PDF is now kept per source, keyed
// by the source's SHA-256, under private/{uid}/ so DELETE /profile removes it
// with the rest. A pointer names the last one compiled, so a changed source
// still shows the previous paper at once while the new one compiles.

func pdfKey(uid, sha string) string { return "private/" + uid + "/cv_pdf/" + sha + ".pdf" }
func latestKey(uid string) string   { return "private/" + uid + "/cv_pdf/latest.json" }

type latestPDF struct {
	SHA256 string `json:"sha256"`
}

// cachePDF stores a compiled PDF for tex and points latest at it.
func (rt *Routes) cachePDF(ctx context.Context, uid, tex string, pdf []byte) error {
	sha := digest(tex)
	if err := rt.Versions.Blob.Put(ctx, pdfKey(uid, sha), pdf); err != nil {
		return err
	}
	b, _ := json.Marshal(latestPDF{SHA256: sha})
	return rt.Versions.Blob.Put(ctx, latestKey(uid), b)
}

// compileAndCache compiles tex and caches the PDF. Errors are the compiler's.
func (rt *Routes) compileAndCache(ctx context.Context, uid, tex string) ([]byte, int, error) {
	pdf, ms, err := rt.Latex.Compile(ctx, tex)
	if err != nil {
		return nil, ms, err
	}
	if err := rt.cachePDF(ctx, uid, tex, pdf); err != nil {
		slog.Warn("cv pdf cache put", "err", err)
	}
	return pdf, ms, nil
}

// cacheInBackground compiles a just-saved or restored source so the next
// Profile open finds it. It outlives the request; a failure only means the
// next open compiles.
func (rt *Routes) cacheInBackground(uid, tex string) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		if _, _, err := rt.Versions.Blob.Get(ctx, pdfKey(uid, digest(tex))); err == nil {
			return
		}
		if _, _, err := rt.compileAndCache(ctx, uid, tex); err != nil {
			slog.Warn("cv pdf background compile", "err", err)
			return
		}
		// A DELETE /profile that landed during the compile must not leave this PDF behind.
		var ce *core.Error
		if _, err := rt.CV.CV(ctx, uid); errors.As(err, &ce) && ce.Code == "not_found" {
			_ = rt.Versions.Blob.Delete(ctx, pdfKey(uid, digest(tex)))
			_ = rt.Versions.Blob.Delete(ctx, latestKey(uid))
		}
	}()
}

// cachedPDF serves GET /profile/cv/pdf/cached: the PDF for the scored
// source if one is cached (X-Cv-Pdf: fresh), else the last one compiled
// (X-Cv-Pdf: stale, the client then asks for a fresh compile), else 404.
func (rt *Routes) cachedPDF(w http.ResponseWriter, r *http.Request, uid string) {
	t0 := time.Now()
	tex, err := rt.CV.CV(r.Context(), uid)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	state := "fresh"
	pdf, _, err := rt.Versions.Blob.Get(r.Context(), pdfKey(uid, digest(tex)))
	if errors.Is(err, blob.ErrNotFound) {
		state = "stale"
		pdf, err = rt.latest(r.Context(), uid)
	}
	if errors.Is(err, blob.ErrNotFound) {
		fail(w, 404, "not_found", "no compiled PDF yet")
		return
	}
	if err != nil {
		writeErr(w, r, err)
		return
	}
	slog.Info("cv pdf cached", "state", state, "pdf_bytes", len(pdf), "total_ms", time.Since(t0).Milliseconds())
	writePDF(w, pdf, state, -1)
}

func (rt *Routes) latest(ctx context.Context, uid string) ([]byte, error) {
	b, _, err := rt.Versions.Blob.Get(ctx, latestKey(uid))
	if err != nil {
		return nil, err
	}
	var l latestPDF
	if json.Unmarshal(b, &l) != nil || l.SHA256 == "" {
		return nil, blob.ErrNotFound
	}
	pdf, _, err := rt.Versions.Blob.Get(ctx, pdfKey(uid, l.SHA256))
	return pdf, err
}

// freshPDF serves POST /profile/cv/pdf/fresh: compiles the scored source,
// caches it and returns it.
func (rt *Routes) freshPDF(w http.ResponseWriter, r *http.Request, uid string) {
	tex, err := rt.CV.CV(r.Context(), uid)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	t0 := time.Now()
	pdf, ms, err := rt.compileAndCache(r.Context(), uid, tex)
	var ce *CompileError
	switch {
	case errors.As(err, &ce):
		writeJSON(w, ce.Status, ce)
		return
	case err != nil:
		slog.Error("cv pdf fresh", "err", err)
		fail(w, 502, "latex_unavailable", "the compiler is not reachable; try again")
		return
	}
	slog.Info("cv pdf fresh", "pdf_bytes", len(pdf), "latex_ms", ms, "total_ms", time.Since(t0).Milliseconds())
	writePDF(w, pdf, "fresh", ms)
}

func writePDF(w http.ResponseWriter, pdf []byte, state string, ms int) {
	h := w.Header()
	h.Set("Content-Type", "application/pdf")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Cv-Pdf", state)
	expose := "X-Cv-Pdf"
	if ms >= 0 {
		h.Set("X-Compile-Ms", strconv.Itoa(ms))
		expose += ", X-Compile-Ms"
	}
	h.Set("Access-Control-Expose-Headers", expose)
	w.WriteHeader(200)
	_, _ = w.Write(pdf)
}
