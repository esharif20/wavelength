package httpapi_test

import (
	"strings"
	"testing"

	"github.com/esharif20/wavelength/services/api/internal/store"
	"github.com/esharif20/wavelength/services/api/internal/tailor"
)

func TestCoverStreamSSE(t *testing.T) {
	h := newHarness(t, "dev")
	h.mustJSON(h.do("POST", "/profile/cv", map[string]any{"tex": "x"}, creds{user: "alice"}), 200, &store.Profile{})
	w := h.do("GET", "/cover/ev1/stream?warmth=0.2&from=Hi", nil, creds{user: "alice"})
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
