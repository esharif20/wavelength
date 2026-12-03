package search

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/testutil"
)

// countGate is a lister that counts calls and, while gate is set, blocks
// them: a cold scan that has not finished.
type countGate struct {
	MemLister
	calls atomic.Int32
	gate  chan struct{}
	once  sync.Once
}

// open releases the held listing (once; also at cleanup, so a failing test never hangs the run).
func (g *countGate) open() { g.once.Do(func() { close(g.gate) }) }

func (g *countGate) List(ctx context.Context, prefix string) ([]string, error) {
	g.calls.Add(1)
	if g.gate != nil {
		select {
		case <-g.gate:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return g.MemLister.List(ctx, prefix)
}

// snapEnv archives three jobs (today, 3 days ago, 10 days ago), writes the
// snapshot from a warm archive, and returns a second, cold archive (a new
// api instance) over the same bucket whose listing is held.
func snapEnv(t *testing.T) (*testutil.Env, *Archive, *countGate) {
	t.Helper()
	ctx := context.Background()
	e := testutil.New()
	warm := newArchive(e)
	now := e.Clock.Now()
	for _, j := range []Job{
		{EventID: "today", URL: "https://jobs.example.com/1", Lifecycle: "opened", ArrivedAt: now, Vector: testutil.RandUnit(1)},
		{EventID: "three", URL: "https://jobs.example.com/2", Lifecycle: "opened", ArrivedAt: now.AddDate(0, 0, -3), Vector: testutil.RandUnit(2)},
		{EventID: "ten", URL: "https://jobs.example.com/3", Lifecycle: "opened", ArrivedAt: now.AddDate(0, 0, -10), Vector: testutil.RandUnit(3)},
	} {
		if err := warm.Put(ctx, j); err != nil {
			t.Fatal(err)
		}
	}
	if n, err := warm.WriteSnapshot(ctx); err != nil || n != 3 {
		t.Fatalf("snapshot %d %v", n, err)
	}
	g := &countGate{MemLister: MemLister{e.Blob}, gate: make(chan struct{})}
	t.Cleanup(g.open)
	return e, &Archive{Blob: e.Blob, Lister: g, Now: e.Clock.Now}, g
}

func ids(js []Job) map[string]bool {
	out := map[string]bool{}
	for _, j := range js {
		out[j.EventID] = true
	}
	return out
}

// A cold instance answers its first read from the snapshot (one object)
// instead of a 10-25 s scan of every day, then refreshes in the
// background: a job archived after the snapshot appears once it lands.
func TestColdRecentServesTheSnapshotThenRefreshes(t *testing.T) {
	ctx := context.Background()
	e, cold, g := snapEnv(t)
	// Archived by another instance after the snapshot was written.
	other := newArchive(e)
	if err := other.Put(ctx, Job{EventID: "late", Lifecycle: "opened", ArrivedAt: e.Clock.Now(), Vector: testutil.RandUnit(4)}); err != nil {
		t.Fatal(err)
	}
	got := make(chan []Job, 1)
	go func() { js, _ := cold.Recent(ctx, RecentDays); got <- js }()
	select {
	case js := <-got:
		if w := ids(js); len(js) != 3 || !w["today"] || !w["three"] || !w["ten"] {
			t.Fatalf("from the snapshot: %v", w)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the cold read waited for the listing")
	}
	g.open()
	cold.waitFlights()
	js, err := cold.Recent(ctx, RecentDays)
	if err != nil || !ids(js)["late"] {
		t.Fatalf("after the refresh: %v %v", ids(js), err)
	}
}

// A shorter window is cut from the snapshot by arrival day, as a scan of
// that many days would read it.
func TestSnapshotServesShorterWindows(t *testing.T) {
	ctx := context.Background()
	_, cold, _ := snapEnv(t)

	js, err := cold.Recent(ctx, 7)
	if w := ids(js); err != nil || len(js) != 2 || !w["today"] || !w["three"] {
		t.Fatalf("7 days: %v %v", w, err)
	}
}

// A snapshot older than SnapshotMaxAge (the packer stopped) is not
// served: the read scans as before.
func TestOldSnapshotIsIgnored(t *testing.T) {
	ctx := context.Background()
	e, cold, g := snapEnv(t)
	e.Clock.Add(SnapshotMaxAge + time.Minute)
	got := make(chan []Job, 1)
	go func() { js, _ := cold.Recent(ctx, RecentDays); got <- js }()
	select {
	case <-got:
		t.Fatal("served an old snapshot")
	case <-time.After(200 * time.Millisecond):
	}
	g.open()
	if js := <-got; len(js) == 0 {
		t.Fatal("the scan found nothing")
	}
}

// No snapshot, or an unreadable one, costs speed, never an answer.
func TestMissingOrBadSnapshotScans(t *testing.T) {
	ctx := context.Background()
	for _, bad := range []bool{false, true} {
		e := testutil.New()
		a := newArchive(e)
		if err := a.Put(ctx, Job{EventID: "x", ArrivedAt: e.Clock.Now(), Vector: testutil.RandUnit(1)}); err != nil {
			t.Fatal(err)
		}
		if bad {
			if err := e.Blob.Put(ctx, snapshotName, []byte("not gzip")); err != nil {
				t.Fatal(err)
			}
		}
		cold := newArchive(e)
		if js, err := cold.Recent(ctx, RecentDays); err != nil || !ids(js)["x"] {
			t.Fatalf("bad=%v: %v %v", bad, ids(js), err)
		}
	}
}

// The twin check (Rekey) must never answer from a snapshot: a twin that
// arrived after it would read as "no twin" and a re-keyed posting would be
// delivered as a new job (workable-rekey.md). Until a real scan lands the
// lookup stays ErrNotWarm, so the push is redelivered.
func TestURLIndexWaitsForARealScan(t *testing.T) {
	ctx := context.Background()
	e, cold, g := snapEnv(t)
	other := newArchive(e)
	if err := other.Put(ctx, Job{EventID: "twin", URL: "https://jobs.example.com/new", Lifecycle: "opened", ArrivedAt: e.Clock.Now(), Vector: testutil.RandUnit(5)}); err != nil {
		t.Fatal(err)
	}
	if _, err := cold.Recent(ctx, RecentDays); err != nil {
		t.Fatal(err)
	}
	if _, _, err := cold.LiveByURL(ctx, "https://jobs.example.com/new"); !errors.Is(err, ErrNotWarm) {
		t.Fatalf("lookup on the snapshot: %v", err)
	}
	time.Sleep(50 * time.Millisecond)
	if _, _, err := cold.LiveByURL(ctx, "https://jobs.example.com/new"); !errors.Is(err, ErrNotWarm) {
		t.Fatalf("index built from the snapshot: %v", err)
	}
	g.open()
	cold.waitFlights()
	deadline := time.Now().Add(2 * time.Second)
	for {
		id, ok, err := cold.LiveByURL(ctx, "https://jobs.example.com/new")
		if err == nil {
			if !ok || id != "twin" {
				t.Fatalf("twin %q %v", id, ok)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("index never built: %v", err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// The packer writes the snapshot from a real scan, never from a snapshot
// it loaded itself (a cold packer would copy a stale one forward).
func TestWriteSnapshotUsesARealScan(t *testing.T) {
	ctx := context.Background()
	e, cold, g := snapEnv(t)
	if err := newArchive(e).Put(ctx, Job{EventID: "late", ArrivedAt: e.Clock.Now(), Vector: testutil.RandUnit(6)}); err != nil {
		t.Fatal(err)
	}
	done := make(chan int, 1)
	go func() { n, _ := cold.WriteSnapshot(ctx); done <- n }()
	select {
	case <-done:
		t.Fatal("wrote before the scan finished")
	case <-time.After(200 * time.Millisecond):
	}
	g.open()
	if n := <-done; n != 4 {
		t.Fatalf("snapshot of %d jobs, want 4", n)
	}
}
