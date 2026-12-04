package core_test

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/core"
	"github.com/esharif20/wavelength/services/api/internal/store"
	"github.com/esharif20/wavelength/services/api/internal/testutil"
	"github.com/esharif20/wavelength/services/api/internal/vec"
)

var ctx = context.Background()

func ptr[T any](v T) *T { return &v }

func create(t *testing.T, e *testutil.Env, owner, text string, w map[string]float64) store.Subscription {
	t.Helper()
	sub, err := e.Core.CreateSubscription(ctx, owner, core.Input{Text: ptr(text), Weights: w})
	if err != nil {
		t.Fatal(err)
	}
	return sub
}

func TestCreateSubscriptionWritesSteeredVectorToIndex(t *testing.T) {
	e := testutil.New()
	base := testutil.RandUnit(7)
	e.Embed.Vectors["sparse attention kernels"] = base
	w := map[string]float64{"practical": 0.4}
	sub := create(t, e, "u1", "sparse attention kernels", w)
	if sub.Threshold != core.DefaultThreshold || sub.IndexVersion != 2 || sub.OwnerUID != "u1" {
		t.Fatalf("sub %+v", sub)
	}
	if _, err := e.Store.GetSubscription(ctx, sub.ID); err != nil {
		t.Fatal(err)
	}
	steered, _ := testutil.Concepts().Steer(base, w)
	v, ms := e.MatchIndex(steered)
	if v != 2 || math.Abs(ms[sub.ID].Score-1) > 1e-6 {
		t.Fatalf("index v%d, self-score %v", v, ms[sub.ID].Score)
	}
}

func TestCreateSubscriptionValidates(t *testing.T) {
	e := testutil.New()
	cases := []core.Input{
		{},
		{Text: ptr("  ")},
		{Text: ptr("ok"), Threshold: ptr(1.5)},
		{Text: ptr("ok"), Weights: map[string]float64{"practical": 0.9}},
		{Text: ptr("ok"), Weights: map[string]float64{"made-up": 0.1}},
	}
	for i, in := range cases {
		_, err := e.Core.CreateSubscription(ctx, "u1", in)
		var ce *core.Error
		if !errors.As(err, &ce) || ce.Code != "invalid" {
			t.Fatalf("case %d: err %v", i, err)
		}
	}
}

// deliverable makes a subscription and an event that matches it.
func deliverable(t *testing.T, e *testutil.Env) (store.Subscription, []float64) {
	t.Helper()
	base := testutil.RandUnit(11)
	e.Embed.Vectors["go tracing"] = base
	sub := create(t, e, "u1", "go tracing", map[string]float64{"practical": 0.3})
	steered, _ := testutil.Concepts().Steer(base, sub.Weights)
	return sub, testutil.Toward(steered, 0.8, 99)
}

func TestHandleMatchesWritesDeliveryWithExplanation(t *testing.T) {
	e := testutil.New()
	sub, ev := deliverable(t, e)
	m := e.Matches("ev1", ev, e.Clock.Now().Add(-time.Second), nil)
	if len(m.Matches) != 1 {
		t.Fatalf("router found %d matches", len(m.Matches))
	}
	if err := e.Core.HandleMatches(ctx, m); err != nil {
		t.Fatal(err)
	}
	d, err := e.Store.GetDelivery(ctx, store.DeliveryID(sub.ID, "ev1"))
	if err != nil {
		t.Fatal(err)
	}
	sum := 0.0
	for _, c := range d.Contributions {
		sum += c
	}
	// The router scores against float32 index rows; contributions are float64,
	// so they agree to float32 precision, not bit for bit.
	if math.Abs(sum-d.Score) > 1e-6 || math.Abs(d.Score-0.8) > 1e-6 {
		t.Fatalf("score %v, contributions sum %v", d.Score, sum)
	}
	if _, ok := d.Contributions["practical"]; !ok {
		t.Fatalf("contributions %v", d.Contributions)
	}
	if d.OwnerUID != "u1" || d.IndexVersion != sub.IndexVersion || d.Threshold != sub.Threshold || d.Sandbox || d.ExpiresAt != nil {
		t.Fatalf("delivery %+v", d)
	}
	if d.Hops.Published != m.Trace.PublishedAt || d.Hops.Matched != m.Trace.MatchedAt || d.Hops.Delivered != e.Clock.Now().Format(time.RFC3339Nano) {
		t.Fatalf("hops %+v", d.Hops)
	}
	if len(d.Route.Calls) != 2 || d.Event.Title != "Event ev1" {
		t.Fatalf("route/event %+v %+v", d.Route, d.Event)
	}
}

