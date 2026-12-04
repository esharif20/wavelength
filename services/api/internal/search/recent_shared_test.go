package search

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/testutil"
	"github.com/esharif20/wavelength/services/api/internal/verdict"
)

type slowLister struct {
	MemLister
	calls atomic.Int32
}

func (s *slowLister) List(ctx context.Context, prefix string) ([]string, error) {
	s.calls.Add(1)
	time.Sleep(20 * time.Millisecond) // long enough for the callers to overlap
	return s.MemLister.List(ctx, prefix)
}

// The owner's page loads fire /inbox, /search, /market, /market/next and
// /activity together; each scanned the archive itself and twelve at once
// OOM-killed the api (13:34:51). Concurrent Recent calls now share one
// scan, a fresh result is reused, and a Put still shows at once.
func TestRecentSharesOneScan(t *testing.T) {
	ctx := context.Background()
	e := testutil.New()
	l := &slowLister{MemLister: MemLister{e.Blob}}
	a := &Archive{Blob: e.Blob, Lister: l, Now: e.Clock.Now}
	for _, id := range []string{"a", "b", "c"} {
		if err := a.Put(ctx, Job{EventID: id, Vector: testutil.RandUnit(1)}); err != nil {
			t.Fatal(err)
		}
	}
	var wg sync.WaitGroup
	for range 12 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if js, err := a.Recent(ctx, 30); err != nil || len(js) != 3 {
				t.Errorf("%d %v", len(js), err)
			}
		}()
	}
	wg.Wait()
	// One scan lists each of the 30 days once (today's listing is cached).
	if n := l.calls.Load(); n > 30 {
		t.Fatalf("%d lists for 12 concurrent calls", n)
	}
	before := l.calls.Load()
	if _, err := a.Recent(ctx, 30); err != nil || l.calls.Load() != before {
		t.Fatalf("fresh result not reused: %d -> %d", before, l.calls.Load())
	}
	if err := a.Put(ctx, Job{EventID: "d", Vector: testutil.RandUnit(2)}); err != nil {
		t.Fatal(err)
	}
	if js, _ := a.Recent(ctx, 30); len(js) != 4 {
		t.Fatalf("put not seen: %d", len(js))
	}
}

