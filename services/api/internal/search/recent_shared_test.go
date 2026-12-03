package search

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/testutil"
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
