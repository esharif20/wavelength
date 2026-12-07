package httpapi_test

import (
	"bytes"
	"fmt"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/esharif20/wavelength/services/api/internal/store"
	"github.com/esharif20/wavelength/services/api/internal/tailor"
	"github.com/esharif20/wavelength/services/api/internal/testutil"
)

func TestCoverStreamSSE(t *testing.T) {
	h := newHarness(t, "dev")
	h.mustJSON(h.do("POST", "/profile/cv", map[string]any{"tex": "x"}, creds{user: "alice"}), 200, &store.Profile{})
	w := h.do("POST", "/cover/ev1/stream", map[string]any{"warmth": 0.2, "from": "Hi"}, creds{user: "alice"})
	if w.Code != 200 || w.Header().Get("Content-Type") != "text/event-stream" ||
		w.Header().Get("Cache-Control") != "no-cache" || w.Header().Get("X-Accel-Buffering") != "no" {
		t.Fatalf("%d %v", w.Code, w.Header())
	}
	body := w.Body.String()
	if !strings.HasPrefix(body, "event: chunk\ndata: {") || !strings.HasSuffix(body, "}\n\n") || !strings.Contains(body, "event: done\n") {
		t.Fatalf("body %q", body)
	}
	c := h.e.Cover.Calls[0]
	if c.Dials.Warmth != 0.2 || c.Dials.Technical != 0.5 || c.Prefix != "Hi" {
		t.Fatalf("request %+v", c)
	}
}

