package httpapi_test

import "testing"

// The Cover tab's warm-up: answered at once for a signed-in owner, refused without one.
func TestCoverWarmRoute(t *testing.T) {
	h := newHarness(t, "dev")
	h.setup(creds{user: "alice"})
	for i := 0; i < 2; i++ { // the second within the minute is a no-op, still 204
		if w := h.do("POST", "/cover/warm", nil, creds{user: "alice"}); w.Code != 204 {
			t.Fatalf("warm %d: %d %s", i, w.Code, w.Body.String())
		}
	}
	if w := h.do("POST", "/cover/warm", nil, creds{}); w.Code != 401 {
		t.Fatalf("anonymous warm: %d", w.Code)
	}
}

// Opening a job starts its company search: a state comes back for the owner, a bad id is refused, no one else gets in.
func TestCoverResearchRoute(t *testing.T) {
	h := newHarness(t, "dev")
	h.setup(creds{user: "alice"})
	if w := h.do("POST", "/cover/ev1/research", nil, creds{user: "alice"}); w.Code != 200 {
		t.Fatalf("research: %d %s", w.Code, w.Body.String())
	}
	if w := h.do("POST", "/cover/..%2Fx/research", nil, creds{user: "alice"}); w.Code != 400 && w.Code != 404 {
		t.Fatalf("bad id: %d", w.Code)
	}
	if w := h.do("POST", "/cover/ev1/research", nil, creds{}); w.Code != 401 {
		t.Fatalf("anonymous: %d", w.Code)
	}
}
