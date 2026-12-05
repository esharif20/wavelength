package core_test

import (
	"context"
	"math"
	"math/rand/v2"
	"testing"

	"github.com/esharif20/wavelength/services/api/internal/core"
	"github.com/esharif20/wavelength/services/api/internal/steer"
	"github.com/esharif20/wavelength/services/api/internal/store"
	"github.com/esharif20/wavelength/services/api/internal/testutil"
	"github.com/esharif20/wavelength/services/api/internal/vec"
)

// randomSample is n random unit job vectors.
func randomSample(seed uint64, n int) [][]float64 {
	r := rand.New(rand.NewPCG(seed, seed+1))
	out := make([][]float64, n)
	for i := range out {
		v := make([]float64, vec.Dim)
		for j := range v {
			v[j] = r.NormFloat64()
		}
		out[i], _ = vec.Normalize(v)
	}
	return out
}

// With the dials additive, a job profile's bar is its CV match's own: a
// weights, spoke or Stretch save keeps it, a new pick count or CV moves
// it; and the matcher's row is the CV match at the bar less DialDelta.
func TestAdditiveBarIgnoresDials(t *testing.T) {
	e := testutil.New()
	sample := randomSample(1, 300)
	e.Core.DialSample = func(context.Context) ([][]float64, error) { return sample, nil }
	c := cvVector(e)
	var got []store.Subscription
	e.Core.Calibrate = func(_ context.Context, sub store.Subscription, v []float64, k int) (float64, int, error) {
		got = append(got, sub)
		return 0.5 + float64(k)/1000 + vec.Dot(v, c)/100, 500, nil
	}
	p, err := e.Core.UploadCV(ctx, "alice", cvTex)
	if err != nil {
		t.Fatal(err)
	}
	sub, _ := e.Store.GetSubscription(ctx, p.SubID)
	bar, at := sub.Threshold, *sub.BarAt
	if !near(bar, 0.57) {
		t.Fatalf("upload bar %v, want the CV match's 0.57", bar)
	}
	row, _ := indexRow(t, e, p.SubID)
	if u, _ := vec.Normalize(c); !near(row.Threshold, bar-core.DialDelta) || !near(vec.Dot(row.Vec, u), 1) {
		t.Fatalf("row threshold %v, row·cv %v", row.Threshold, vec.Dot(row.Vec, u))
	}
	sp, _, err := e.Core.AddSpoke(ctx, "alice", "AI engineering", testutil.Toward(c, 0, 41), testutil.Toward(c, 0, 41))
	if err != nil {
		t.Fatal(err)
	}
	n := len(got)
	for _, in := range []core.ProfileInput{
		{Weights: map[string]float64{sp.ID: 0.4, "frontend": 0.6}},
		{Stretch: ptr(1.0)},
		{Weights: map[string]float64{sp.ID: -0.3}},
	} {
		if _, _, err := e.Core.PatchProfile(ctx, "alice", in); err != nil {
			t.Fatal(err)
		}
	}
	sub, _ = e.Store.GetSubscription(ctx, p.SubID)
	if len(got) != n || sub.Threshold != bar || !sub.BarAt.Equal(at) {
		t.Fatalf("dial saves recalibrated: %d calls, bar %v -> %v", len(got)-n, bar, sub.Threshold)
	}
	if _, _, err := e.Core.PatchProfile(ctx, "alice", core.ProfileInput{PickK: ptr(20)}); err != nil {
		t.Fatal(err)
	}
	sub, _ = e.Store.GetSubscription(ctx, p.SubID)
	if len(got) != n+1 || !near(sub.Threshold, 0.53) || got[n].Weights != nil {
		t.Fatalf("pick_k: %d calls, bar %v, calibrated with weights %v", len(got)-n, sub.Threshold, got[len(got)-1].Weights)
	}
}

