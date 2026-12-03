package baselines

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/esharif20/wavelength/services/api/internal/httpapi"
)

// Routes serves GET /baselines (owner only, never a sandbox token).
type Routes struct{ Svc *Service }

func (rt *Routes) Register(s *httpapi.Server, m *http.ServeMux) {
	m.HandleFunc("GET /baselines", func(w http.ResponseWriter, r *http.Request) {
		id, err := s.Auth.Identify(r)
		switch {
		case err != nil || (!id.User() && id.SandboxSub == ""):
			fail(w, 401, "unauthenticated", "sign in required")
			return
		case !id.User():
			fail(w, 403, "forbidden", "sandbox tokens cannot use the Job Radar")
			return
		case !id.Allowlisted:
			fail(w, 403, "forbidden", "this account is not on the allowlist")
			return
		}
		days := DefaultDays
		if v := r.URL.Query().Get("days"); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 {
				fail(w, 400, "invalid", "days must be a positive number")
				return
			}
			days = n
		}
		res, err := rt.Svc.Baselines(r.Context(), id.UID, days)
		if err != nil {
			slog.Error("baselines", "err", err)
			fail(w, 500, "internal", "internal error")
			return
		}
		writeJSON(w, 200, res)
	})
}

func fail(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]string{"code": code, "message": msg})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
