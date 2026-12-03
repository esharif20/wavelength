package httpapi_test

import "testing"

func TestPushDeviceRoutes(t *testing.T) {
	h := newHarness(t, "dev")
	_, _, _, sbxTok := h.setup(creds{user: "alice"})
	alice := creds{user: "alice"}
	tok := map[string]any{"fcm_token": "fcm-token-1"}
	if w := h.do("POST", "/push/devices", tok, alice); w.Code != 404 {
		t.Fatalf("no profile yet: %d %s", w.Code, w.Body)
	}
	h.mustJSON(h.do("POST", "/profile/cv", map[string]any{"tex": "\\documentclass{article}"}, alice), 200, nil)
	for _, c := range []struct {
		method string
		who    creds
		body   map[string]any
		want   int
	}{
		{"POST", creds{sandbox: sbxTok}, tok, 403},
		{"POST", creds{}, tok, 401},
		{"POST", alice, map[string]any{"fcm_token": ""}, 400},
		{"POST", alice, tok, 204},
		{"POST", alice, tok, 204},
	} {
		if w := h.do(c.method, "/push/devices", c.body, c.who); w.Code != c.want {
			t.Errorf("%s %v: %d want %d %s", c.method, c.body, w.Code, c.want, w.Body)
		}
	}
	if d, _ := h.e.Store.PushState("alice"); d != 1 {
		t.Fatalf("devices %d", d)
	}
	if w := h.do("DELETE", "/push/devices", tok, alice); w.Code != 204 {
		t.Fatalf("delete: %d", w.Code)
	}
	if d, _ := h.e.Store.PushState("alice"); d != 0 {
		t.Fatalf("devices after delete %d", d)
	}
	if w := h.do("POST", "/admin/push-tick", nil, creds{sandbox: sbxTok}); w.Code != 403 {
		t.Fatalf("tick as sandbox: %d", w.Code)
	}
	h.mustJSON(h.do("POST", "/admin/push-tick", nil, alice), 200, nil)
}
