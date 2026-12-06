package httpapi

import (
	"encoding/json"
	"errors"
	"io"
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

// coverAxes is the job's steering axes and the letter's place on each (cover v3 C2+C3).
func (s *Server) coverAxes(w http.ResponseWriter, r *http.Request) {
	uid, ok := s.owner(w, r)
	if !ok {
		return
	}
	var in struct {
		Text string `json:"text"`
		// Cover v4 D1: the outline before a letter is written (no text; the same axes, no model call).
		Outline bool `json:"outline"`
	}
	if !decode(w, r, &in) {
		return
	}
	var raw json.RawMessage
	var err error
	if in.Outline {
		raw, err = s.Core.CoverOutline(r.Context(), uid, r.PathValue("event_id"))
	} else {
		raw, err = s.Core.CoverAxes(r.Context(), uid, r.PathValue("event_id"), in.Text)
	}
	if err != nil {
		writeErr(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(raw)
}

// putCoverExample takes an example letter file as the raw body, its name in
// ?name= (Cover v2 part 2). The bytes are the owner's letter: never logged.
func (s *Server) putCoverExample(w http.ResponseWriter, r *http.Request) {
	uid, ok := s.owner(w, r)
	if !ok {
		return
	}
	data, err := io.ReadAll(r.Body)
	var tooBig *http.MaxBytesError
	if errors.As(err, &tooBig) {
		writeJSON(w, 413, map[string]string{"code": "invalid", "message": "the example letter is at most 1 MB"})
		return
	} else if err != nil {
		writeJSON(w, 400, map[string]string{"code": "invalid", "message": "could not read the upload"})
		return
	}
	k, err := s.Core.SetCoverExample(r.Context(), uid, r.URL.Query().Get("name"), data)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, 200, k)
}

func (s *Server) deleteCoverExample(w http.ResponseWriter, r *http.Request) {
	uid, ok := s.owner(w, r)
	if !ok {
		return
	}
	k, err := s.Core.DeleteCoverExample(r.Context(), uid)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, 200, k)
}

// coverParity relays lookahead, links, relevance and realize to tailor (Spaceship parity). The body is the owner's
// letter text: decoded and passed on, never logged.
func (s *Server) coverParity(route string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		uid, ok := s.owner(w, r)
		if !ok {
			return
		}
		var in map[string]json.RawMessage
		if !decode(w, r, &in) {
			return
		}
		raw, err := s.Core.CoverParity(r.Context(), uid, r.PathValue("event_id"), route, in)
		if err != nil {
			writeErr(w, r, err)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(raw)
	}
}
