package httpapi_test

import (
	"strings"
	"testing"

	"github.com/esharif20/wavelength/services/api/internal/store"
)

// JR-60: eligibility answers are private (not in GET /profile), checked,
// and go with the profile.
func TestFactsArePrivateAndDeletedWithProfile(t *testing.T) {
	h := newHarness(t, "dev")
	alice := creds{user: "alice"}
	h.mustJSON(h.do("POST", "/profile/cv", map[string]any{"tex": "x"}, alice), 200, nil)
	in := map[string]any{"degree_level": "Master", "degree_class": "2:1", "grad_year": 2026,
		"right_to_work": []string{"GB"}, "languages": []string{"english"}}
	var f store.Facts
	h.mustJSON(h.do("PUT", "/profile/facts", in, alice), 200, &f)
	if f.DegreeLevel != "master" || f.RightToWork[0] != "gb" {
		t.Fatalf("normalised: %+v", f)
	}
	var got store.Facts
	h.mustJSON(h.do("GET", "/profile/facts", nil, alice), 200, &got)
	if got.GradYear != 2026 || got.Nationalities != nil {
		t.Fatalf("read back: %+v", got)
	}
	if w := h.do("GET", "/profile", nil, alice); strings.Contains(w.Body.String(), "grad_year") {
		t.Fatalf("facts leak into GET /profile: %s", w.Body)
	}
	if w := h.do("PUT", "/profile/facts", map[string]any{"degree_class": "third-ish"}, alice); w.Code != 400 {
		t.Fatalf("bad class: %d", w.Code)
	}
	if w := h.do("DELETE", "/profile", nil, alice); w.Code != 204 {
		t.Fatalf("delete: %d", w.Code)
	}
	if w := h.do("GET", "/profile/facts", nil, alice); w.Code != 404 {
		t.Fatalf("facts after delete: %d", w.Code)
	}
}
