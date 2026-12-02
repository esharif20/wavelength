package lab_test

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"testing"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/core"
	"github.com/esharif20/wavelength/services/api/internal/lab"
	"github.com/esharif20/wavelength/services/api/internal/store"
	"github.com/esharif20/wavelength/services/api/internal/testutil"
)

var ctx = context.Background()

func runMatches(e *testutil.Env, run store.Run, i int, e2e time.Duration, calls int, recall float64, degraded bool) core.Matches {
	pub := e.Clock.Now().Add(-e2e)
	m := core.Matches{
		EventID: "ev" + string(rune('a'+i)), Vector: testutil.RandUnit(uint64(i)),
		Run:   &core.RunInfo{RunID: run.ID, Mode: run.Config.Mode},
		Route: store.Route{Mode: run.Config.Mode, Degraded: degraded},
		Trace: core.Trace{PublishedAt: pub.Format(time.RFC3339Nano), EmbeddedAt: pub.Add(e2e / 2).Format(time.RFC3339Nano),
			RoutedAt: pub.Add(e2e * 3 / 4).Format(time.RFC3339Nano), MatchedAt: pub.Add(e2e * 7 / 8).Format(time.RFC3339Nano)},
		RecallVsExact: &recall,
	}
	for c := 0; c < calls; c++ {
		m.Route.Calls = append(m.Route.Calls, store.Call{Worker: "matcher-0", Status: "ok"})
	}
	return m
}