func TestHandleMatchesRedeliveryIsNoOp(t *testing.T) {
	e := testutil.New()
	sub, ev := deliverable(t, e)
	m := e.Matches("ev1", ev, e.Clock.Now(), nil)
	if err := e.Core.HandleMatches(ctx, m); err != nil {
		t.Fatal(err)
	}
	id := store.DeliveryID(sub.ID, "ev1")
	_ = e.Store.SetFeedback(ctx, id, 1)
	first, _ := e.Store.GetDelivery(ctx, id)
	e.Clock.Add(time.Minute)
	for i := 0; i < 3; i++ {
		if err := e.Core.HandleMatches(ctx, m); err != nil {
			t.Fatal(err)
		}
	}
	ds, _ := e.Store.ListDeliveries(ctx, sub.ID, 50)
	again, _ := e.Store.GetDelivery(ctx, id)
	if len(ds) != 1 || again.Hops.Delivered != first.Hops.Delivered || again.Feedback == nil || *again.Feedback != 1 {
		t.Fatalf("redelivery changed state: %d deliveries, %+v", len(ds), again)
	}
}

func TestHandleMatchesTransientErrorIsRetryable(t *testing.T) {
	e := testutil.New()
	_, ev := deliverable(t, e)
	m := e.Matches("ev1", ev, e.Clock.Now(), nil)
	e.Store.Fail = errors.New("firestore unavailable")
	err := e.Core.HandleMatches(ctx, m)
	var perm core.PermanentError
	if err == nil || errors.As(err, &perm) {
		t.Fatalf("want a transient error, got %v", err)
	}
}

func TestHandleMatchesPermanentErrors(t *testing.T) {
	e := testutil.New()
	var perm core.PermanentError
	if err := e.Core.HandleMatches(ctx, core.Matches{}); !errors.As(err, &perm) {
		t.Fatalf("missing event_id: %v", err)
	}
	if err := e.Core.HandleMatches(ctx, core.Matches{EventID: "x", Vector: []float64{1}}); !errors.As(err, &perm) {
		t.Fatalf("short vector: %v", err)
	}
}

func TestHandleMatchesSkipsUnknownAndSyntheticSubs(t *testing.T) {
	e := testutil.New()
	ev := testutil.RandUnit(5)
	m := core.Matches{EventID: "ev1", Vector: ev, Event: core.EventInfo{PublishedAt: e.Clock.Now().Format(time.RFC3339)},
		Matches: []core.Match{{SubID: "deleted-sub", Score: 0.9}, {SubID: "syn_42", Score: 0.9}}}
	if err := e.Core.HandleMatches(ctx, m); err != nil {
		t.Fatal(err)
	}
	if ds, _ := e.Store.ListDeliveries(ctx, "deleted-sub", 10); len(ds) != 0 {
		t.Fatal("delivered to unknown sub")
	}
}

func TestDeleteCascadesToDeliveriesAndIndex(t *testing.T) {
	e := testutil.New()
	sub, ev := deliverable(t, e)
	other := create(t, e, "u2", "unrelated", nil)
	_ = e.Core.HandleMatches(ctx, e.Matches("ev1", ev, e.Clock.Now(), nil))
	_ = e.Core.HandleMatches(ctx, e.Matches("ev2", ev, e.Clock.Now(), nil))
	if ds, _ := e.Store.ListDeliveries(ctx, sub.ID, 50); len(ds) != 2 {
		t.Fatalf("setup: %d deliveries", len(ds))
	}
	if err := e.Core.DeleteSubscription(ctx, sub.ID, sub.OwnerUID); err != nil {
		t.Fatal(err)
	}
	if ds, _ := e.Store.ListDeliveries(ctx, sub.ID, 50); len(ds) != 0 {
		t.Fatalf("%d deliveries left", len(ds))
	}
	if _, err := e.Store.GetSubscription(ctx, sub.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("subscription doc left")
	}
	if _, ms := e.MatchIndex(ev); len(ms) != 0 {
		t.Fatalf("index still matches %v", ms)
	}
	if len(e.Blob.Keys("subs/"+sub.ID)) != 0 {
		t.Fatal("base vector left")
	}
	// An in-flight event that still names the deleted sub writes nothing.
	m := e.Matches("ev3", ev, e.Clock.Now(), nil)
	m.Matches = []core.Match{{SubID: sub.ID, Score: 0.8}}
	if err := e.Core.HandleMatches(ctx, m); err != nil {
		t.Fatal(err)
	}
	if ds, _ := e.Store.ListDeliveries(ctx, sub.ID, 50); len(ds) != 0 {
		t.Fatal("late delivery written after delete")
	}
	if _, err := e.Store.GetSubscription(ctx, other.ID); err != nil {
		t.Fatal("deleted the wrong subscription")
	}
}

