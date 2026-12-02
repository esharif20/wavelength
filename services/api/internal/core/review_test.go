package core_test

// Tests for review GH-9 (H2, M1, M2, M3, L1). Interleavings are forced with
// gates on the store and blob, so each test failed on the code before the fix.

import (
	"context"
	"errors"
	"math"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/blob"
	"github.com/esharif20/wavelength/services/api/internal/core"
	"github.com/esharif20/wavelength/services/api/internal/store"
	"github.com/esharif20/wavelength/services/api/internal/testutil"
)

// gate pauses the first call that reaches it until released.
type gate struct {
	once    sync.Once
	reached chan struct{}
	release chan struct{}
}

func newGate() *gate { return &gate{reached: make(chan struct{}), release: make(chan struct{})} }

func (g *gate) wait() {
	first := false
	g.once.Do(func() { first = true; close(g.reached) })
	if first {
		<-g.release
	}
}

// reachedWithin reports whether the gate was reached within d.
func (g *gate) reachedWithin(d time.Duration) bool {
	select {
	case <-g.reached:
		return true
	case <-time.After(d):
		return false
	}
}

type gatedBlob struct {
	blob.Store
	afterBaseGet *gate // pauses after a base vector has been read
}

func (b *gatedBlob) Get(ctx context.Context, key string) ([]byte, int64, error) {
	data, gen, err := b.Store.Get(ctx, key)
	if b.afterBaseGet != nil && strings.HasSuffix(key, ".f32") && strings.HasPrefix(key, "subs/") {
		b.afterBaseGet.wait()
	}
	return data, gen, err
}

type gatedStore struct {
	store.Store
	beforeDeleteDeliveries *gate
	beforeUpdate           *gate
}

func (s *gatedStore) DeleteDeliveries(ctx context.Context, subID, owner string) (int, error) {
	if s.beforeDeleteDeliveries != nil {
		s.beforeDeleteDeliveries.wait()
	}
	return s.Store.DeleteDeliveries(ctx, subID, owner)
}

func (s *gatedStore) UpdateSubscription(ctx context.Context, sub store.Subscription) error {
	if s.beforeUpdate != nil {
		s.beforeUpdate.wait()
	}
	return s.Store.UpdateSubscription(ctx, sub)
}

func run(f func()) chan struct{} {
	done := make(chan struct{})
	go func() { defer close(done); f() }()
	return done
}

func waitDone(t *testing.T, ch chan struct{}) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(5 * time.Second):
		t.Fatal("deadlock")
	}
}

// H2: a delivery whose lookup started before DELETE must not survive it.
func TestReviewDeleteWinsOverInFlightDelivery(t *testing.T) {
	e := testutil.New()
	sub, ev := deliverable(t, e)
	m := e.Matches("ev1", ev, e.Clock.Now(), nil)
	// A fresh process: nothing cached, so the delivery path reads the base.
	g := newGate()
	cold := &core.Service{Store: e.Store, Blob: &gatedBlob{Store: e.Blob, afterBaseGet: g}, Index: e.Core.Index,
		Concepts: e.Core.Concepts, Embed: e.Embed, Now: e.Clock.Now}
	var herr error
	deliver := run(func() { herr = cold.HandleMatches(ctx, m) })
	if !g.reachedWithin(time.Second) {
		t.Fatal("delivery never read the base vector")
	}
	var derr error
	del := run(func() { derr = cold.DeleteSubscription(ctx, sub.ID, sub.OwnerUID) })
	time.Sleep(50 * time.Millisecond) // old code: DELETE finishes here
	close(g.release)
	waitDone(t, deliver)
	waitDone(t, del)
	if herr != nil || derr != nil {
		t.Fatal(herr, derr)
	}
	if ds, _ := e.Store.ListDeliveries(ctx, sub.ID, 10); len(ds) != 0 {
		t.Fatalf("delivery survived DELETE: %+v", ds[0].ID)
	}
	// And the next message for the deleted sub writes nothing.
	if err := cold.HandleMatches(ctx, e.Matches("ev2", ev, e.Clock.Now(), nil)); err != nil {
		t.Fatal(err)
	}
	m.EventID = "ev3"
	_ = cold.HandleMatches(ctx, m) // still names sub.ID
	if ds, _ := e.Store.ListDeliveries(ctx, sub.ID, 10); len(ds) != 0 {
		t.Fatal("delivery written after DELETE")
	}
}