// JR-66: a sweep lands jobs one Put at a time, and each Put used to throw
// the shared scan away, so a new search rescanned. Puts now merge into the
// cached result: no new listing, the same answer a rescan gives (latest
// state per event, closings keep the open vector, newest first), jobs
// outside the window stay out, and a new UTC day rescans.
func TestPutsMergeIntoTheSharedScan(t *testing.T) {
	ctx := context.Background()
	e := testutil.New()
	l := &slowLister{MemLister: MemLister{e.Blob}}
	a := &Archive{Blob: e.Blob, Lister: l, Now: e.Clock.Now}
	now := e.Clock.Now()
	for i, id := range []string{"a", "b"} {
		if err := a.Put(ctx, Job{EventID: id, Lifecycle: "opened", Vector: testutil.RandUnit(uint64(i + 1)), ArrivedAt: now.Add(-time.Hour)}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := a.Recent(ctx, 7); err != nil {
		t.Fatal(err)
	}
	lists := l.calls.Load()
	e.Clock.Add(time.Minute)
	puts := []Job{
		{EventID: "c", Lifecycle: "opened", Vector: testutil.RandUnit(3), ArrivedAt: e.Clock.Now()},
		{EventID: "a", Lifecycle: "closed", ArrivedAt: e.Clock.Now()},
		{EventID: "old", Lifecycle: "opened", Vector: testutil.RandUnit(4), ArrivedAt: now.AddDate(0, 0, -20)},
	}
	for _, j := range puts {
		if err := a.Put(ctx, j); err != nil {
			t.Fatal(err)
		}
	}
	got, err := a.Recent(ctx, 7)
	if err != nil {
		t.Fatal(err)
	}
	if l.calls.Load() != lists {
		t.Fatalf("rescanned: %d -> %d lists", lists, l.calls.Load())
	}
	fresh := &Archive{Blob: e.Blob, Lister: MemLister{e.Blob}, Now: e.Clock.Now}
	want, err := fresh.Recent(ctx, 7)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || len(want) != 3 {
		t.Fatalf("got %d want %d", len(got), len(want))
	}
	for i := range got {
		if got[i].EventID != want[i].EventID || got[i].Lifecycle != want[i].Lifecycle || len(got[i].Vector) != len(want[i].Vector) {
			t.Fatalf("%d: merged %+v rescan %+v", i, got[i].EventID+"/"+got[i].Lifecycle, want[i].EventID+"/"+want[i].Lifecycle)
		}
	}
	if got[0].EventID != "a" || got[0].Lifecycle != "closed" || len(got[0].Vector) == 0 {
		t.Fatalf("closing first, keeping the vector: %+v", got[0].EventID)
	}
	// Midnight moves the window: rescan.
	e.Clock.Add(24 * time.Hour)
	if _, err := a.Recent(ctx, 7); err != nil || l.calls.Load() == lists {
		t.Fatal("no rescan on a new day")
	}
}

// e2e F9: a "refreshed" job (same ad, card fixed) is archived under today
// but is not new: Recent keeps the job's first arrival, lifecycle, text
// and vector and takes only the fixed date and company; one whose original
// is outside the window stays out. Same answer from a scan and a merge.
func TestRefreshedKeepsArrival(t *testing.T) {
	ctx := context.Background()
	e := testutil.New()
	a := &Archive{Blob: e.Blob, Lister: MemLister{e.Blob}, Now: e.Clock.Now}
	now := e.Clock.Now()
	orig := Job{EventID: "w", Title: "Graduate Engineer", Lifecycle: "opened", Vector: testutil.RandUnit(1),
		Company: Company{Name: "Acme"}, ArrivedAt: now.Add(-72 * time.Hour)}
	if err := a.Put(ctx, orig); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Recent(ctx, 7); err != nil { // cached, so the next Put merges
		t.Fatal(err)
	}
	fixed := Job{EventID: "w", Title: "Graduate Engineer", Lifecycle: "refreshed", Vector: testutil.RandUnit(2),
		Company: Company{Name: "Acme Ltd"}, PublishedAt: "2026-11-28T09:00:00Z", ArrivedAt: now,
		Location: &Location{City: "London", Raw: "London, UK"},
		Pay:      &Pay{Min: func(x float64) *float64 { return &x }(40000), Currency: "GBP", Period: "year", Layer: "stated_text"},
		Stated:   []verdict.Stated{{Kind: "years", Value: "2", Essential: true, Quote: "2-4 years of experience in backend engineering"}}}
	stray := Job{EventID: "gone", Title: "Old Job", Lifecycle: "refreshed", Vector: testutil.RandUnit(3), ArrivedAt: now}
	for _, j := range []Job{fixed, stray} {
		if err := a.Put(ctx, j); err != nil {
			t.Fatal(err)
		}
	}
	fresh := &Archive{Blob: e.Blob, Lister: MemLister{e.Blob}, Now: e.Clock.Now}
	for name, ar := range map[string]*Archive{"merged": a, "scanned": fresh} {
		js, err := ar.Recent(ctx, 7)
		if err != nil {
			t.Fatal(err)
		}
		if len(js) != 1 {
			t.Fatalf("%s: %d jobs", name, len(js))
		}
		j := js[0]
		if !j.ArrivedAt.Equal(orig.ArrivedAt) || j.Lifecycle != "opened" || j.PublishedAt != fixed.PublishedAt ||
			j.Company.Name != "Acme Ltd" || j.Vector[0] != orig.Vector[0] ||
			// A refresh also carries the location ingest did not keep before.
			j.Location == nil || j.Location.City != "London" ||
			// and the stated requirements archived jobs predate.
			len(j.Stated) != 1 || j.Stated[0].Value != "2" ||
			// and the pay ingest reads since I1.
			j.Pay == nil || *j.Pay.Min != 40000 {
			t.Fatalf("%s: %+v", name, j)
		}
	}
	// The refreshed object does not overwrite a job opened the same day.
	same := Job{EventID: "t", Lifecycle: "opened", Vector: testutil.RandUnit(4), ArrivedAt: now}
	if err := a.Put(ctx, same); err != nil {
		t.Fatal(err)
	}
	if err := a.Put(ctx, Job{EventID: "t", Lifecycle: "refreshed", Vector: testutil.RandUnit(4), PublishedAt: "2026-12-01T00:00:00Z", ArrivedAt: now}); err != nil {
		t.Fatal(err)
	}
	js, _ := (&Archive{Blob: e.Blob, Lister: MemLister{e.Blob}, Now: e.Clock.Now}).Recent(ctx, 7)
	found := false
	for _, j := range js {
		if j.EventID == "t" {
			found = j.Lifecycle == "opened" && j.PublishedAt == "2026-12-01T00:00:00Z"
		}
	}
	if !found {
		t.Fatalf("same-day refresh: %+v", js)
	}
}
