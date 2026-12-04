package gconnect

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"

	"github.com/esharif20/wavelength/services/api/internal/httpapi"
)

// Routes are the owner's Connections endpoints (signed in, allowlisted):
//
//	GET    /google/connections               client id, picker app id, accounts
//	POST   /google/connections               {code}: connect (or re-grant) an account
//	POST   /google/connections/{id}/calendar  this account writes the Wavelength calendar
//	POST   /google/connections/{id}/template  {file_id}: the picked Docs template
//	POST   /google/calendar/sync              write pending calendar changes now
//	DELETE /google/connections/{id}           revoke at Google, then delete
type Routes struct {
	Svc *Service
	// Owner admits the signed-in owner; Register fills it from the server.
	Owner func(w http.ResponseWriter, r *http.Request) (string, bool)
}

func (rt *Routes) Register(s *httpapi.Server, m *http.ServeMux) {
	if rt.Owner == nil {
		rt.Owner = func(w http.ResponseWriter, r *http.Request) (string, bool) {
			id, err := s.Auth.Identify(r)
			switch {
			case err != nil || (!id.User() && id.SandboxSub == ""):
				fail(w, 401, "unauthenticated", "sign in required")
			case !id.User():
				fail(w, 403, "forbidden", "sandbox tokens cannot connect Google accounts")
			case !id.Allowlisted:
				fail(w, 403, "forbidden", "this account is not on the allowlist")
			default:
				return id.UID, true
			}
			return "", false
		}
	}
	rt.Mux(m)
}

// RegisterOff answers GET /google/connections while Connections option B is not configured: 200 {"off": true} instead
// of a 404, so the Profile page asks once and the browser logs no failed request on every load (final-2 live check).
func RegisterOff(_ *httpapi.Server, m *http.ServeMux) {
	m.HandleFunc("GET /google/connections", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, 200, map[string]any{"off": true, "connections": []any{}})
	})
}

func (rt *Routes) Mux(m *http.ServeMux) {
	m.HandleFunc("GET /google/connections", rt.with(func(w http.ResponseWriter, r *http.Request, uid string) {
		cs, err := rt.Svc.List(r.Context(), uid)
		if err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, 200, map[string]any{"client_id": rt.Svc.ClientID, "picker_app_id": rt.Svc.PickerAppID, "connections": cs})
	}))
	m.HandleFunc("POST /google/connections", rt.with(func(w http.ResponseWriter, r *http.Request, uid string) {
		var in struct {
			Code string `json:"code"`
		}
		if !decode(w, r, &in) {
			return
		}
		c, err := rt.Svc.Connect(r.Context(), uid, in.Code)
		reply(w, c, err)
	}))
	m.HandleFunc("POST /google/connections/{id}/calendar", rt.with(func(w http.ResponseWriter, r *http.Request, uid string) {
		c, err := rt.Svc.UseCalendar(r.Context(), uid, r.PathValue("id"))
		reply(w, c, err)
	}))
	m.HandleFunc("POST /google/connections/{id}/template", rt.with(func(w http.ResponseWriter, r *http.Request, uid string) {
		var in struct {
			FileID string `json:"file_id"`
		}
		if !decode(w, r, &in) {
			return
		}
		c, err := rt.Svc.SetTemplate(r.Context(), uid, r.PathValue("id"), in.FileID)
		reply(w, c, err)
	}))
	m.HandleFunc("POST /google/calendar/sync", rt.with(func(w http.ResponseWriter, r *http.Request, uid string) {
		res, err := rt.Svc.Sync(r.Context(), uid)
		reply(w, res, err)
	}))
	m.HandleFunc("DELETE /google/connections/{id}", rt.with(func(w http.ResponseWriter, r *http.Request, uid string) {
		if err := rt.Svc.Disconnect(r.Context(), uid, r.PathValue("id")); err != nil {
			writeErr(w, err)
			return
		}
		w.WriteHeader(204)
	}))
}

func (rt *Routes) with(h func(w http.ResponseWriter, r *http.Request, uid string)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		uid, ok := rt.Owner(w, r)
		if !ok {
			return
		}
		h(w, r, uid)
	}
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(io.LimitReader(r.Body, 8<<10)).Decode(v); err != nil {
		fail(w, 400, "invalid", "body is not the expected JSON")
		return false
	}
	return true
}

func reply(w http.ResponseWriter, v any, err error) {
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, v)
}

// writeErr sends only this package's fixed messages; anything else is a
// bare 500 (its text could quote a token, so it is not logged either).
func writeErr(w http.ResponseWriter, err error) {
	var e *Error
	if errors.As(err, &e) {
		fail(w, e.Status, e.Code, e.Msg)
		return
	}
	slog.Error("google connections failed", "class", "internal")
	fail(w, 500, "internal", "internal error")
}

func fail(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]string{"code": code, "message": msg})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
