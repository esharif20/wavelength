package search

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"sync/atomic"
	"testing"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/blob"
	"github.com/esharif20/wavelength/services/api/internal/testutil"
)

type countLister struct {
	MemLister
	calls int
}

func (c *countLister) List(ctx context.Context, prefix string) ([]string, error) {
	c.calls++
	return c.MemLister.List(ctx, prefix)
}

type countBlob struct {
	*blob.Mem
	n atomic.Int64
}

func (c *countBlob) gets() int { return int(c.n.Load()) }

func (c *countBlob) Get(ctx context.Context, key string) ([]byte, int64, error) {
	// The cold instance's one snapshot lookup (snapshot.go) is not a read of the days.
	if key != snapshotName {
		c.n.Add(1)
	}
	return c.Mem.Get(ctx, key)
}

func putJobs(t *testing.T, a *Archive, n int, prefix string) {
	t.Helper()
	for i := 0; i < n; i++ {
		j := Job{EventID: fmt.Sprintf("%s%03d", prefix, i), Title: "t", Company: Company{ID: "c"},
			Lifecycle: "opened", Vector: testutil.RandUnit(uint64(i + 1))}
		if err := a.Put(context.Background(), j); err != nil {
			t.Fatal(err)
		}
	}
}

func sameJobs(t *testing.T, got, want []Job) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%d jobs, want %d", len(got), len(want))
	}
	for i := range want {
		g, w := got[i], want[i]
		if g.EventID != w.EventID || g.Lifecycle != w.Lifecycle || len(g.Vector) != len(w.Vector) {
			t.Fatalf("job %d: %+v vs %+v", i, g.EventID, w.EventID)
		}
		for k := range w.Vector {
			if math.Abs(g.Vector[k]-w.Vector[k]) > 1e-6 {
				t.Fatalf("job %s vector[%d] %v vs %v", g.EventID, k, g.Vector[k], w.Vector[k])
			}
		}
	}
}

func TestSealedPackAnswersWithoutListing(t *testing.T) {
	ctx := context.Background()
	e := testutil.New()
	w := newArchive(e)
	putJobs(t, w, 100, "a")
	// A job closed the same day keeps its own object; the pack keeps both.
	w.Put(ctx, Job{EventID: "a000", Lifecycle: "closed"})
	want, err := newArchive(e).Recent(ctx, 2)
	if err != nil {
		t.Fatal(err)
	}

	// The pack written during the day is not sealed; after the day ends
	// and sealAfter passes it is rewritten sealed.
	if days, err := w.Pack(ctx, 1); err != nil || len(days) != 1 {
		t.Fatalf("pack today: %v %v", days, err)
	}
	if p, _ := w.readPack(ctx, days(e, 0)); p == nil || p.Sealed || len(p.Names) != 101 {
		t.Fatalf("today's pack %+v", p)
	}
	e.Clock.Add(24*time.Hour + sealAfter)
	if days, err := w.Pack(ctx, 2); err != nil || len(days) != 1 {
		t.Fatalf("seal: %v %v", days, err)
	}
	if again, _ := w.Pack(ctx, 2); len(again) != 0 {
		t.Fatalf("a sealed pack was rewritten: %v", again)
	}

	cb := &countBlob{Mem: e.Blob}
	cl := &countLister{MemLister: MemLister{e.Blob}}
	cold := &Archive{Blob: cb, Lister: cl, Now: e.Clock.Now}
	got, err := cold.Recent(ctx, 2)
	if err != nil {
		t.Fatal(err)
	}
	sameJobs(t, got, want)
	// Today is listed (empty); yesterday is its sealed pack: one GET.
	if cl.calls != 1 || cb.gets() != 1 {
		t.Fatalf("cold read: %d lists, %d gets", cl.calls, cb.gets())
	}
	// Warm, within TodayTTL: today's listing is reused, not listed again.
	if _, err := cold.Recent(ctx, 2); err != nil || cl.calls != 1 || cb.gets() != 1 {
		t.Fatalf("warm read: %d lists, %d gets", cl.calls, cb.gets())
	}
	// A job this archive writes shows at once, without a new listing.
	if err := cold.Put(ctx, Job{EventID: "fresh", Vector: testutil.RandUnit(5)}); err != nil {
		t.Fatal(err)
	}
	if js, err := cold.Recent(ctx, 2); err != nil || cl.calls != 1 || !hasJob(js, "fresh") {
		t.Fatalf("own put: %d lists, err %v", cl.calls, err)
	}
	// Once the shared result expires (RecentTTL, longer than TodayTTL)
	// today is listed again, in the background.
	e.Clock.Add(RecentTTL)
	if _, err := cold.Recent(ctx, 2); err != nil {
		t.Fatal(err)
	}
	cold.waitFlights()
	if cl.calls != 2 {
		t.Fatalf("after ttl: %d lists", cl.calls)
	}
}

