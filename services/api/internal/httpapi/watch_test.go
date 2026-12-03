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
	var got struct{ IDs []string }
	h.mustJSON(h.do("GET", "/companies/watched", nil, alice), 200, &got)
	if got.IDs == nil || len(got.IDs) != 0 {
		t.Fatalf("none watched: %#v", got.IDs)
	}
	h.e.Store.PutCompany("beta")
	for _, id := range []string{"acme", "beta"} {
		if w := h.do("POST", "/companies/"+id+"/watch", nil, alice); w.Code != 204 {
			t.Fatalf("watch %s: %d", id, w.Code)
		}
	}
	h.mustJSON(h.do("GET", "/companies/watched", nil, alice), 200, &got)
	if len(got.IDs) != 2 || got.IDs[0] != "acme" || got.IDs[1] != "beta" {
		t.Fatalf("watched: %v", got.IDs)
	}
	if w := h.do("GET", "/companies/watched", nil, creds{sandbox: sbxTok}); w.Code != 403 {
		t.Fatalf("sandbox: %d", w.Code)
	}
}
