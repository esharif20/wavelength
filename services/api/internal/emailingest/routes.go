package emailingest

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/auth"
	"github.com/esharif20/wavelength/services/api/internal/core"
	"github.com/esharif20/wavelength/services/api/internal/httpapi"
)

// Tokens mints, drops and checks the email-ingest token (core keeps its hash
// on the profile, as for the calendar token).
type Tokens interface {
	NewEmailIngestToken(ctx context.Context, uid string) (string, error)
	DropEmailIngestToken(ctx context.Context, uid string) error
	// EmailIngestCaller checks a Bearer Google ID token (keyless) or the
	// token header (fallback).
	EmailIngestCaller(ctx context.Context, authorization, token string) (uid, accountID string, err error)
}

// Routes are JR-34's endpoints, registered through httpapi.Server.Extra.
type Routes struct {
	Svc    *Service
	Tokens Tokens
}

// TokenHeader carries the email-ingest token; never a URL, so it stays out
// of access logs.
const TokenHeader = "X-Wavelength-Token"

// FromHeader is the alert's From line, as the script read it from Gmail.
const FromHeader = "X-Wavelength-From"

// DateHeader is when Gmail received the alert (RFC 3339, or the email's
// Date header form); it is the sighting's baseline_at.
const DateHeader = "X-Wavelength-Date"

// ReadDate parses DateHeader; zero when absent or unreadable (the service
// then uses its own clock).
func ReadDate(v string) time.Time {
	for _, f := range []string{time.RFC3339Nano, time.RFC1123Z, time.RFC1123} {
		if t, err := time.Parse(f, strings.TrimSpace(v)); err == nil {
			return t.UTC()
		}
	}
	return time.Time{}
}

func (rt *Routes) Register(s *httpapi.Server, m *http.ServeMux) {
	m.HandleFunc("POST /email-ingest/token", func(w http.ResponseWriter, r *http.Request) {
		uid, ok := owner(s, w, r)
		if !ok {
			return
		}
		tok, err := rt.Tokens.NewEmailIngestToken(r.Context(), uid)
		if err != nil {
			writeErr(w, r, err)
			return
		}
		writeJSON(w, 200, map[string]string{"token": tok})
	})
	m.HandleFunc("DELETE /email-ingest/token", func(w http.ResponseWriter, r *http.Request) {
		uid, ok := owner(s, w, r)
		if !ok {
			return
		}
		if err := rt.Tokens.DropEmailIngestToken(r.Context(), uid); err != nil {
			writeErr(w, r, err)
			return
		}
		w.WriteHeader(204)
	})
	m.HandleFunc("POST /jobs/email", s.Script(rt.email))
}

// email takes one alert email's HTML as the raw body. It needs no sign-in:
// Apps Script holds only the token, which names the owner.
func (rt *Routes) email(w http.ResponseWriter, r *http.Request) {
	uid, _, err := rt.Tokens.EmailIngestCaller(r.Context(), r.Header.Get("Authorization"), r.Header.Get(TokenHeader))
	if err != nil {
		writeErr(w, r, err)
		return
	}
	res, err := rt.Svc.IngestAlert(r.Context(), Alert{UID: uid, From: r.Header.Get(FromHeader), At: ReadDate(r.Header.Get(DateHeader))}, r.Body)
	var tooBig *http.MaxBytesError
	if errors.As(err, &tooBig) {
		err = ErrSize
	}
	if rej, ok := IsRejection(err); ok {
		// Never the body: it is the owner's mail. The code says enough.
		slog.Warn("email ingest rejected", "code", rej.Code, "bytes", r.ContentLength)
		writeJSON(w, 422, map[string]string{"code": rej.Code, "message": rej.Message})
		return
	}
	if err != nil {
		writeErr(w, r, err)
		return
	}
	slog.Info("email ingest", "published", len(res.Published), "duplicates", len(res.Duplicates))
	writeJSON(w, 200, res)
}

// owner mirrors httpapi's owner check: a signed-in, allowlisted user, never
// a sandbox token.
func owner(s *httpapi.Server, w http.ResponseWriter, r *http.Request) (string, bool) {
	id, err := s.Auth.Identify(r)
	switch {
	case err != nil:
		writeErr(w, r, err)
	case !id.User() && id.SandboxSub != "":
		fail(w, 403, "forbidden", "sandbox tokens cannot use the Job Radar")
	case !id.User():
		fail(w, 401, "unauthenticated", "sign in required")
	case !id.Allowlisted:
		fail(w, 403, "forbidden", "this account is not on the allowlist")
	default:
		return id.UID, true
	}
	return "", false
}

var statusOf = map[string]int{"not_found": 404, "forbidden": 403, "unauthenticated": 401, "invalid": 400, "rate_limited": 429, "unavailable": 503}

func writeErr(w http.ResponseWriter, r *http.Request, err error) {
	var ce *core.Error
	switch {
	case errors.As(err, &ce):
		st, ok := statusOf[ce.Code]
		if !ok {
			st = 500
		}
		fail(w, st, ce.Code, ce.Message)
	case errors.Is(err, auth.ErrUnauthenticated):
		fail(w, 401, "unauthenticated", err.Error())
	default:
		slog.Error("request failed", "method", r.Method, "path", strings.SplitN(r.URL.Path, "?", 2)[0], "err", err)
		fail(w, 500, "internal", "internal error")
	}
}

func fail(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]string{"code": code, "message": msg})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