// The owner's case (.tsf/research/radar-steer.md): ML at 0.6, then
// Frontend from 0 to 0.6. Frontend is a contrast that points away from
// ML; under the steered vector the ML graduate job falls under a frontend
// job it led, and under the bar. Additive, it keeps its score and its
// place above the bar.
func TestOwnerCaseFrontendKeepsMLJob(t *testing.T) {
	r := rand.New(rand.NewPCG(7, 7))
	unit := func() []float64 {
		v := make([]float64, vec.Dim)
		for i := range v {
			v[i] = r.NormFloat64()
		}
		u, _ := vec.Normalize(v)
		return u
	}
	// An orthonormal frame: base, ML, a frontend part and noise.
	frame := [][]float64{unit()}
	for len(frame) < 4 {
		u := unit()
		for _, f := range frame {
			x := vec.Dot(u, f)
			for i := range u {
				u[i] -= x * f[i]
			}
		}
		u, _ = vec.Normalize(u)
		frame = append(frame, u)
	}
	mix := func(ws ...float64) []float64 {
		v := make([]float64, vec.Dim)
		for k, w := range ws {
			for i := range v {
				v[i] += w * frame[k][i]
			}
		}
		u, _ := vec.Normalize(v)
		return u
	}
	base, ml := frame[0], frame[1]
	// Frontend vs backend and systems: −0.6 to ML, like Frontend·Infra.
	fe := mix(0, -0.6, 0.8)
	set := steer.NewSet([]steer.Concept{{ID: "ml_ai", MaxWeight: 0.6, Dir: ml}, {ID: "frontend", MaxWeight: 0.6, Dir: fe}})
	var sample [][]float64
	for i := 0; i < 400; i++ {
		sample = append(sample, mix(0.6+r.NormFloat64()*0.05, r.NormFloat64()*0.3, r.NormFloat64()*0.3, 0.6))
	}
	add := set.WithStats(set.Stats(sample))
	mlJob := mix(0.66, 0.35, -0.05, 0.6)
	feJob := mix(0.64, 0.0, 0.35, 0.6)
	mlOnly := map[string]float64{"ml_ai": 0.6}
	both := map[string]float64{"ml_ai": 0.6, "frontend": 0.6}

	steered := func(e []float64, w map[string]float64) float64 { s, _ := set.Explain(e, base, w); return s }
	if !(steered(mlJob, mlOnly) > steered(feJob, mlOnly) && steered(mlJob, both) < steered(feJob, both)) {
		t.Fatalf("setup: steered maths should swap them: ml %v→%v, fe %v→%v",
			steered(mlJob, mlOnly), steered(mlJob, both), steered(feJob, mlOnly), steered(feJob, both))
	}
	bar := vec.Dot(mlJob, base) - 0.01
	s0, c0, _ := core.JobScore(add, mlJob, base, mlOnly)
	s1, c1, parts := core.JobScore(add, mlJob, base, both)
	if s1 < s0 || math.Abs(s1-s0) > 1e-12 || parts["frontend"] != 0 {
		t.Fatalf("frontend moved the ML job: %v -> %v (%v)", s0, s1, parts)
	}
	if !core.Above(s0, c0, bar) || !core.Above(s1, c1, bar) {
		t.Fatalf("ML job fell under the bar %v: %v (cv %v)", bar, s1, c1)
	}
	if f0, _, _ := core.JobScore(add, feJob, base, mlOnly); func() bool { f1, _, _ := core.JobScore(add, feJob, base, both); return f1 <= f0 }() {
		t.Fatal("raising Frontend did not lift the frontend job")
	}
}

// A job profile with a failing sample scores by the CV match alone, the
// same quantity its row and bar use, never the steered vector.
func TestJobSetWithoutSampleScoresCVMatch(t *testing.T) {
	e := testutil.New()
	e.Core.DialSample = func(context.Context) ([][]float64, error) { return nil, context.DeadlineExceeded }
	p, err := e.Core.UploadCV(ctx, "alice", cvTex)
	if err != nil {
		t.Fatal(err)
	}
	sub, _ := e.Store.GetSubscription(ctx, p.SubID)
	set := e.Core.JobSet(ctx, sub)
	c := cvVector(e)
	job := testutil.Toward(c, 0.7, 3)
	s, cos, _ := core.JobScore(set, job, c, map[string]float64{"frontend": 0.6})
	if !set.Additive() || !near(s, cos) || !near(cos, 0.7) {
		t.Fatalf("score %v cv %v additive %v", s, cos, set.Additive())
	}
}
