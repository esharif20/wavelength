package core_test

import (
	"context"
	"math"
	"testing"

	"github.com/esharif20/wavelength/services/api/internal/testutil"
)

// Profile's "What we read" tags come from vectors, not words: a bullet
// near a dial's direction is tagged with it, centred on the archive mean,
// and one near no dial is left untagged.
func TestBulletDialsTagsByCentredCosine(t *testing.T) {
	e := testutil.New()
	mean := testutil.RandUnit(500)
	for i := range mean {
		mean[i] *= 0.5
	}
	ml := testutil.RandUnit(102) // JobConcepts' ml_ai direction
	// Bullet 0 is the mean plus a step along ml_ai: uncentred, the mean
	// would dilute it; centred, it lies on the dial.
	b0 := make([]float64, len(ml))
	for i := range b0 {
		b0[i] = mean[i] + 0.3*ml[i]
	}
	e.Embed.Vectors[testutil.CVBullets[0].Text] = b0
	e.Embed.Vectors[testutil.CVBullets[1].Text] = testutil.RandUnit(501)
	if _, err := e.Core.UploadCV(ctx, "alice", cvTex); err != nil {
		t.Fatal(err)
	}
	e.Core.Mean = func(context.Context) ([]float64, error) { return mean, nil }
	tags, err := e.Core.BulletDials(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]float64{}
	for _, x := range tags {
		if x.Dial == "ml_ai" {
			by[x.BulletID] = x.Cos
		}
		if x.Name == "" {
			t.Fatalf("tag without a name %+v", x)
		}
	}
	if c, ok := by[testutil.CVBullets[0].ID]; !ok || c < 0.9 {
		t.Fatalf("bullet 0 not tagged ml_ai near 1: %+v", tags)
	}
	for _, x := range tags {
		if x.BulletID == testutil.CVBullets[1].ID {
			t.Fatalf("a bullet near no dial was tagged: %+v", x)
		}
		if math.IsNaN(x.Cos) {
			t.Fatal("NaN cosine")
		}
	}
}
