package httpapi_test

import "testing"

func TestCVPDF(t *testing.T) {
	h := newHarness(t, "dev")
	_, _, _, sbxTok := h.setup(creds{user: "alice"})
	alice := creds{user: "alice"}
	if w := h.do("POST", "/profile/cv/pdf", nil, alice); w.Code != 404 {
		t.Fatalf("before a CV: %d", w.Code)
	}
	if w := h.do("POST", "/profile/cv/pdf", nil, creds{sandbox: sbxTok}); w.Code != 403 {
		t.Fatalf("sandbox: %d", w.Code)
	}
	h.mustJSON(h.do("POST", "/profile/cv", map[string]any{"tex": "\\documentclass{article}"}, alice), 200, nil)
	var res struct {
		PDFURL string `json:"pdf_url"`
		Pages  int    `json:"pages"`
	}
	h.mustJSON(h.do("POST", "/profile/cv/pdf", nil, alice), 200, &res)
	if res.PDFURL == "" || res.Pages != 1 {
		t.Fatalf("%+v", res)
	}
	if h.do("DELETE", "/profile", nil, alice).Code != 204 {
		t.Fatal("delete")
	}
	if w := h.do("POST", "/profile/cv/pdf", nil, alice); w.Code != 404 {
		t.Fatalf("after DELETE: %d", w.Code)
	}
}
