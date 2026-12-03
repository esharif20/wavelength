package httpapi_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/esharif20/wavelength/services/api/internal/httpapi"

	"github.com/esharif20/wavelength/services/api/internal/store"
)

func TestAuthProfileRoutesAreOwnerOnly(t *testing.T) {
	h := newHarness(t, "dev")
	_, _, _, sbxTok := h.setup(creds{user: "alice"})
	if w := h.do("GET", "/profile", nil, creds{user: "alice"}); w.Code != 404 {
		t.Fatalf("before upload: %d", w.Code)
	}
	_ = h.e.Store.CreateTailoring(ctx, store.Tailoring{ID: store.UserDocID("alice", "ev1"), UID: "alice", EventID: "ev1",
		Status: "ready", Bullets: []store.TailoredBullet{{BulletID: "b1", Original: "x"}}})
	routes := []struct {
		method, path string
		body         any
		ok           int
	}{
		{"POST", "/profile/cv", map[string]any{"tex": "\\documentclass{article}"}, 200},
		{"GET", "/profile", nil, 200},
		{"PATCH", "/profile", map[string]any{"stretch": 0.4, "target_role": "SRE"}, 200},
		{"GET", "/profile/cv", nil, 200},
		{"GET", "/inbox?within=3d", nil, 200},
		{"POST", "/jobs/paste", map[string]any{"title": "SRE", "company": "Acme", "text": "Run things."}, 201},
		{"POST", "/jobs/capture", map[string]any{"text": "SRE\nAcme\n- Run things."}, 201},
		{"GET", "/applications", nil, 200},
		{"POST", "/admin/expire", nil, 200},
		{"GET", "/tailorings/ev1", nil, 200},
		{"POST", "/tailorings/ev1/render", map[string]any{"choices": map[string]int{"b1": 2}}, 200},
		{"GET", "/cover/ev1/stream", nil, 200},
		{"PUT", "/profile/cover", map[string]any{"prompt": "p", "example": "e"}, 200},
		{"GET", "/profile/cover", nil, 200},
		{"PUT", "/profile/facts", map[string]any{"degree_level": "bachelor"}, 200},
		{"GET", "/profile/facts", nil, 200},
		{"PUT", "/profile/learn", map[string]any{"skills": []string{"Rust"}}, 200},
		{"POST", "/cover/ev1/check", map[string]any{"text": "I build Go services."}, 200},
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

func TestExtraRoutesGetAuthHelpersAndCORS(t *testing.T) {
	h := newHarness(t, "dev")
	h.srv.Extra = append(h.srv.Extra, func(s *httpapi.Server, m *http.ServeMux) {
		m.HandleFunc("GET /jobs/search", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(299) })
	})
	h.h = h.srv.Handler()
	r := httptest.NewRequest("GET", "/jobs/search", nil)
	r.Header.Set("Origin", "https://app.example.org")
	w := httptest.NewRecorder()
	h.h.ServeHTTP(w, r)
	if w.Code != 299 || w.Header().Get("Access-Control-Allow-Origin") != "https://app.example.org" {
		t.Fatalf("extra route: %d %v", w.Code, w.Header())
	}
}

func TestApplicationsAreScopedToCaller(t *testing.T) {
	h := newHarness(t, "dev")
	h.mustJSON(h.do("POST", "/profile/cv", map[string]any{"tex": "x"}, creds{user: "alice"}), 200, nil)
	h.mustJSON(h.do("POST", "/profile/cv", map[string]any{"tex": "x"}, creds{user: "bob"}), 200, nil)
	var pasted struct {
		EventID string `json:"event_id"`
	}
	h.mustJSON(h.do("POST", "/jobs/paste", map[string]any{"title": "SRE", "company": "Acme", "text": "Run things."}, creds{user: "alice"}), 201, &pasted)
	path := "/applications/" + pasted.EventID
	if w := h.do("POST", path, map[string]any{"state": "shortlist"}, creds{user: "alice"}); w.Code != 200 {
		t.Fatalf("alice shortlist: %d %s", w.Code, w.Body)
	}
	// bob has no delivery or application for alice's paste.
	if w := h.do("POST", path, map[string]any{"state": "shortlist"}, creds{user: "bob"}); w.Code != 404 {
		t.Fatalf("bob shortlist of alice's job: %d", w.Code)
	}
	var apps []store.Application
	h.mustJSON(h.do("GET", "/applications", nil, creds{user: "bob"}), 200, &apps)
	if len(apps) != 0 {
		t.Fatalf("bob sees %d applications", len(apps))
	}
	if w := h.do("POST", path, map[string]any{"state": "skipped", "skip_reason": "nope"}, creds{user: "alice"}); w.Code != 400 {
		t.Fatalf("bad skip reason: %d", w.Code)
	}
	if w := h.do("GET", "/inbox?within=2w", nil, creds{user: "alice"}); w.Code != 400 {
		t.Fatalf("bad window: %d", w.Code)
	}
}
