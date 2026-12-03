package store

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"cloud.google.com/go/firestore"
)

// TestFirestoreEmulator runs the Firestore store against the emulator. It
// skips unless FIRESTORE_EMULATOR_HOST is set, e.g.
// FIRESTORE_EMULATOR_HOST=localhost:8080 go test ./internal/store -run Emulator
func TestFirestoreEmulator(t *testing.T) {
	if os.Getenv("FIRESTORE_EMULATOR_HOST") == "" {
		t.Skip("FIRESTORE_EMULATOR_HOST not set")
	}
	ctx := context.Background()
	c, err := firestore.NewClient(ctx, fmt.Sprintf("wavelength-test-%d", time.Now().UnixNano()))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	f := Firestore{C: c}
	now := time.Now().UTC().Truncate(time.Microsecond)

	sub := Subscription{ID: "s1", OwnerUID: "alice", Text: "t", Weights: map[string]float64{"practical": 0.3}, Threshold: 0.62, CreatedAt: now, UpdatedAt: now}
	if err := f.CreateSubscription(ctx, sub); err != nil {
		t.Fatal(err)
	}
	if err := f.CreateSubscription(ctx, sub); !errors.Is(err, ErrExists) {
		t.Fatalf("second create: %v", err)
	}
	got, err := f.GetSubscription(ctx, "s1")
	if err != nil || got.ID != "s1" || got.Weights["practical"] != 0.3 || !got.CreatedAt.Equal(now) {
		t.Fatalf("get %+v %v", got, err)
	}
	if subs, _ := f.ListSubscriptions(ctx, "alice"); len(subs) != 1 {
		t.Fatalf("list %d", len(subs))
	}
	got.IndexVersion = 7
	got.PickK, got.BarN, got.BarAt, got.ExpiresAt, got.LastSeenAt = -1, 300, &now, &now, &now
	if err := f.UpdateSubscription(ctx, got); err != nil {
		t.Fatal(err)
	}
	if back, _ := f.GetSubscription(ctx, "s1"); back.PickK != -1 || back.BarN != 300 || back.BarAt == nil || back.ExpiresAt == nil || back.LastSeenAt == nil {
		t.Fatalf("update lost fields: %+v", back)
	}
	if err := f.UpdateSubscription(ctx, Subscription{ID: "missing"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("update missing: %v", err)
	}

	exp := now.Add(time.Hour)
	for i, ev := range []string{"e1", "e2", "e3"} {
		d := Delivery{ID: DeliveryID("s1", ev), SubID: "s1", OwnerUID: "alice", EventID: ev, Score: 0.7,
			Contributions: map[string]float64{"base": 0.6, "practical": 0.1},
			Route:         Route{Mode: "sharded", Shards: []int{1}, Calls: []Call{{Worker: "matcher-0", Shards: []int{1}, Status: "ok", LatencyUS: 900}}},
			Hops:          Hops{Delivered: now.Add(time.Duration(i) * time.Second).Format(time.RFC3339Nano)}, Sandbox: i == 2}
		if i == 2 {
			d.ExpiresAt = &exp
		}
		if err := f.CreateDelivery(ctx, d); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.CreateDelivery(ctx, Delivery{ID: DeliveryID("s1", "e1"), SubID: "s1"}); !errors.Is(err, ErrExists) {
		t.Fatalf("redelivery: %v", err)
	}
	ds, err := f.ListDeliveries(ctx, "s1", 2)
	if err != nil || len(ds) != 2 || ds[0].EventID != "e3" || ds[0].Feedback != nil {
		t.Fatalf("list deliveries %+v %v", ds, err)
	}
	// expires_at must be a Firestore timestamp for the TTL policy.
	snap, _ := c.Collection("deliveries").Doc(DeliveryID("s1", "e3")).Get(ctx)
	if v, _ := snap.DataAt("expires_at"); v == nil {
		t.Fatal("expires_at missing")
	} else if _, ok := v.(time.Time); !ok {
		t.Fatalf("expires_at stored as %T", v)
	}
	snap, _ = c.Collection("deliveries").Doc(DeliveryID("s1", "e1")).Get(ctx)
	if _, err := snap.DataAt("expires_at"); err == nil {
		t.Fatal("non-sandbox delivery has expires_at")
	}
	if err := f.SetFeedback(ctx, DeliveryID("s1", "e1"), -1); err != nil {
		t.Fatal(err)
	}
	if d, _ := f.GetDelivery(ctx, DeliveryID("s1", "e1")); d.Feedback == nil || *d.Feedback != -1 {
		t.Fatalf("feedback %+v", d.Feedback)
	}
	_ = f.CreateDelivery(ctx, Delivery{ID: DeliveryID("s1", "bob-e"), SubID: "s1", OwnerUID: "bob"})
	if n, err := f.DeleteDeliveries(ctx, "s1", "bob"); err != nil || n != 1 {
		t.Fatalf("delete bob's deliveries %d %v", n, err)
	}
	if n, err := f.DeleteDeliveries(ctx, "s1", ""); err != nil || n != 3 {
		t.Fatalf("delete deliveries %d %v", n, err)
	}
	if err := f.DeleteSubscription(ctx, "s1"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.GetSubscription(ctx, "s1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("after delete: %v", err)
	}

	if err := f.PutEvent(ctx, Event{ID: "e1", Title: "x", PublishedAt: now.Add(-48 * time.Hour), ExpiresAt: now.Add(720 * time.Hour)}); err != nil {
		t.Fatal(err)
	}
	_ = f.PutEvent(ctx, Event{ID: "e0", PublishedAt: now.Add(-40 * 24 * time.Hour)})
	if evs, _ := f.ListEvents(ctx, now.Add(-30*24*time.Hour)); len(evs) != 1 || evs[0].ID != "e1" {
		t.Fatalf("events %+v", evs)
	}

	r := Run{ID: "r1", Config: RunConfig{Mode: "sharded", RatePerS: 5, Count: 3, Faults: map[string]Fault{"matcher-1": {Kind: "delay", DelayMS: 100}}},
		Status: "pending", StartedAt: now, Results: RunResults{Histograms: map[string][]int64{"end_to_end": {0, 2, 1}}}}
	if err := f.CreateRun(ctx, r); err != nil {
		t.Fatal(err)
	}
	r.Status = "done"
	if err := f.PutRun(ctx, r); err != nil {
		t.Fatal(err)
	}
	gr, err := f.GetRun(ctx, "r1")
	if err != nil || gr.Status != "done" || gr.Config.Faults["matcher-1"].DelayMS != 100 || gr.Results.Histograms["end_to_end"][1] != 2 {
		t.Fatalf("run %+v %v", gr, err)
	}
	if runs, _ := f.ListRuns(ctx, 10); len(runs) != 1 {
		t.Fatalf("runs %d", len(runs))
	}
	if err := f.PutUser(ctx, "alice", User{Email: "a@x", Allowlisted: true}); err != nil {
		t.Fatal(err)
	}
	if u, _ := f.GetUser(ctx, "alice"); !u.Allowlisted {
		t.Fatal("user")
	}
	if _, err := f.GetUser(ctx, "nobody"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing user: %v", err)
	}
}
