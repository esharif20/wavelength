package cvedit

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/esharif20/wavelength/services/api/internal/blob"
	"github.com/esharif20/wavelength/services/api/internal/core"
	"github.com/esharif20/wavelength/services/api/internal/httpapi"
	"github.com/esharif20/wavelength/services/api/internal/store"
)

// maxTex matches the upload limit (core's maxCVBytes) and latex's guard.
const maxTex = 200 * 1024

const maxName = 80

// CV is the owner's scored CV: core.Service. UploadCV re-parses and
// re-embeds, so a saved or restored version scores like an upload.
type CV interface {
	CV(ctx context.Context, uid string) (string, error)
	UploadCV(ctx context.Context, uid, tex string) (store.Profile, error)
}

// Routes are the editor's endpoints, owner-only like the rest of /profile.
// Registered through httpapi.Server.Extra.
type Routes struct {
	Latex    Compiler
	CV       CV
	Versions *Versions
	// WarmTimeout bounds the background warm-up ping; 0 means 30 s.
	WarmTimeout time.Duration

	locks sync.Map // uid -> *sync.Mutex: one save or restore at a time per owner
}

func (rt *Routes) lock(uid string) func() {
	m, _ := rt.locks.LoadOrStore(uid, &sync.Mutex{})
	mu := m.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

func (rt *Routes) Register(s *httpapi.Server, m *http.ServeMux) {
	owner := func(w http.ResponseWriter, r *http.Request) (string, bool) {
		id, err := s.Auth.Identify(r)
		switch {
		case err != nil || (!id.User() && id.SandboxSub == ""):
			fail(w, 401, "unauthenticated", "sign in required")
		case !id.User():
			fail(w, 403, "forbidden", "sandbox tokens cannot use the Job Radar")
		case !id.Allowlisted:
			fail(w, 403, "forbidden", "this account is not on the allowlist")
		default:
			return id.UID, true
		}
		return "", false
	}
	m.HandleFunc("POST /profile/cv/preview", func(w http.ResponseWriter, r *http.Request) {
		if uid, ok := owner(w, r); ok {
			rt.preview(w, r, uid)
		}
	})
	m.HandleFunc("POST /profile/cv/warm", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := owner(w, r); ok {
			rt.warm(w)
		}
	})
	m.HandleFunc("GET /profile/cv/pdf/cached", func(w http.ResponseWriter, r *http.Request) {
		if uid, ok := owner(w, r); ok {
			rt.cachedPDF(w, r, uid)
		}
	})
	m.HandleFunc("POST /profile/cv/pdf/fresh", func(w http.ResponseWriter, r *http.Request) {
		if uid, ok := owner(w, r); ok {
			rt.freshPDF(w, r, uid)
		}
	})
	m.HandleFunc("GET /profile/cv/versions", func(w http.ResponseWriter, r *http.Request) {
		if uid, ok := owner(w, r); ok {
			rt.list(w, r, uid)
		}
	})
	m.HandleFunc("POST /profile/cv/versions", func(w http.ResponseWriter, r *http.Request) {
		if uid, ok := owner(w, r); ok {
			rt.save(w, r, uid)
		}
	})
	m.HandleFunc("GET /profile/cv/versions/{id}", func(w http.ResponseWriter, r *http.Request) {
		if uid, ok := owner(w, r); ok {
			rt.view(w, r, uid, r.PathValue("id"))
		}
	})
	m.HandleFunc("GET /tailorings/{event_id}/pdf", func(w http.ResponseWriter, r *http.Request) {
		if uid, ok := owner(w, r); ok {
			rt.tailoredPDF(w, r, uid, r.PathValue("event_id"))
		}
	})
	m.HandleFunc("POST /profile/cv/versions/{id}/restore", func(w http.ResponseWriter, r *http.Request) {
		if uid, ok := owner(w, r); ok {
			rt.restore(w, r, uid, r.PathValue("id"))
		}
	})
}

func texOK(w http.ResponseWriter, tex string) bool {
	if strings.TrimSpace(tex) == "" || len(tex) > maxTex {
		fail(w, 400, "invalid", "tex must be 1 byte to 200 KB")
		return false
	}
	return true
}

// preview compiles the editor's buffer and returns the PDF bytes. Nothing is
// stored: the buffer is a draft until the owner saves a version.
func (rt *Routes) preview(w http.ResponseWriter, r *http.Request, uid string) {
	var body struct {
		Tex string `json:"tex"`
	}
	if !decode(w, r, &body) || !texOK(w, body.Tex) {
		return
	}
	t0 := time.Now()
	pdf, ms, err := rt.Latex.Compile(r.Context(), body.Tex)
	total := time.Since(t0).Milliseconds()
	var ce *CompileError
	switch {
	case errors.As(err, &ce):
		writeJSON(w, ce.Status, ce)
		return
	case r.Context().Err() != nil:
		// The editor aborted this compile for a newer one; nobody reads the reply.
		return
	case err != nil:
		// err is transport or status text only; the source is never in it.
		slog.Error("cv preview", "err", err)
		fail(w, 502, "latex_unavailable", "the compiler is not reachable; try again")
		return
	}
	// Sizes and times only: the CV is private.
	slog.Info("cv preview", "bytes", len(body.Tex), "pdf_bytes", len(pdf), "latex_ms", ms, "total_ms", total)
	h := w.Header()
	h.Set("Content-Type", "application/pdf")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Compile-Ms", strconv.Itoa(ms))
	h.Set("Server-Timing", "latex;dur="+strconv.Itoa(ms)+", total;dur="+strconv.FormatInt(total, 10))
	h.Set("Access-Control-Expose-Headers", "X-Compile-Ms, Server-Timing")
	w.WriteHeader(200)
	_, _ = w.Write(pdf)
}