// M1(a): two PATCHes from the same stale snapshot keep both changes.
func TestReviewSteerPatchesFromStaleSnapshotKeepBothFields(t *testing.T) {
	e := testutil.New()
	in, _, _ := steerFixture(t, e)
	snap, _ := e.Core.CreateSubscription(ctx, "u1", in)
	if _, err := e.Core.PatchSubscription(ctx, snap, core.Input{Threshold: ptr(0.8)}); err != nil {
		t.Fatal(err)
	}
	got, err := e.Core.PatchSubscription(ctx, snap, core.Input{Weights: map[string]float64{"practical": 0.5}})
	if err != nil {
		t.Fatal(err)
	}
	stored, _ := e.Store.GetSubscription(ctx, snap.ID)
	for _, s := range []store.Subscription{got, stored} {
		if s.Threshold != 0.8 || s.Weights["practical"] != 0.5 {
			t.Fatalf("lost a field: threshold %v weights %v", s.Threshold, s.Weights)
		}
	}
}

// M2: a PATCH that is mid-flight when DELETE starts cannot put the index row back.
func TestReviewSteerPatchDuringDeleteLeavesNoRow(t *testing.T) {
	e := testutil.New()
	in, base, _ := steerFixture(t, e)
	sub, _ := e.Core.CreateSubscription(ctx, "u1", in)
	pg, dg := newGate(), newGate()
	e.Core.Blob = &gatedBlob{Store: e.Blob, afterBaseGet: pg}
	e.Core.Store = &gatedStore{Store: e.Store, beforeDeleteDeliveries: dg}

	var perr error
	patch := run(func() {
		_, perr = e.Core.PatchSubscription(ctx, sub, core.Input{Weights: map[string]float64{"practical": 0.6}})
	})
	if !pg.reachedWithin(time.Second) {
		t.Fatal("PATCH never loaded the base")
	}
	del := run(func() { _ = e.Core.DeleteSubscription(ctx, sub.ID, sub.OwnerUID) })
	dg.reachedWithin(100 * time.Millisecond) // old code: DELETE has removed the row by now
	close(pg.release)
	waitDone(t, patch)
	close(dg.release)
	waitDone(t, del)
	_ = perr // either outcome is fine for the PATCH itself
	steered, _ := testutil.Concepts().Steer(base, map[string]float64{"practical": 0.6})
	if _, ms := e.MatchIndex(steered); len(ms) != 0 {
		t.Fatalf("index row survived DELETE: %v", ms)
	}
	if _, err := e.Store.GetSubscription(ctx, sub.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("document survived DELETE")
	}
}

// L1: a delivery handled while a PATCH is between its index write and its
// document update uses the new weights, so contributions add to the score.
func TestReviewSteerDeliveryDuringPatchUsesNewWeights(t *testing.T) {
	e := testutil.New()
	in, _, ev := steerFixture(t, e)
	sub, _ := e.Core.CreateSubscription(ctx, "u1", in)
	g := newGate()
	e.Core.Store = &gatedStore{Store: e.Store, beforeUpdate: g}
	patch := run(func() {
		_, _ = e.Core.PatchSubscription(ctx, sub, core.Input{Weights: map[string]float64{"practical": 0.6}})
	})
	if !g.reachedWithin(time.Second) {
		t.Fatal("PATCH never reached the update")
	}
	m := e.Matches("ev1", ev, e.Clock.Now(), nil) // matched at the new version
	if len(m.Matches) != 1 {
		t.Fatalf("router found %d matches", len(m.Matches))
	}
	deliver := run(func() { _ = e.Core.HandleMatches(ctx, m) })
	time.Sleep(50 * time.Millisecond)
	close(g.release)
	waitDone(t, patch)
	waitDone(t, deliver)
	d, err := e.Store.GetDelivery(ctx, store.DeliveryID(sub.ID, "ev1"))
	if err != nil {
		t.Fatal(err)
	}
	sum := 0.0
	for _, c := range d.Contributions {
		sum += c
	}
	if math.Abs(sum-d.Score) > 1e-6 {
		t.Fatalf("contributions %v sum to %v, score %v", d.Contributions, sum, d.Score)
	}
}
