package core_test

import (
	"math"
	"testing"

	"github.com/esharif20/wavelength/services/api/internal/core"
	"github.com/esharif20/wavelength/services/api/internal/steer"
	"github.com/esharif20/wavelength/services/api/internal/store"
	"github.com/esharif20/wavelength/services/api/internal/testutil"
	"github.com/esharif20/wavelength/services/api/internal/vec"
)

func axis(i int, x float64) []float64 {
	v := make([]float64, vec.Dim)
	v[i] = x
	return v
}

// Golden values worked out by hand (see the JR-7 commit), not by this code:
// cv = e1, target = e2, Concept direction e3, stretch 0.5, weight 0.3,
// event (0.6, 0.48, 0.64). mix = 0.5·e1 + 0.5·e2, N = √0.5,
// Z = √(1 + 0.3²), so score = (1.08/√2 + 0.3·0.64)/Z.
const (
	goldenScore     = 0.91537095
	goldenCV        = 0.40637128
	goldenTarget    = 0.32509702
	goldenPractical = 0.18390265
)

func goldenEnv(t *testing.T) (*testutil.Env, store.Profile) {
	t.Helper()
	e := testutil.New()
	e.Core.JobConcepts = steer.NewSet([]steer.Concept{{ID: "practical", MaxWeight: 0.6, Dir: axis(2, 1)}})
	for _, b := range testutil.CVBullets {
		e.Embed.Vectors[b.Text] = axis(0, 1)
	}
	e.Embed.Vectors["Platform engineer"] = axis(1, 1)
	p, err := e.Core.UploadCV(ctx, "alice", cvTex)
	if err != nil {
		t.Fatal(err)
	}
	return e, p
}

func deliverGolden(t *testing.T, e *testutil.Env, subID, eventID string) store.Delivery {
	t.Helper()
	ev := axis(0, 0.6)
	ev[1], ev[2] = 0.48, 0.64
	m := e.Matches(eventID, ev, e.Clock.Now(), nil)
	m.Event.JobInfo = core.JobInfo{Kind: "job", Lifecycle: "opened"} // profile subs see jobs only
	m.Matches = []core.Match{{SubID: subID, Score: goldenScore, Threshold: 0.69}}
	if err := e.Core.HandleMatches(ctx, m); err != nil {
		t.Fatal(err)
	}
	d, err := e.Store.GetDelivery(ctx, store.DeliveryID(subID, eventID))
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func sum(m map[string]float64) float64 {
	s := 0.0
	for _, v := range m {
		s += v
	}
	return s
}

func TestStretchContributionsGolden(t *testing.T) {
	e, p := goldenEnv(t)
	if _, _, err := e.Core.PatchProfile(ctx, "alice", core.ProfileInput{TargetRole: ptr("Platform engineer"), Stretch: ptr(0.5),
		Weights: map[string]float64{"practical": 0.3}}); err != nil {
		t.Fatal(err)
	}
	d := deliverGolden(t, e, p.SubID, "g1")
	c := d.Contributions
	want := map[string]float64{"cv": goldenCV, "target": goldenTarget, "practical": goldenPractical}
	if len(c) != len(want) {
		t.Fatalf("contributions %v, want keys cv, target, practical", c)
	}
	for k, v := range want {
		if math.Abs(c[k]-v) > 1e-5 {
			t.Errorf("%s = %.8f, want %.8f", k, c[k], v)
		}
	}
	if math.Abs(sum(c)-goldenScore) > 1e-5 {
		t.Errorf("sum %.8f, want %.8f", sum(c), goldenScore)
	}
	// The matcher scores against the index row; it must agree too.
	row, _ := indexRow(t, e, p.SubID)
	ev := axis(0, 0.6)
	ev[1], ev[2] = 0.48, 0.64
	if math.Abs(vec.Dot(row.Vec, ev)-goldenScore) > 1e-5 {
		t.Errorf("index row score %.8f", vec.Dot(row.Vec, ev))
	}
}

func TestStretchWithoutTargetIsAllCV(t *testing.T) {
	e, p := goldenEnv(t)
	// Stretch without a target role has nothing to mix in.
	if _, _, err := e.Core.PatchProfile(ctx, "alice", core.ProfileInput{Stretch: ptr(0.7)}); err != nil {
		t.Fatal(err)
	}
	d := deliverGolden(t, e, p.SubID, "g2")
	// score = e·e1 = 0.6, all of it from the CV.
	if math.Abs(d.Contributions["cv"]-0.6) > 1e-5 || d.Contributions["target"] != 0 || math.Abs(sum(d.Contributions)-0.6) > 1e-5 {
		t.Fatalf("contributions %v", d.Contributions)
	}
	if _, ok := d.Contributions["base"]; ok {
		t.Fatal("profile contributions must split base into cv and target")
	}
}