func TestSandboxDeliveryIsMarkedAndExpires(t *testing.T) {
	e := testutil.New()
	base := testutil.RandUnit(21)
	e.Embed.Vectors["sandbox text"] = base
	sub, err := e.Core.CreateSandbox(ctx, core.Input{Text: ptr("sandbox text")})
	if err != nil {
		t.Fatal(err)
	}
	if !core.IsSandbox(sub.ID) {
		t.Fatalf("id %s", sub.ID)
	}
	if subs, _ := e.Store.ListSubscriptions(ctx, ""); len(subs) != 0 {
		t.Fatal("sandbox saved in subscriptions")
	}
	ev := testutil.Toward(base, 0.9, 3)
	if err := e.Core.HandleMatches(ctx, e.Matches("ev1", ev, e.Clock.Now(), nil)); err != nil {
		t.Fatal(err)
	}
	d, err := e.Store.GetDelivery(ctx, store.DeliveryID(sub.ID, "ev1"))
	if err != nil {
		t.Fatal(err)
	}
	if !d.Sandbox || d.ExpiresAt == nil || !d.ExpiresAt.Equal(e.Clock.Now().Add(time.Hour)) || d.OwnerUID != "" {
		t.Fatalf("sandbox delivery %+v", d)
	}
	// After an hour the subscription is gone and the next index write drops it.
	e.Clock.Add(time.Hour + time.Second)
	if _, err := e.Core.GetSubscription(ctx, sub.ID); err == nil {
		t.Fatal("expired sandbox still readable")
	}
	// The index writer's Drop hook removes the row when its shard is next written.
	if !e.Core.SandboxExpired(sub.ID) {
		t.Fatal("index writer would keep the expired row")
	}
}

func TestFeedbackValues(t *testing.T) {
	e := testutil.New()
	sub, ev := deliverable(t, e)
	_ = e.Core.HandleMatches(ctx, e.Matches("ev1", ev, e.Clock.Now(), nil))
	d, _ := e.Core.GetDelivery(ctx, store.DeliveryID(sub.ID, "ev1"))
	for _, v := range []int{1, -1, 0} {
		if err := e.Core.Feedback(ctx, d, v); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.Core.Feedback(ctx, d, 2); err == nil {
		t.Fatal("value 2 accepted")
	}
}

func TestUnitVectorHelpers(t *testing.T) {
	v := testutil.Toward(testutil.RandUnit(1), 0.7, 2)
	if math.Abs(vec.Norm(v)-1) > 1e-9 || math.Abs(vec.Dot(v, testutil.RandUnit(1))-0.7) > 1e-9 {
		t.Fatal("Toward")
	}
}

// Every routed job keeps the router's stamps on events/{id}, matched or
// not, so the Live dock can time each hop for jobs never delivered.
func TestHandleMatchesStampsTheEventsHops(t *testing.T) {
	e := testutil.New()
	_, ev := deliverable(t, e)
	m := e.Matches("ev1", ev, e.Clock.Now().Add(-time.Second), nil)
	m.Matches = nil // no subscription took it: still routed, still timed
	if err := e.Core.HandleMatches(ctx, m); err != nil {
		t.Fatal(err)
	}
	h, err := e.Store.EventHops(ctx, []string{"ev1", "nope"})
	if err != nil {
		t.Fatal(err)
	}
	want := store.Hops{Published: m.Trace.PublishedAt, Embedded: m.Trace.EmbeddedAt, Routed: m.Trace.RoutedAt, Matched: m.Trace.MatchedAt}
	if len(h) != 1 || h["ev1"] != want {
		t.Fatalf("hops %+v, want ev1 %+v", h, want)
	}
}
