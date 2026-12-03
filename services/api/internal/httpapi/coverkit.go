package httpapi

import (
	"net/http"

	"github.com/esharif20/wavelength/services/api/internal/store"
)

// The cover letter routine (JR-52). Bodies are the owner's own prompt and
// letters: decoded and passed on, never logged.

func (s *Server) getCoverKit(w http.ResponseWriter, r *http.Request) {
	uid, ok := s.owner(w, r)
	if !ok {
		return
	}
	k, err := s.Core.CoverKit(r.Context(), uid)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, 200, k)
}

func (s *Server) putCoverKit(w http.ResponseWriter, r *http.Request) {
	uid, ok := s.owner(w, r)
	if !ok {
		return
	}
	var in store.CoverKit
	if !decode(w, r, &in) {
		return
	}
	k, err := s.Core.SetCoverKit(r.Context(), uid, in)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, 200, k)
}

func (s *Server) coverCheck(w http.ResponseWriter, r *http.Request) {
	uid, ok := s.owner(w, r)
	if !ok {
		return
	}
	var in struct {
		Text string `json:"text"`
	}
	if !decode(w, r, &in) {
		return
	}
	checks, err := s.Core.CheckCover(r.Context(), uid, r.PathValue("event_id"), in.Text)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, 200, map[string]any{"checks": checks})
}