func TestLabCreateWritesPendingRunAppliesFaultsAndPublishes(t *testing.T) {
	e := testutil.New()
	cfg := store.RunConfig{Mode: "sharded", RatePerS: 20, Count: 4, Faults: map[string]store.Fault{"matcher-1": {Kind: "unavailable"}}}
	run, err := e.Lab.Create(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	stored, _ := e.Store.GetRun(ctx, run.ID)
	if stored.Status != "pending" || !stored.StartedAt.Equal(e.Clock.Now()) || stored.FinishedAt != nil {
		t.Fatalf("stored run %+v", stored)
	}
	if len(e.Faults.Calls) != 1 || e.Faults.Calls[0].Worker != "matcher-1" || e.Faults.Calls[0].Fault.Kind != "unavailable" {
		t.Fatalf("faults %+v", e.Faults.Calls)
	}
	if len(e.Pub.Msgs) != 1 {
		t.Fatalf("%d lab.runs messages", len(e.Pub.Msgs))
	}
	var msg map[string]any
	_ = json.Unmarshal(e.Pub.Msgs[0], &msg)
	if msg["run_id"] != run.ID || msg["mode"] != "sharded" || msg["rate_per_s"] != 20.0 || msg["count"] != 4.0 {
		t.Fatalf("lab.runs payload %v", msg)
	}
}

func TestLabCreateValidates(t *testing.T) {
	e := testutil.New()
	bad := []store.RunConfig{
		{Mode: "magic", RatePerS: 1, Count: 1},
		{Mode: "nearest-k", RatePerS: 1, Count: 1},
		{Mode: "exact", RatePerS: 0, Count: 1},
		{Mode: "exact", RatePerS: 1, Count: lab.MaxCount + 1},
		{Mode: "exact", RatePerS: 1, Count: lab.MaxSeconds + 1},
		{Mode: "exact", RatePerS: 1, Count: 1, Faults: map[string]store.Fault{"m": {Kind: "explode"}}},
		{Mode: "exact", RatePerS: 1, Count: 1, Faults: map[string]store.Fault{"m": {Kind: "delay"}}},
	}
	for i, c := range bad {
		var ce *core.Error
		if _, err := e.Lab.Create(ctx, c); !errors.As(err, &ce) || ce.Code != "invalid" {
			t.Fatalf("case %d: %v", i, err)
		}
	}
	if len(e.Pub.Msgs) != 0 {
		t.Fatal("invalid run published")
	}
}

func TestLabAggregatesAndFinishes(t *testing.T) {
	e := testutil.New()
	run, _ := e.Lab.Create(ctx, store.RunConfig{Mode: "sharded", RatePerS: 10, Count: 4,
		Faults: map[string]store.Fault{"matcher-1": {Kind: "delay", DelayMS: 100}, "matcher-2": {Kind: "none"}}})
	lat := []time.Duration{10 * time.Millisecond, 20 * time.Millisecond, 40 * time.Millisecond, 400 * time.Millisecond}
	for i, d := range lat {
		e.Clock.Add(100 * time.Millisecond)
		m := runMatches(e, run, i, d, i+1, []float64{1, 1, 0.5, 1}[i], i == 3)
		// Lab events go through the same entry point as normal traffic.
		if err := e.Core.HandleMatches(ctx, m); err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			if err := e.Core.HandleMatches(ctx, m); err != nil { // redelivery
				t.Fatal(err)
			}
		}
	}
	got, err := e.Lab.Get(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	r := got.Results
	if got.Status != "done" || got.FinishedAt == nil || r.Events != 4 {
		t.Fatalf("status %s events %d", got.Status, r.Events)
	}
	if r.MsgsPerEvent != 2.5 || r.DegradedEvents != 1 || r.RecallVsExact == nil || *r.RecallVsExact != 0.875 {
		t.Fatalf("results %+v recall %v", r, r.RecallVsExact)
	}
	// Percentiles come from the histogram (5% buckets), not from averaging.
	within := func(got, want float64) bool { return math.Abs(got-want)/want < 0.05 }
	if !within(r.P50MS, 20) || !within(r.P95MS, 400) || !within(r.P99MS, 400) {
		t.Fatalf("p50 %v p95 %v p99 %v", r.P50MS, r.P95MS, r.P99MS)
	}
	if hop := r.PerHopMS["published_embedded"]; !within(hop.P50, 10) {
		t.Fatalf("per-hop %+v", r.PerHopMS)
	}
	if r.ThroughputPerS <= 0 {
		t.Fatalf("throughput %v", r.ThroughputPerS)
	}
	// Faults it set are cleared at the end; "none" faults needed no clearing.
	last := e.Faults.Calls[len(e.Faults.Calls)-1]
	if last.Worker != "matcher-1" || last.Fault.Kind != "none" || len(e.Faults.Calls) != 3 {
		t.Fatalf("fault calls %+v", e.Faults.Calls)
	}
	stored, _ := e.Store.GetRun(ctx, run.ID)
	if stored.Status != "done" || stored.Results.Events != 4 {
		t.Fatalf("stored %+v", stored)
	}
	// Lab events write no deliveries and archive nothing.
	if evs, _ := e.Store.ListEvents(ctx, time.Time{}); len(evs) != 0 {
		t.Fatalf("archived %d lab events", len(evs))
	}
	// A late redelivery after done changes nothing.
	_ = e.Core.HandleMatches(ctx, runMatches(e, run, 9, time.Second, 9, 0, true))
	if again, _ := e.Lab.Get(ctx, run.ID); again.Results.Events != 4 {
		t.Fatal("event counted after done")
	}
}

func TestLabIdleRunIsClosed(t *testing.T) {
	e := testutil.New()
	run, _ := e.Lab.Create(ctx, store.RunConfig{Mode: "exact", RatePerS: 10, Count: 50, Faults: map[string]store.Fault{"matcher-0": {Kind: "unavailable"}}})
	_ = e.Core.HandleMatches(ctx, runMatches(e, run, 0, 5*time.Millisecond, 1, 1, false))
	if got, _ := e.Lab.Get(ctx, run.ID); got.Status != "running" {
		t.Fatalf("status %s", got.Status)
	}
	e.Clock.Add(31 * time.Second)
	got, _ := e.Lab.Get(ctx, run.ID)
	if got.Status != "done" || got.Results.Events != 1 {
		t.Fatalf("idle run %s with %d events", got.Status, got.Results.Events)
	}
	if last := e.Faults.Calls[len(e.Faults.Calls)-1]; last.Fault.Kind != "none" {
		t.Fatal("idle close did not clear faults")
	}
}

func TestLabUnknownRunIsPermanent(t *testing.T) {
	e := testutil.New()
	err := e.Core.HandleMatches(ctx, runMatches(e, store.Run{ID: "ghost"}, 0, time.Millisecond, 1, 1, false))
	var perm core.PermanentError
	if !errors.As(err, &perm) {
		t.Fatalf("got %v", err)
	}
}

func TestLabResumesAfterRestart(t *testing.T) {
	e := testutil.New()
	run, _ := e.Lab.Create(ctx, store.RunConfig{Mode: "sharded", RatePerS: 10, Count: 3})
	e.Clock.Add(2 * time.Second) // so the first event flushes
	_ = e.Core.HandleMatches(ctx, runMatches(e, run, 0, 10*time.Millisecond, 2, 1, false))
	// New process: same Firestore, empty memory.
	fresh := &lab.Lab{Store: e.Store, Pub: e.Pub, Faults: e.Faults, Now: e.Clock.Now}
	e.Core.Lab = fresh
	_ = e.Core.HandleMatches(ctx, runMatches(e, run, 1, 10*time.Millisecond, 2, 1, false))
	_ = e.Core.HandleMatches(ctx, runMatches(e, run, 2, 10*time.Millisecond, 2, 1, false))
	got, _ := fresh.Get(ctx, run.ID)
	if got.Status != "done" || got.Results.Events != 3 || got.Results.MsgsPerEvent != 2 {
		t.Fatalf("%s %+v", got.Status, got.Results)
	}
}

func TestLabPercentileOfBuckets(t *testing.T) {
	h := make([]int64, 400)
	if lab.Percentile(h, 0.5) != 0 {
		t.Fatal("empty histogram")
	}
}
