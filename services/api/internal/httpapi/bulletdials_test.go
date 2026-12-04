package httpapi_test

import (
	"testing"

	"github.com/esharif20/wavelength/services/api/internal/testutil"
)

// GET /profile/bullet-dials: owner only, after a CV; each tag names a
// bullet, a dial id and its name.
func TestBulletDialsRoute(t *testing.T) {
	h := newHarness(t, "dev")
	_, _, _, sbxTok := h.setup(creds{user: "alice"})
	alice := creds{user: "alice"}
	if w := h.do("GET", "/profile/bullet-dials", nil, creds{sandbox: sbxTok}); w.Code != 403 {
		t.Fatalf("sandbox: %d", w.Code)
	}
	h.e.Embed.Vectors[testutil.CVBullets[0].Text] = testutil.RandUnit(102) // on JobConcepts' ml_ai
	h.mustJSON(h.do("POST", "/profile/cv", map[string]any{"tex": "\\documentclass{article}"}, alice), 200, nil)
	var got struct {
		Bullets []struct {
			BulletID string  `json:"bullet_id"`
			Dial     string  `json:"dial"`
			Name     string  `json:"name"`
			Cos      float64 `json:"cos"`
		} `json:"bullets"`
	}
	h.mustJSON(h.do("GET", "/profile/bullet-dials", nil, alice), 200, &got)
	found := false
	for _, b := range got.Bullets {
		if b.BulletID == testutil.CVBullets[0].ID && b.Dial == "ml_ai" && b.Name == "ML and AI" && b.Cos > 0.99 {
			found = true
		}
	}
	if !found {
		t.Fatalf("bullet 0 not tagged ml_ai: %+v", got.Bullets)
	}
}
