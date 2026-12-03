package core_test

import (
	"context"
	"testing"

	"github.com/esharif20/wavelength/services/api/internal/core"
	"github.com/esharif20/wavelength/services/api/internal/store"
	"github.com/esharif20/wavelength/services/api/internal/testutil"
	"github.com/esharif20/wavelength/services/api/internal/vec"
)

// fakeBar stands in for search's calibration: the bar encodes k so the
// tests see which k each subscription was calibrated with.
func fakeBar(e *testutil.Env, n int) *[]int {
	var ks []int
	e.Core.Calibrate = func(_ context.Context, _ store.Subscription, v []float64, k int) (float64, int, error) {
		ks = append(ks, k)
		return 0.5 + float64(k)/1000, n, nil
	}
	return &ks
}

// The profile's bar is the k-th best score of its own last 30 days
// (default k 60), not a fixed cosine; the matcher's index entry and the
// profile carry it. 'pick_k' moves k; an explicit 'threshold' is a manual
// bar that calibration leaves alone.
func TestProfileBarIsCalibrated(t *testing.T) {
	e := testutil.New()
	fakeBar(e, 500)
	p, err := e.Core.UploadCV(ctx, "alice", cvTex)
	if err != nil {
		t.Fatal(err)
	}
	sub, _ := e.Store.GetSubscription(ctx, p.SubID)
	if sub.Threshold != 0.56 || p.Threshold != 0.56 || sub.BarN != 500 || sub.BarAt == nil {
		t.Fatalf("default k: sub %v (n %d), profile %v", sub.Threshold, sub.BarN, p.Threshold)
	}
	p, _, err = e.Core.PatchProfile(ctx, "alice", core.ProfileInput{PickK: ptr(20)})
	if err != nil {
		t.Fatal(err)
	}
	sub, _ = e.Store.GetSubscription(ctx, p.SubID)
	if p.PickK != 20 || sub.Threshold != 0.52 || p.Threshold != 0.52 {
		t.Fatalf("k 20: %+v %v", p.PickK, sub.Threshold)
	}
	p, _, err = e.Core.PatchProfile(ctx, "alice", core.ProfileInput{Threshold: ptr(0.7)})
	if err != nil {
		t.Fatal(err)
	}
	sub, _ = e.Store.GetSubscription(ctx, p.SubID)
	if p.PickK != core.ManualBar || sub.Threshold != 0.7 || p.Threshold != 0.7 {
		t.Fatalf("manual: k %d bar %v", p.PickK, sub.Threshold)
	}
	if n, err := e.Core.Recalibrate(ctx); err != nil || n != 0 {
		t.Fatalf("recalibrated a manual bar: %d %v", n, err)
	}
	if _, _, err := e.Core.PatchProfile(ctx, "alice", core.ProfileInput{PickK: ptr(0)}); err == nil {
		t.Fatal("pick_k 0 accepted")
	}
}

// A watched search ("Watch this") calibrates to its own query (default
// k 20). Without calibration (no archive yet) a sub keeps its bar.
func TestWatchedSearchBarIsCalibrated(t *testing.T) {
	e := testutil.New()
	ks := fakeBar(e, 300)
	if _, err := e.Core.UploadCV(ctx, "alice", cvTex); err != nil {
		t.Fatal(err)
	}
	w, err := e.Core.CreateSubscription(ctx, "alice", core.Input{Radar: "job", Text: ptr("compiler engineer")})
	if err != nil {
		t.Fatal(err)
	}
	if w.Threshold != 0.52 || w.PickK != 0 {
		t.Fatalf("watch bar %v k %d (calibrated with %v)", w.Threshold, w.PickK, *ks)
	}
	w2, err := e.Core.CreateSubscription(ctx, "alice", core.Input{Radar: "job", Text: ptr("robotics"), PickK: ptr(5)})
	if err != nil || w2.Threshold != 0.505 {
		t.Fatalf("k 5: %v %v", w2.Threshold, err)
	}
	// An empty archive (n 0) leaves the bar where it was.
	fakeBar(e, 0)
	w3, err := e.Core.CreateSubscription(ctx, "alice", core.Input{Radar: "job", Text: ptr("go")})
	if err != nil || w3.Threshold != core.DefaultThreshold {
		t.Fatalf("uncalibrated: %v %v", w3.Threshold, err)
	}
}

