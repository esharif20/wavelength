package httpapi

import (
	"net/http"

	"github.com/esharif20/wavelength/services/api/internal/core"
)

// owner admits a signed-in, allowlisted user and never a sandbox token: the
// CV and everything derived from it are the owner's alone.
func (s *Server) owner(w http.ResponseWriter, r *http.Request) (string, bool) {
	if id, err := s.Auth.Identify(r); err == nil && !id.User() && id.SandboxSub != "" {
		fail(w, "forbidden", "sandbox tokens cannot use the Job Radar")
		return "", false
	}
	id, ok := s.allowlisted(w, r)
	return id.UID, ok
}

func (s *Server) uploadCV(w http.ResponseWriter, r *http.Request) {
	uid, ok := s.owner(w, r)
	if !ok {
		return
	}
	var body struct {
		Tex string `json:"tex"`
	}
	if !decode(w, r, &body) {
		return
	}
	p, err := s.Core.UploadCV(r.Context(), uid, body.Tex)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, 200, p)
}

func (s *Server) getProfile(w http.ResponseWriter, r *http.Request) {
	uid, ok := s.owner(w, r)
	if !ok {
		return
	}
	p, err := s.Core.GetProfile(r.Context(), uid)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, 200, p)
}

func (s *Server) patchProfile(w http.ResponseWriter, r *http.Request) {
	uid, ok := s.owner(w, r)
	if !ok {
		return
	}
	var in core.ProfileInput
	if !decode(w, r, &in) {
		return
	}
	p, v, err := s.Core.PatchProfile(r.Context(), uid, in)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, 200, map[string]any{"profile": p, "index_version": v})
}

func (s *Server) deleteProfile(w http.ResponseWriter, r *http.Request) {
	uid, ok := s.owner(w, r)
	if !ok {
		return
	}
	if err := s.Core.DeleteProfile(r.Context(), uid); err != nil {
		writeErr(w, r, err)
		return
	}
	w.WriteHeader(204)
}

// adminExpire is called by Cloud Scheduler with an OIDC token (checked like
// a Pub/Sub push); an allowlisted user may also run it by hand. Without a
// push audience (dev) the verifier accepts anything, so only users pass.
func (s *Server) adminExpire(w http.ResponseWriter, r *http.Request) {
	scheduler := s.Push.Audience != "" && s.Push.Check(r) == nil
	if !scheduler {
		if _, ok := s.owner(w, r); !ok {
			return
		}
	}
	n, err := s.Core.ExpireProfiles(r.Context())
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, 200, map[string]int{"deleted": n})
}
