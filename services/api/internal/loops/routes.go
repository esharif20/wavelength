package loops

import (
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/esharif20/wavelength/services/api/internal/httpapi"
)

// Routes serves GET /loops (owner only, never a sandbox token).
type Routes struct{ Svc *Service }

func (rt *Routes) Register(s *httpapi.Server, m *http.ServeMux) {
	m.HandleFunc("GET /loops", func(w http.ResponseWriter, r *http.Request) {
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
		res, err := rt.Svc.Loops(r.Context(), id.UID)
		if err != nil {
			slog.Error("loops", "err", err)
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
