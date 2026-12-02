package core_test

import (
	"errors"
	"math"
	"testing"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/core"
	"github.com/esharif20/wavelength/services/api/internal/testutil"
	"github.com/esharif20/wavelength/services/api/internal/vec"
)

// An event that sits close to the "practical" direction: it misses the
// unsteered subscription and matches once practical is pulled to +0.6.
func steerFixture(t *testing.T, e *testutil.Env) (sub core.Input, base, ev []float64) {
	t.Helper()
	base = testutil.RandUnit(31)
	e.Embed.Vectors["llm serving"] = base
	c := testutil.Concepts()
	steered, _ := c.Steer(base, map[string]float64{"practical": 0.6})
	ev = testutil.Toward(steered, 0.66, 77)
	if vec.Dot(ev, base) >= core.DefaultThreshold {
		t.Fatalf("fixture: event already matches the base vector (%v)", vec.Dot(ev, base))
	}
	return core.Input{Text: ptr("llm serving")}, base, ev
}

func TestSteerReadYourWrites(t *testing.T) {
	e := testutil.New()
	in, _, ev := steerFixture(t, e)
	sub, err := e.Core.CreateSubscription(ctx, "u1", in)
	if err != nil {
		t.Fatal(err)
	}
	if _, ms := e.MatchIndex(ev); len(ms) != 0 {
		t.Fatal("event matched before steering")
	}
	before := sub.IndexVersion
	sub, err = e.Core.PatchSubscription(ctx, sub, core.Input{Weights: map[string]float64{"practical": 0.6}})
	if err != nil {
		t.Fatal(err)
	}
	// The next event after PATCH returns: the router reads meta.json, sees the
	// returned version, and matches against the new vector.
	version, ms := e.MatchIndex(ev)
	if sub.IndexVersion != before+1 || version != sub.IndexVersion {
		t.Fatalf("PATCH returned v%d, index at v%d (was v%d)", sub.IndexVersion, version, before)
	}
	if _, ok := ms[sub.ID]; !ok {
		t.Fatalf("next event did not match the steered vector: %v", ms)
	}
	stored, _ := e.Store.GetSubscription(ctx, sub.ID)
	if stored.IndexVersion != sub.IndexVersion || stored.Weights["practical"] != 0.6 {
		t.Fatalf("stored %+v", stored)
	}
	// The delivery records the version it matched and its Concept contribution.
	if err := e.Core.HandleMatches(ctx, e.Matches("ev1", ev, e.Clock.Now(), nil)); err != nil {
		t.Fatal(err)
	}
	ds, _ := e.Store.ListDeliveries(ctx, sub.ID, 10)
	if len(ds) != 1 || ds[0].IndexVersion != sub.IndexVersion || ds[0].Contributions["practical"] <= 0 {
		t.Fatalf("deliveries %+v", ds)
	}
}

func TestSteerPatchEmbedsOnlyWhenTextChanges(t *testing.T) {
	e := testutil.New()
	in, _, _ := steerFixture(t, e)
	sub, _ := e.Core.CreateSubscription(ctx, "u1", in)
	calls := e.Embed.Calls
	sub, err := e.Core.PatchSubscription(ctx, sub, core.Input{Threshold: ptr(0.5), Weights: map[string]float64{"security": -0.2}})
	if err != nil || e.Embed.Calls != calls {
		t.Fatalf("weights-only PATCH re-embedded (%v)", err)
	}
	if sub.Threshold != 0.5 || sub.Weights["security"] != -0.2 {
		t.Fatalf("%+v", sub)
	}
	newBase := testutil.RandUnit(55)
	e.Embed.Vectors["new text"] = newBase
	sub, err = e.Core.PatchSubscription(ctx, sub, core.Input{Text: ptr("new text")})
	if err != nil || e.Embed.Calls != calls+1 || sub.Text != "new text" {
		t.Fatalf("text PATCH: %v %+v", err, sub)
	}
	steered, _ := testutil.Concepts().Steer(newBase, sub.Weights)
	if _, ms := e.MatchIndex(steered); math.Abs(ms[sub.ID].Score-1) > 1e-6 {
		t.Fatal("index not updated to the new text's vector")
	}
}

