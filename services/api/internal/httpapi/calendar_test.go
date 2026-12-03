package httpapi_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/store"
)

func TestCalendarFeedTokens(t *testing.T) {
	h := newHarness(t, "dev")
	_, _, _, sbxTok := h.setup(creds{user: "alice"})
	alice := creds{user: "alice"}
	if w := h.do("POST", "/calendar/token", nil, alice); w.Code != 404 {
		t.Fatalf("before a CV: %d", w.Code)
	}
	if w := h.do("POST", "/calendar/token", nil, creds{sandbox: sbxTok}); w.Code != 403 {
		t.Fatalf("sandbox: %d", w.Code)
	}
	h.mustJSON(h.do("POST", "/profile/cv", map[string]any{"tex": "\\documentclass{article}"}, alice), 200, nil)
	ctx := context.Background()
	sl := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	if err := h.e.Store.PutApplication(ctx, store.Application{ID: store.UserDocID("alice", "j1"), UID: "alice", EventID: "j1",
		State: "shortlist", ShortlistedAt: &sl, Event: store.DeliveryEvent{Title: "Backend Engineer", Company: "Acme", ClosesAt: "2026-12-20"}}); err != nil {
		t.Fatal(err)
	}
	var tok struct{ Token, Path string }
	h.mustJSON(h.do("POST", "/calendar/token", nil, alice), 200, &tok)
	if len(tok.Token) < 40 || tok.Path != "/calendar/"+tok.Token+".ics" {
		t.Fatalf("%+v", tok)
	}
	// No sign-in: the token is the credential.
	w := h.do("GET", tok.Path, nil, creds{})
	if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/calendar") ||
		!strings.Contains(w.Body.String(), "SUMMARY:Closes: Backend Engineer at Acme") ||
		!strings.Contains(w.Header().Get("Cache-Control"), "private") {
		t.Fatalf("feed %d %v %s", w.Code, w.Header(), w.Body)
	}
	p, _ := h.e.Store.GetProfile(ctx, "alice")
	if strings.Contains(p.CalendarTokenHash, tok.Token) || p.CalendarTokenHash == "" {
		t.Fatal("token stored in the clear, or not at all")
	}
	// The token survives a CV re-upload.
	h.mustJSON(h.do("POST", "/profile/cv", map[string]any{"tex": "\\documentclass{article}%2"}, alice), 200, nil)
	if w := h.do("GET", tok.Path, nil, creds{}); w.Code != 200 {
		t.Fatalf("after re-upload: %d", w.Code)
	}
	// Rotating kills the old URL.
	var tok2 struct{ Token, Path string }
	h.mustJSON(h.do("POST", "/calendar/token", nil, alice), 200, &tok2)
	if w := h.do("GET", tok.Path, nil, creds{}); w.Code != 404 {
		t.Fatalf("old token after rotate: %d", w.Code)
	}
	for _, path := range []string{tok2.Path[:len(tok2.Path)-4], "/calendar/short.ics", "/calendar/" + strings.Repeat("A", 43) + ".ics"} {
		if w := h.do("GET", path, nil, creds{}); w.Code != 404 {
			t.Errorf("%s: %d", path, w.Code)
		}
	}
	// Turning it off, then deleting the profile, both end the feed.
	if w := h.do("DELETE", "/calendar/token", nil, alice); w.Code != 204 {
		t.Fatalf("drop: %d", w.Code)
	}
	if w := h.do("GET", tok2.Path, nil, creds{}); w.Code != 404 {
		t.Fatalf("after drop: %d", w.Code)
	}
	var tok3 struct{ Token, Path string }
	h.mustJSON(h.do("POST", "/calendar/token", nil, alice), 200, &tok3)
	p, _ = h.e.Store.GetProfile(ctx, "alice")
	p.Status = store.ProfileDeleting
	_ = h.e.Store.PutProfile(ctx, p)
	if w := h.do("GET", tok3.Path, nil, creds{}); w.Code != 404 {
		t.Fatalf("while deleting: %d", w.Code)
	}
	if w := h.do("DELETE", "/profile", nil, alice); w.Code != 204 {
		t.Fatalf("delete profile: %d %s", w.Code, w.Body)
	}
	if w := h.do("GET", tok3.Path, nil, creds{}); w.Code != 404 {
		t.Fatalf("after DELETE /profile: %d", w.Code)
	}
}

// Review JR-27 #2: the feed token is a credential; a failed request must
// not write it to the logs.
func TestCalendarTokenNotLogged(t *testing.T) {
	h := newHarness(t, "dev")
	h.setup(creds{user: "alice"})
	alice := creds{user: "alice"}
	h.mustJSON(h.do("POST", "/profile/cv", map[string]any{"tex": "\\documentclass{article}"}, alice), 200, nil)
	var tok struct{ Token, Path string }
	h.mustJSON(h.do("POST", "/calendar/token", nil, alice), 200, &tok)
	var buf bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	defer slog.SetDefault(old)
	h.e.Store.Fail = errors.New("firestore unavailable")
	w := h.do("GET", tok.Path, nil, creds{})
	h.e.Store.Fail = nil
	if w.Code != 500 || !strings.Contains(buf.String(), "request failed") {
		t.Fatalf("setup: %d %q", w.Code, buf.String())
	}
	if strings.Contains(buf.String(), tok.Token) {
		t.Fatalf("token in log: %s", buf.String())
	}
}
