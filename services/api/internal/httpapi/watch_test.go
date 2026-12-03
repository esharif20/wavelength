package httpapi_test

import "testing"

func TestCompanyWatchRoutes(t *testing.T) {
	h := newHarness(t, "dev")
	_, _, _, sbxTok := h.setup(creds{user: "alice"})
	alice := creds{user: "alice"}
	h.e.Store.PutCompany("acme")
	h.mustJSON(h.do("POST", "/profile/cv", map[string]any{"tex": "\\documentclass{article}"}, alice), 200, nil)
	for _, c := range []struct {
		method string
		who    creds
		path   string
		want   int
	}{
		{"POST", creds{sandbox: sbxTok}, "/companies/acme/watch", 403},
		{"POST", creds{}, "/companies/acme/watch", 401},
		{"POST", creds{user: "eve"}, "/companies/acme/watch", 403},
		{"POST", alice, "/companies/nope/watch", 404},
		{"POST", alice, "/companies/acme/watch", 204},
		{"DELETE", alice, "/companies/acme/watch", 204},
		{"DELETE", alice, "/companies/acme/watch", 204},
	} {
		if w := h.do(c.method, c.path, nil, c.who); w.Code != c.want {
			t.Errorf("%s %s: %d want %d %s", c.method, c.path, w.Code, c.want, w.Body)
		}
	}
	if w := h.do("POST", "/companies/acme/watch", nil, alice); w.Code != 204 || len(h.e.Store.Watchers("acme")) != 1 {
		t.Fatalf("watch: %d %v", w.Code, h.e.Store.Watchers("acme"))
	}
}