func TestCoverStreamErrorsBeforeFirstEvent(t *testing.T) {
	h := newHarness(t, "dev")
	h.mustJSON(h.do("POST", "/profile/cv", map[string]any{"tex": "x"}, creds{user: "alice"}), 200, &store.Profile{})
	h.e.Cover.Err = tailor.ErrBudget
	if w := h.do("GET", "/cover/ev1/stream", nil, creds{user: "alice"}); w.Code != 429 || !strings.Contains(w.Body.String(), "budget_exhausted") {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	h.e.Cover.Err = tailor.ErrUnavailable // QA B4: Gemini down is a 503 the UI can word
	if w := h.do("GET", "/cover/ev1/stream", nil, creds{user: "alice"}); w.Code != 503 || !strings.Contains(w.Body.String(), "model_unavailable") {
		t.Fatalf("model down: %d %s", w.Code, w.Body)
	}
	if w := h.do("GET", "/cover/ev1/stream?warmth=abc", nil, creds{user: "alice"}); w.Code != 400 {
		t.Fatalf("bad dial %d", w.Code)
	}
	if w := h.do("GET", "/cover/ev1/stream?length=2", nil, creds{user: "alice"}); w.Code != 400 {
		t.Fatalf("range %d", w.Code)
	}
}

// e2e-live #9: the kept letter text never rides in a URL (request logs keep URLs). GET takes the
// dials only; a GET that still sends from is refused, and nothing is generated.
func TestCoverStreamFromOnlyInBody(t *testing.T) {
	h := newHarness(t, "dev")
	h.mustJSON(h.do("POST", "/profile/cv", map[string]any{"tex": "x"}, creds{user: "alice"}), 200, &store.Profile{})
	if w := h.do("GET", "/cover/ev1/stream?from=Hi", nil, creds{user: "alice"}); w.Code != 400 {
		t.Fatalf("GET with from: %d", w.Code)
	}
	if len(h.e.Cover.Calls) != 0 {
		t.Fatalf("a refused request generated: %+v", h.e.Cover.Calls)
	}
	if w := h.do("GET", "/cover/ev1/stream?warmth=0.7", nil, creds{user: "alice"}); w.Code != 200 || h.e.Cover.Calls[0].Dials.Warmth != 0.7 {
		t.Fatalf("GET dials only: %d", w.Code)
	}
	if w := h.do("POST", "/cover/ev1/stream", map[string]any{"length": 2}, creds{user: "alice"}); w.Code != 400 {
		t.Fatalf("POST out of range: %d", w.Code)
	}
}

// Cover v2: the letter's frame (header, greeting, sign-off, length checks)
// from tailor's done event is stored with the note, so a saved letter
// reopens whole.
func TestCoverStreamStoresTheLetterFrame(t *testing.T) {
	h := newHarness(t, "dev")
	h.mustJSON(h.do("POST", "/profile/cv", map[string]any{"tex": "x"}, creds{user: "alice"}), 200, &store.Profile{})
	h.e.Cover.Body = strings.Replace(testutil.CoverBody, `"model":"fake"}`, `"model":"fake","letter":{"header":["Alex Example","a@example.org"],"salutation":"Dear Hiring Manager,","sign_off":["Kind regards,","Alex Example"],"words":1,"lint":[],"lengths":[{"para":0,"name":"Opening","words":1,"min":60,"max":90,"ok":false}]}}`, 1)
	if w := h.do("POST", "/cover/ev1/stream", map[string]any{}, creds{user: "alice"}); w.Code != 200 {
		t.Fatalf("%d", w.Code)
	}
	var got store.Tailoring
	h.mustJSON(h.do("GET", "/tailorings/ev1", nil, creds{user: "alice"}), 200, &got)
	l := got.Cover.Letter
	if l == nil || l.Header[0] != "Alex Example" || l.Salutation != "Dear Hiring Manager," || l.SignOff[1] != "Alex Example" ||
		len(l.Lengths) != 1 || l.Lengths[0].Min != 60 || l.Lengths[0].OK {
		t.Fatalf("letter %+v", l)
	}
}

func TestCoverExampleUploadRoute(t *testing.T) {
	h := newHarness(t, "dev")
	h.mustJSON(h.do("POST", "/profile/cv", map[string]any{"tex": "x"}, creds{user: "alice"}), 200, &store.Profile{})
	put := func(name string, body []byte, user string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("PUT", "/profile/cover/example?name="+url.QueryEscape(name), bytes.NewReader(body))
		if user != "" {
			r.Header.Set("X-Dev-User", user)
		}
		w := httptest.NewRecorder()
		h.h.ServeHTTP(w, r)
		return w
	}
	if w := put("a.txt", []byte("Hi."), ""); w.Code != 401 {
		t.Fatalf("anonymous: %d", w.Code)
	}
	var k store.CoverKit
	h.mustJSON(put("letter.txt", []byte("Dear team,\n\nHello."), "alice"), 200, &k)
	if k.Example != "Dear team,\n\nHello." || k.ExampleFile != "letter.txt" {
		t.Fatalf("%+v", k)
	}
	if w := put("big.txt", bytes.Repeat([]byte("a"), 1<<20+10), "alice"); w.Code != 413 {
		t.Fatalf("over 1 MB: %d", w.Code)
	}
	if w := put("a.pdf", []byte("%PDF"), "alice"); w.Code != 400 {
		t.Fatalf("pdf: %d", w.Code)
	}
	k = store.CoverKit{}
	h.mustJSON(h.do("DELETE", "/profile/cover/example", nil, creds{user: "alice"}), 200, &k)
	if k.Example != "" || k.ExampleFile != "" {
		t.Fatalf("after delete %+v", k)
	}
}

// Spaceship parity: leads and controls ride through to tailor on a note continuation.
func TestCoverStreamPassesLeadsAndControlsToTailor(t *testing.T) {
	h := newHarness(t, "dev")
	h.mustJSON(h.do("POST", "/profile/cv", map[string]any{"tex": "x"}, creds{user: "alice"}), 200, &store.Profile{})
	body := map[string]any{"from": "I build systems. ",
		"leads":    []map[string]any{{"phrase": "I [build] systems", "keyword": "build"}},
		"controls": []map[string]any{{"dimension": "tone", "value": "warm", "strength": "strong"}}}
	if w := h.do("POST", "/cover/ev1/stream", body, creds{user: "alice"}); w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	c := h.e.Cover.Calls[len(h.e.Cover.Calls)-1]
	if len(c.Leads) != 1 || c.Leads[0].Keyword != "build" || len(c.Controls) != 1 || c.Controls[0].Strength != "strong" {
		t.Fatalf("request %+v", c)
	}
	n := len(h.e.Cover.Calls)
	body["controls"] = []map[string]any{{"dimension": "tone", "value": "warm", "strength": "huge"}}
	if w := h.do("POST", "/cover/ev1/stream", body, creds{user: "alice"}); w.Code != 400 || len(h.e.Cover.Calls) != n {
		t.Fatalf("bad strength: %d", w.Code)
	}
	body["controls"] = nil
	body["mode"] = "sentence"
	if w := h.do("POST", "/cover/ev1/stream", body, creds{user: "alice"}); w.Code != 400 {
		t.Fatalf("leads on a sentence rewrite: %d", w.Code)
	}
}

// Cover feel 2: a lead's source (letter, ad or cv) rides through to tailor; any other source is refused.
func TestCoverStreamPassesLeadSource(t *testing.T) {
	h := newHarness(t, "dev")
	h.mustJSON(h.do("POST", "/profile/cv", map[string]any{"tex": "x"}, creds{user: "alice"}), 200, &store.Profile{})
	body := map[string]any{"from": "I build systems. ",
		"leads": []map[string]any{{"phrase": "I [build] systems", "keyword": "build", "source": "letter"},
			{"phrase": "on-call rota", "keyword": "on-call rota", "source": "ad"}, {"phrase": "a [b]", "keyword": "b"},
			{"phrase": "Ran Kubernetes clusters", "keyword": "Ran Kubernetes clusters", "source": "cv"}}}
	if w := h.do("POST", "/cover/ev1/stream", body, creds{user: "alice"}); w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	c := h.e.Cover.Calls[len(h.e.Cover.Calls)-1]
	if len(c.Leads) != 4 || c.Leads[0].Source != "letter" || c.Leads[1].Source != "ad" || c.Leads[2].Source != "" || c.Leads[3].Source != "cv" {
		t.Fatalf("leads %+v", c.Leads)
	}
	n := len(h.e.Cover.Calls)
	body["leads"] = []map[string]any{{"phrase": "a [b]", "keyword": "b", "source": "research"}}
	if w := h.do("POST", "/cover/ev1/stream", body, creds{user: "alice"}); w.Code != 400 || len(h.e.Cover.Calls) != n {
		t.Fatalf("bad source: %d", w.Code)
	}
}

// The four parity calls relay to tailor with the owner's uid and the path's event id, whatever the body says.
func TestCoverParityRoutesInjectUIDAndEventID(t *testing.T) {
	h := newHarness(t, "dev")
	h.mustJSON(h.do("POST", "/profile/cv", map[string]any{"tex": "x"}, creds{user: "alice"}), 200, &store.Profile{})
	for route, body := range map[string]map[string]any{
		"lookahead": {"text": "I build.", "taken": []string{"tone"}, "reveal": true},
		"links":     {"text": "I build.", "focus": map[string]any{"kind": "tip", "text": "Go."}},
		"relevance": {"text": "I build.", "tip": "Go.", "leads": []string{"a [b]"}},
		"realize":   {"controls": []map[string]any{{"dimension": "tone", "value": "warm", "strength": "slight"}}, "sentences": []map[string]any{{"i": 0, "text": "Hi."}}},
	} {
		if route != "lookahead" {
			body["reveal"] = true // not this route's field: dropped
		}
		body["uid"], body["event_id"], body["extra"] = "mallory", "other", "x"
		if w := h.do("POST", "/cover/ev1/"+route, body, creds{user: "alice"}); w.Code != 200 || !strings.Contains(w.Body.String(), `"ok":true`) {
			t.Fatalf("%s: %d %s", route, w.Code, w.Body)
		}
		c := h.e.Cover.ParityCalls[len(h.e.Cover.ParityCalls)-1]
		if c.Route != route || c.Body["uid"] != "alice" || c.Body["event_id"] != "ev1" || c.Body["extra"] != nil {
			t.Fatalf("%s: %+v", route, c)
		}
		// plook: lookahead's reveal (the owner's double click) reaches tailor; no other route carries it.
		if got := c.Body["reveal"]; (route == "lookahead") != (fmt.Sprintf("%s", got) == "true") {
			t.Fatalf("%s: reveal %v in %+v", route, got, c.Body)
		}
	}
	if w := h.do("POST", "/cover/ev1/links", map[string]any{"text": "x"}, creds{}); w.Code != 401 && w.Code != 403 {
		t.Fatalf("no credentials: %d", w.Code)
	}
	h.e.Cover.Err = tailor.ErrFastSpent
	if w := h.do("POST", "/cover/ev1/realize", map[string]any{"controls": []any{}, "sentences": []any{}}, creds{user: "alice"}); w.Code != 429 || !strings.Contains(w.Body.String(), "fast_spent") {
		t.Fatalf("spent: %d %s", w.Code, w.Body)
	}
	h.e.Cover.Err = tailor.ErrUnavailable
	if w := h.do("POST", "/cover/ev1/lookahead", map[string]any{"text": "x"}, creds{user: "alice"}); w.Code != 503 {
		t.Fatalf("down: %d", w.Code)
	}
}
