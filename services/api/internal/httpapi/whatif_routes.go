package httpapi

import (
	"net/http"

	"github.com/esharif20/wavelength/services/api/internal/whatif"
)

// WhatIfRoutes are POST /whatif and GET /taste (JR-26), owner-only like the
// other Job Radar reads. Registered through Server.Extra.
type WhatIfRoutes struct {
	Svc *whatif.Service
}

func (wr *WhatIfRoutes) Register(s *Server, m *http.ServeMux) {
	m.HandleFunc("POST /whatif", func(w http.ResponseWriter, r *http.Request) {
		uid, ok := s.owner(w, r)
		if !ok {
			return
		}
		var in struct {
			Skills []string `json:"skills"`
		}
		if !decode(w, r, &in) {
			return
		}
		res, err := wr.Svc.WhatIf(r.Context(), uid, in.Skills)
		if err != nil {
			writeErr(w, r, err)
			return
		}
		writeJSON(w, 200, res)
	})
	m.HandleFunc("GET /taste", func(w http.ResponseWriter, r *http.Request) {
		uid, ok := s.owner(w, r)
		if !ok {
			return
		}
		res, err := wr.Svc.Taste(r.Context(), uid)
		if err != nil {
			writeErr(w, r, err)
			return
		}
		writeJSON(w, 200, res)
	})
}
