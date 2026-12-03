package httpapi

import (
	"net/http"

	"github.com/esharif20/wavelength/services/api/internal/store"
)

func (s *Server) getFacts(w http.ResponseWriter, r *http.Request) {
	uid, ok := s.owner(w, r)
	if !ok {
		return
	}
	f, err := s.Core.Facts(r.Context(), uid)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, 200, f)
}

func (s *Server) putFacts(w http.ResponseWriter, r *http.Request) {
	uid, ok := s.owner(w, r)
	if !ok {
		return
	}
	var in store.Facts
	if !decode(w, r, &in) {
		return
	}
	f, err := s.Core.SetFacts(r.Context(), uid, in)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, 200, f)
}