func TestSteerPatchRejectsBadWeights(t *testing.T) {
	e := testutil.New()
	in, _, _ := steerFixture(t, e)
	sub, _ := e.Core.CreateSubscription(ctx, "u1", in)
	_, err := e.Core.PatchSubscription(ctx, sub, core.Input{Weights: map[string]float64{"practical": 0.7}})
	var ce *core.Error
	if !errors.As(err, &ce) || ce.Code != "invalid" {
		t.Fatalf("got %v", err)
	}
	if v, _ := e.MatchIndex(testutil.RandUnit(1)); v != sub.IndexVersion {
		t.Fatal("rejected PATCH bumped the index")
	}
}

func TestSteerPatchAfterDeleteIsNotFound(t *testing.T) {
	e := testutil.New()
	in, _, ev := steerFixture(t, e)
	sub, _ := e.Core.CreateSubscription(ctx, "u1", in)
	stale := sub
	if err := e.Core.DeleteSubscription(ctx, sub.ID, sub.OwnerUID); err != nil {
		t.Fatal(err)
	}
	_, err := e.Core.PatchSubscription(ctx, stale, core.Input{Weights: map[string]float64{"practical": 0.6}})
	var ce *core.Error
	if !errors.As(err, &ce) || ce.Code != "not_found" {
		t.Fatalf("got %v", err)
	}
	if _, ms := e.MatchIndex(ev); len(ms) != 0 {
		t.Fatal("PATCH racing DELETE left an index row")
	}
}

func TestReplayScoresArchiveAgainstCurrentVector(t *testing.T) {
	e := testutil.New()
	in, _, ev := steerFixture(t, e)
	sub, _ := e.Core.CreateSubscription(ctx, "u1", in)
	now := e.Clock.Now()
	// Archive three events: ev (recent), ev again but 10 days older, and noise.
	_ = e.Core.HandleMatches(ctx, e.Matches("recent", ev, now.Add(-24*time.Hour), nil))
	_ = e.Core.HandleMatches(ctx, e.Matches("old", ev, now.Add(-11*24*time.Hour), nil))
	_ = e.Core.HandleMatches(ctx, e.Matches("noise", testutil.RandUnit(8), now.Add(-time.Hour), nil))

	got, err := e.Core.Replay(ctx, sub, 7)
	if err != nil || len(got) != 0 {
		t.Fatalf("before steering: %v %v", got, err)
	}
	sub, _ = e.Core.PatchSubscription(ctx, sub, core.Input{Weights: map[string]float64{"practical": 0.6}})
	got, err = e.Core.Replay(ctx, sub, 7)
	if err != nil || len(got) != 1 || got[0].Event.ID != "recent" {
		t.Fatalf("after steering: %+v %v", got, err)
	}
	sum := 0.0
	for _, c := range got[0].Contributions {
		sum += c
	}
	if math.Abs(sum-got[0].Score) > 1e-9 || got[0].Score < sub.Threshold {
		t.Fatalf("score %v, contributions %v", got[0].Score, got[0].Contributions)
	}
	if got, _ := e.Core.Replay(ctx, sub, 30); len(got) != 2 {
		t.Fatalf("30-day window found %d", len(got))
	}
	// Replay is a preview: it writes no deliveries.
	if ds, _ := e.Store.ListDeliveries(ctx, sub.ID, 10); len(ds) != 0 {
		t.Fatalf("replay persisted %d deliveries", len(ds))
	}
}

func TestReplayAfterColdStartReadsArchive(t *testing.T) {
	e := testutil.New()
	in, _, ev := steerFixture(t, e)
	sub, _ := e.Core.CreateSubscription(ctx, "u1", in)
	sub, _ = e.Core.PatchSubscription(ctx, sub, core.Input{Weights: map[string]float64{"practical": 0.6}})
	_ = e.Core.HandleMatches(ctx, e.Matches("recent", ev, e.Clock.Now(), nil))

	// A fresh process shares Firestore and GCS but has an empty memory archive.
	w := e.Core
	cold := &core.Service{Store: w.Store, Blob: w.Blob, Index: w.Index, Concepts: w.Concepts, Embed: w.Embed, Now: w.Now}
	got, err := cold.Replay(ctx, sub, 7)
	if err != nil || len(got) != 1 {
		t.Fatalf("cold replay: %+v %v", got, err)
	}
}

func TestReplayValidatesDays(t *testing.T) {
	e := testutil.New()
	in, _, _ := steerFixture(t, e)
	sub, _ := e.Core.CreateSubscription(ctx, "u1", in)
	for _, d := range []int{0, 31} {
		if _, err := e.Core.Replay(ctx, sub, d); err == nil {
			t.Fatalf("days=%d accepted", d)
		}
	}
}
