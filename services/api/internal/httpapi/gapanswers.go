package httpapi

import (
	"net/http"

	"github.com/esharif20/wavelength/services/api/internal/core"
)

// Cover v5 gap answers (profile_evidence/{uid}). Owner only; bodies are never logged.
func (s *Server) getEvidence(w http.ResponseWriter, r *http.Request) {
	uid, ok := s.owner(w, r)
	if !ok {
		return
	}
	items, err := s.Core.GapAnswers(r.Context(), uid)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, 200, map[string]any{"answers": items})
}

func (s *Server) putEvidence(w http.ResponseWriter, r *http.Request) {
	uid, ok := s.owner(w, r)
	if !ok {
		return
	}
	var in core.EvidenceInput
	if !decode(w, r, &in) {
		return
	}
	item, err := s.Core.PutGapAnswer(r.Context(), uid, in)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, 200, item)
}

// deleteEvidence removes ?id=<answer id>, or every answer without it.
func (s *Server) deleteEvidence(w http.ResponseWriter, r *http.Request) {
	uid, ok := s.owner(w, r)
	if !ok {
		return
	}
	if err := s.Core.DeleteGapAnswer(r.Context(), uid, r.URL.Query().Get("id")); err != nil {
		writeErr(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