// Nightly: every calibrated job subscription is recomputed against the
// archive as it now is, and the index follows.
func TestRecalibrateMovesBarsAndIndex(t *testing.T) {
	e := testutil.New()
	fakeBar(e, 100)
	p, err := e.Core.UploadCV(ctx, "alice", cvTex)
	if err != nil {
		t.Fatal(err)
	}
	w, _ := e.Core.CreateSubscription(ctx, "alice", core.Input{Radar: "job", Text: ptr("compiler engineer")})
	e.Core.Calibrate = func(_ context.Context, _ store.Subscription, _ []float64, k int) (float64, int, error) {
		return 0.6 + float64(k)/1000, 100, nil
	}
	n, err := e.Core.Recalibrate(ctx)
	if err != nil || n != 2 {
		t.Fatalf("recalibrated %d %v", n, err)
	}
	sub, _ := e.Store.GetSubscription(ctx, p.SubID)
	ws, _ := e.Store.GetSubscription(ctx, w.ID)
	prof, _ := e.Store.GetProfile(ctx, "alice")
	if sub.Threshold != 0.66 || prof.Threshold != 0.66 || ws.Threshold != 0.62 {
		t.Fatalf("profile sub %v, profile %v, watch %v", sub.Threshold, prof.Threshold, ws.Threshold)
	}
	// The index carries the new bar: a job scoring .65 cleared the old
	// one (.56) and not the new (.66).
	c := cvVector(e)
	_, m := e.MatchIndex(testutil.Toward(c, 0.65, 7))
	if _, ok := m[p.SubID]; ok {
		t.Fatal("index still uses the old bar")
	}
	if n, _ := e.Core.Recalibrate(ctx); n != 0 {
		t.Fatalf("unchanged bars rewritten: %d", n)
	}
}

// Every change of what the profile aims at recalibrates its bar, on the
// subscription and on the profile the web shows: adding, weighting and
// removing an interest phrase, a Stretch change, and clearing target_role.
// The fake bar follows the steered vector it is given.
func TestAimChangesRecalibrate(t *testing.T) {
	e := testutil.New()
	c := cvVector(e)
	p1 := testutil.Toward(c, 0, 41)
	calls := 0
	e.Core.Calibrate = func(_ context.Context, _ store.Subscription, v []float64, _ int) (float64, int, error) {
		calls++
		return 0.5 + vec.Dot(v, p1)/10, 500, nil
	}
	p, err := e.Core.UploadCV(ctx, "alice", cvTex)
	if err != nil {
		t.Fatal(err)
	}
	bars := func(what string, want float64) {
		t.Helper()
		sub, _ := e.Store.GetSubscription(ctx, p.SubID)
		prof, _ := e.Store.GetProfile(ctx, "alice")
		if !near(sub.Threshold, want) || !near(prof.Threshold, want) {
			t.Fatalf("%s: sub bar %v, profile bar %v, want %v", what, sub.Threshold, prof.Threshold, want)
		}
	}
	bars("upload", 0.5)
	sp, _, err := e.Core.AddSpoke(ctx, "alice", "AI engineering", p1, p1)
	if err != nil {
		t.Fatal(err)
	}
	n := calls
	if _, _, err := e.Core.PatchProfile(ctx, "alice", core.ProfileInput{Weights: map[string]float64{sp.ID: 0.25}}); err != nil {
		t.Fatal(err)
	}
	bars("weight", 0.5+0.025)
	if _, _, err := e.Core.PatchProfile(ctx, "alice", core.ProfileInput{Stretch: ptr(1.0)}); err != nil {
		t.Fatal(err)
	}
	bars("stretch", 0.5+0.05)
	if _, _, err := e.Core.PatchProfile(ctx, "alice", core.ProfileInput{TargetRole: ptr("")}); err != nil {
		t.Fatal(err)
	}
	bars("target_role cleared", 0.5+0.05)
	if err := e.Core.DeleteSpoke(ctx, "alice", sp.ID); err != nil {
		t.Fatal(err)
	}
	bars("spoke removed", 0.5)
	if calls-n != 4 {
		t.Fatalf("calibrated %d times for 4 changes", calls-n)
	}
}
