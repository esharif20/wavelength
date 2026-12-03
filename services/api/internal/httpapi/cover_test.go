package httpapi_test

import (
	"bytes"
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