// warm replies at once and pings latex in the background, so opening the
// editor starts an instance while the owner reads the source.
func (rt *Routes) warm(w http.ResponseWriter) {
	d := rt.WarmTimeout
	if d == 0 {
		d = 30 * time.Second
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), d)
		defer cancel()
		if err := rt.Latex.Warm(ctx); err != nil {
			slog.Warn("latex warm", "err", err)
		}
	}()
	writeJSON(w, 202, map[string]bool{"ok": true})
}

// sync records a cv.tex that arrived by plain upload (POST /profile/cv) as a
// version, so the active pointer always names the scored source.
func (rt *Routes) sync(ctx context.Context, uid string) (Index, error) {
	tex, err := rt.CV.CV(ctx, uid)
	var ce *core.Error
	if errors.As(err, &ce) && ce.Code == "not_found" {
		return Index{Versions: []Version{}}, nil
	}
	if err != nil {
		return Index{}, err
	}
	ix, err := rt.Versions.List(ctx, uid)
	if err != nil {
		return ix, err
	}
	if a, ok := ix.find(ix.Active); ok && a.SHA256 == digest(tex) {
		return ix, nil
	}
	if _, _, err := rt.Versions.Add(ctx, uid, tex, "Upload"); err != nil {
		return ix, err
	}
	return rt.Versions.List(ctx, uid)
}

func (rt *Routes) list(w http.ResponseWriter, r *http.Request, uid string) {
	defer rt.lock(uid)()
	ix, err := rt.sync(r.Context(), uid)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, 200, ix)
}

func (rt *Routes) save(w http.ResponseWriter, r *http.Request, uid string) {
	var body struct {
		Tex  string `json:"tex"`
		Name string `json:"name"`
	}
	if !decode(w, r, &body) || !texOK(w, body.Tex) {
		return
	}
	name := strings.TrimSpace(body.Name)
	if utf8.RuneCountInString(name) > maxName {
		fail(w, 400, "invalid", "name is over 80 characters")
		return
	}
	defer rt.lock(uid)()
	ix, err := rt.sync(r.Context(), uid)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	if a, ok := ix.find(ix.Active); ok && a.SHA256 == digest(body.Tex) {
		// Unchanged: no parse (it costs a model call) and no new version.
		writeJSON(w, 200, map[string]any{"version": a, "created": false})
		return
	}
	// Parse first: a source the tailor cannot read is refused and stored nowhere.
	p, err := rt.CV.UploadCV(r.Context(), uid, body.Tex)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	v, created, err := rt.Versions.Add(r.Context(), uid, body.Tex, name)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	rt.cacheInBackground(uid, body.Tex)
	writeJSON(w, 200, map[string]any{"version": v, "created": created, "profile": p})
}

func (rt *Routes) view(w http.ResponseWriter, r *http.Request, uid, id string) {
	v, tex, err := rt.Versions.Get(r.Context(), uid, id)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, 200, struct {
		Version
		Tex string `json:"tex"`
	}{v, tex})
}

func (rt *Routes) restore(w http.ResponseWriter, r *http.Request, uid, id string) {
	defer rt.lock(uid)()
	_, tex, err := rt.Versions.Get(r.Context(), uid, id)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	p, err := rt.CV.UploadCV(r.Context(), uid, tex)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	if err := rt.Versions.SetActive(r.Context(), uid, id); err != nil {
		writeErr(w, r, err)
		return
	}
	rt.cacheInBackground(uid, tex)
	writeJSON(w, 200, map[string]any{"active": id, "profile": p})
}

var eventIDOK = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

// tailoredPDF returns the bytes the last POST /tailorings/{id}/render stored,
// so Tailor's stage can draw them in place (the bucket has no CORS, so the
// browser cannot fetch the signed URL itself). The key is core's
// tailoredPDFKey; it sits under private/{uid}/, so only the owner reaches it.
func (rt *Routes) tailoredPDF(w http.ResponseWriter, r *http.Request, uid, eventID string) {
	if !eventIDOK.MatchString(eventID) {
		fail(w, 400, "invalid", "bad event id")
		return
	}
	b, _, err := rt.Versions.Blob.Get(r.Context(), "private/"+uid+"/tailored/"+eventID+".pdf")
	if errors.Is(err, blob.ErrNotFound) {
		fail(w, 404, "not_found", "render this tailoring first")
		return
	}
	if err != nil {
		writeErr(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(200)
	_, _ = w.Write(b)
}

var statusOf = map[string]int{"not_found": 404, "forbidden": 403, "unauthenticated": 401, "invalid": 400, "rate_limited": 429, "budget_exhausted": 429, "model_unavailable": 503}

func writeErr(w http.ResponseWriter, r *http.Request, err error) {
	var ce *core.Error
	switch {
	case errors.Is(err, ErrNotFound):
		fail(w, 404, "not_found", "no such version")
	case errors.As(err, &ce):
		st, ok := statusOf[ce.Code]
		if !ok {
			st = 500
		}
		fail(w, st, ce.Code, ce.Message)
	default:
		slog.Error("cv editor", "path", r.URL.Path, "err", err)
		fail(w, 500, "internal", "internal error")
	}
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		fail(w, 400, "invalid", "bad JSON body")
		return false
	}
	return true
}

func fail(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]string{"code": code, "message": msg})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
