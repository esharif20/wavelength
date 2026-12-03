package httpapi_test

import (
	"testing"

	"github.com/esharif20/wavelength/services/api/internal/httpapi"
	"github.com/esharif20/wavelength/services/api/internal/search"
	"github.com/esharif20/wavelength/services/api/internal/testutil"
	"github.com/esharif20/wavelength/services/api/internal/whatif"
)

func TestWhatIfRoutes(t *testing.T) {
	h := newHarness(t, "dev")
	e := h.e
	svc := &whatif.Service{
		Profiles: &search.Profiles{Store: e.Store, Blob: e.Blob, Concepts: testutil.Concepts()},
		Archive:  &search.Archive{Blob: e.Blob, Lister: search.MemLister{Mem: e.Blob}, Now: e.Clock.Now},
		Embed:    e.Embed, Concepts: testutil.Concepts(), Store: e.Store, Blob: e.Blob,
	}
	h.srv.Extra = append(h.srv.Extra, (&httpapi.WhatIfRoutes{Svc: svc}).Register)
	h.h = h.srv.Handler()
	_, _, _, sbxTok := h.setup(creds{user: "alice"})
	routes := []struct {
		method, path string
		body         any
	}{{"POST", "/whatif", map[string]any{"skills": []string{"Rust"}}}, {"GET", "/taste", nil}}
	for _, rt := range routes {
		if w := h.do(rt.method, rt.path, rt.body, creds{user: "alice"}); w.Code != 404 {
			t.Errorf("%s before CV: %d %s", rt.path, w.Code, w.Body)
		}
		if w := h.do(rt.method, rt.path, rt.body, creds{sandbox: sbxTok}); w.Code != 403 {
			t.Errorf("%s sandbox: %d", rt.path, w.Code)
		}
		if w := h.do(rt.method, rt.path, rt.body, creds{user: "eve"}); w.Code != 403 {
			t.Errorf("%s not allowlisted: %d", rt.path, w.Code)
		}
	}
	h.mustJSON(h.do("POST", "/profile/cv", map[string]any{"tex": "\\documentclass{article}"}, creds{user: "alice"}), 200, nil)
	var wi whatif.WhatIfResult
	h.mustJSON(h.do("POST", "/whatif", map[string]any{"skills": []string{"Rust", "Go"}}, creds{user: "alice"}), 200, &wi)
	if len(wi.Skills) != 2 || wi.Skills[0].Skill != "Rust" {
		t.Fatalf("%+v", wi)
	}
	var ts whatif.TasteResult
	h.mustJSON(h.do("GET", "/taste", nil, creds{user: "alice"}), 200, &ts)
	if ts.Proposals == nil {
		t.Fatal("proposals must be [] not null")
	}
	if w := h.do("POST", "/whatif", map[string]any{"skills": []string{}}, creds{user: "alice"}); w.Code != 400 {
		t.Fatalf("empty skills: %d", w.Code)
	}
}
