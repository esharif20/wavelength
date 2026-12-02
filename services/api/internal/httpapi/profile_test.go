package httpapi_test

import (
	"testing"

	"github.com/esharif20/wavelength/services/api/internal/store"
)

func TestAuthProfileRoutesAreOwnerOnly(t *testing.T) {
	h := newHarness(t, "dev")
	_, _, _, sbxTok := h.setup(creds{user: "alice"})
	if w := h.do("GET", "/profile", nil, creds{user: "alice"}); w.Code != 404 {
		t.Fatalf("before upload: %d", w.Code)
	}
	routes := []struct {
		method, path string
		body         any
		ok           int
	}{
		{"POST", "/profile/cv", map[string]any{"tex": "\\documentclass{article}"}, 200},
		{"GET", "/profile", nil, 200},
		{"PATCH", "/profile", map[string]any{"stretch": 0.4, "target_role": "SRE"}, 200},
		{"POST", "/admin/expire", nil, 200},
		{"DELETE", "/profile", nil, 204}, // last: it removes the profile
	}
	for _, rt := range routes {
		name := rt.method + " " + rt.path
		if w := h.do(rt.method, rt.path, rt.body, creds{}); w.Code != 401 {
			t.Errorf("%s with no credentials: %d", name, w.Code)
		}
		if w := h.do(rt.method, rt.path, rt.body, creds{user: "eve"}); w.Code != 403 {
			t.Errorf("%s as non-allowlisted user: %d", name, w.Code)
		}
		if w := h.do(rt.method, rt.path, rt.body, creds{sandbox: sbxTok}); w.Code != 403 {
			t.Errorf("%s with a valid sandbox token: %d", name, w.Code)
		}
		// A bearer string in dev mode must not pass as the scheduler's token.
		if w := h.do(rt.method, rt.path, rt.body, creds{bearer: "anything"}); w.Code != 401 {
			t.Errorf("%s with a stray bearer in dev mode: %d", name, w.Code)
		}
		if w := h.do(rt.method, rt.path, rt.body, creds{user: "alice"}); w.Code != rt.ok {
			t.Errorf("%s as owner: %d, want %d: %s", name, w.Code, rt.ok, w.Body)
		}
	}
}

func TestProfileIsScopedToCaller(t *testing.T) {
	h := newHarness(t, "dev")
	var p store.Profile
	h.mustJSON(h.do("POST", "/profile/cv", map[string]any{"tex": "x"}, creds{user: "alice"}), 200, &p)
	if w := h.do("GET", "/profile", nil, creds{user: "bob"}); w.Code != 404 {
		t.Fatalf("bob sees a profile: %d", w.Code)
	}
	// bob's DELETE /profile only ever touches bob's data.
	if w := h.do("DELETE", "/profile", nil, creds{user: "bob"}); w.Code != 204 {
		t.Fatalf("bob delete: %d", w.Code)
	}
	if w := h.do("GET", "/profile", nil, creds{user: "alice"}); w.Code != 200 {
		t.Fatalf("alice lost her profile: %d", w.Code)
	}
	// The profile subscription is changed only through /profile.
	if w := h.do("PATCH", "/subscriptions/"+p.SubID, map[string]any{"threshold": 0.5}, creds{user: "alice"}); w.Code != 400 {
		t.Fatalf("PATCH profile sub via /subscriptions: %d", w.Code)
	}
	if w := h.do("DELETE", "/subscriptions/"+p.SubID, nil, creds{user: "alice"}); w.Code != 403 {
		t.Fatalf("DELETE profile sub via /subscriptions: %d", w.Code)
	}
	if w := h.do("GET", "/subscriptions/"+p.SubID, nil, creds{user: "bob"}); w.Code != 403 {
		t.Fatalf("bob reads alice's profile sub: %d", w.Code)
	}
	if w := h.do("PATCH", "/profile", map[string]any{"stretch": 3}, creds{user: "alice"}); w.Code != 400 {
		t.Fatalf("bad stretch: %d", w.Code)
	}
}