type gateLister struct {
	MemLister
	gate chan struct{}
}

func (g *gateLister) List(ctx context.Context, prefix string) ([]string, error) {
	if g.gate != nil {
		<-g.gate
	}
	return g.MemLister.List(ctx, prefix)
}

// e2e-live #6: past RecentTTL a caller gets the current scan (with its
// Puts) at once while the re-list runs; it never waits on the listing.
func TestExpiredScanServesWhileRefreshing(t *testing.T) {
	ctx := context.Background()
	e := testutil.New()
	gl := &gateLister{MemLister: MemLister{e.Blob}}
	a := &Archive{Blob: e.Blob, Lister: gl, Now: e.Clock.Now}
	if err := a.Put(ctx, Job{EventID: "one", Vector: testutil.RandUnit(1), ArrivedAt: e.Clock.Now()}); err != nil {
		t.Fatal(err)
	}
	if js, err := a.Recent(ctx, 1); err != nil || !hasJob(js, "one") {
		t.Fatalf("first scan %v", err)
	}
	gl.gate = make(chan struct{})
	e.Clock.Add(RecentTTL)
	if err := a.Put(ctx, Job{EventID: "two", Vector: testutil.RandUnit(2), ArrivedAt: e.Clock.Now()}); err != nil {
		t.Fatal(err)
	}
	done := make(chan []Job, 1)
	go func() { js, _ := a.Recent(ctx, 1); done <- js }()
	select {
	case js := <-done:
		if !hasJob(js, "one") || !hasJob(js, "two") {
			t.Fatalf("stale answer lacks jobs: %d", len(js))
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Recent waited on the re-list")
	}
	close(gl.gate)
	a.waitFlights()
}

func hasJob(js []Job, id string) bool {
	for _, j := range js {
		if j.EventID == id {
			return true
		}
	}
	return false
}

func days(e *testutil.Env, back int) string {
	return e.Clock.Now().UTC().AddDate(0, 0, -back).Format("2006-01-02")
}

func TestTodayReadsPackOnlyWhenWorthIt(t *testing.T) {
	ctx := context.Background()
	e := testutil.New()
	w := newArchive(e)
	putJobs(t, w, packWorth+10, "b")
	if _, err := w.Pack(ctx, 1); err != nil {
		t.Fatal(err)
	}
	// Written after the pack: found by listing and fetched on its own.
	putJobs(t, w, 1, "late")
	cb := &countBlob{Mem: e.Blob}
	cold := &Archive{Blob: cb, Lister: MemLister{e.Blob}, Now: e.Clock.Now}
	got, err := cold.Recent(ctx, 1)
	if err != nil || len(got) != packWorth+11 {
		t.Fatalf("%d jobs %v", len(got), err)
	}
	if cb.gets() != 2 { // the pack, then the late object
		t.Fatalf("%d gets, want 2", cb.gets())
	}

	// A few uncached objects are fetched one by one, without the pack.
	e2 := testutil.New()
	w2 := newArchive(e2)
	putJobs(t, w2, 5, "c")
	w2.Pack(ctx, 1)
	cb2 := &countBlob{Mem: e2.Blob}
	if _, err := (&Archive{Blob: cb2, Lister: MemLister{e2.Blob}, Now: e2.Clock.Now}).Recent(ctx, 1); err != nil || cb2.gets() != 5 {
		t.Fatalf("small day: %d gets %v", cb2.gets(), err)
	}
}

func TestBadPackIsIgnored(t *testing.T) {
	ctx := context.Background()
	e := testutil.New()
	w := newArchive(e)
	putJobs(t, w, 3, "d")
	e.Clock.Add(24*time.Hour + sealAfter)
	e.Blob.Put(ctx, packName(days(e, 1)), []byte("not gzip"))
	if got, err := newArchive(e).Recent(ctx, 2); err != nil || len(got) != 3 {
		t.Fatalf("unreadable pack: %d jobs %v", len(got), err)
	}
	// A pack whose names and jobs disagree is skipped and the day listed.
	w.Pack(ctx, 2)
	p, _ := w.readPack(ctx, days(e, 1))
	p.Names = append(p.Names, "extra")
	writePackForTest(t, w, p)
	got, err := newArchive(e).Recent(ctx, 2)
	if err != nil || len(got) != 3 {
		t.Fatalf("%d jobs %v", len(got), err)
	}
}

// Archived Workable jobs carry padded company names (e2e F9); reads
// collapse them.
func TestCompanyNameTrimmedOnRead(t *testing.T) {
	var j Job
	if err := json.Unmarshal([]byte(`{"event_id":"w","company":{"id":"acme","name":"\n    Acme  Robotics\n  "}}`), &j); err != nil {
		t.Fatal(err)
	}
	if j.Company.Name != "Acme Robotics" || j.Company.ID != "acme" {
		t.Fatalf("%+v", j.Company)
	}
}
