package search

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"runtime"
	"runtime/debug"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/blob"
	"github.com/esharif20/wavelength/services/api/internal/testutil"
)

// streamBlob is a streaming store whose pack writes are counted and thrown
// away, so the test's heap holds only the source objects and what Pack
// itself keeps.
type streamBlob struct {
	*blob.Mem
	written   atomic.Int64
	getsAfter atomic.Int64 // object Gets after the first pack byte was written
	keep      bool
	mu        sync.Mutex
	last      []byte
}

func (s *streamBlob) Get(ctx context.Context, key string) ([]byte, int64, error) {
	if s.written.Load() > 0 {
		s.getsAfter.Add(1)
	}
	return s.Mem.Get(ctx, key)
}

func (s *streamBlob) NewReader(ctx context.Context, key string) (io.ReadCloser, error) {
	b, _, err := s.Mem.Get(ctx, key)
	if err != nil {
		return nil, err
	}
	return io.NopCloser(bytes.NewReader(b)), nil
}

type countWriter struct {
	s   *streamBlob
	buf *bytes.Buffer
}

func (w countWriter) Write(p []byte) (int, error) {
	w.s.written.Add(int64(len(p)))
	if w.buf != nil {
		w.buf.Write(p)
	}
	return len(p), nil
}

func (w countWriter) Close() error {
	if w.buf != nil {
		w.s.mu.Lock()
		w.s.last = w.buf.Bytes()
		w.s.mu.Unlock()
	}
	return nil
}

func (s *streamBlob) NewWriter(_ context.Context, _ string) io.WriteCloser {
	w := countWriter{s: s}
	if s.keep {
		w.buf = &bytes.Buffer{}
	}
	return w
}

// TestPackStreamsUnderMemoryBound packs a day of n objects and samples the
// heap while it runs. The old Pack held the whole day: every vector as
// float64 (6000 x 384 x 8 B = 18 MB, twice, in its map and the search
// cache) plus the encoded pack and its gzipped copy. Streaming measured
// ~8 MB of growth whatever n. It also checks the pack's bytes go out before
// most objects are fetched, which is what makes the bound independent of n.
func TestPackStreamsUnderMemoryBound(t *testing.T) {
	if testing.Short() {
		t.Skip("6000 objects")
	}
	const n = 6000
	const bound = 16 << 20
	ctx := context.Background()
	e := testutil.New()
	sb := &streamBlob{Mem: e.Blob}
	a := &Archive{Blob: sb, Lister: MemLister{e.Blob}, Now: e.Clock.Now}
	for i := 0; i < n; i++ {
		j := Job{EventID: fmt.Sprintf("m%05d", i), Title: "Platform Engineer", Company: Company{ID: "c", Name: "Co"},
			Lifecycle: "opened", Skills: []string{"go", "kubernetes"}, Vector: testutil.RandUnit(uint64(i + 1))}
		if err := a.Put(ctx, j); err != nil {
			t.Fatal(err)
		}
	}

	defer debug.SetGCPercent(debug.SetGCPercent(5))
	runtime.GC()
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	base := ms.HeapAlloc
	var peak atomic.Uint64
	done := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		var m runtime.MemStats
		for {
			select {
			case <-done:
				return
			case <-time.After(time.Millisecond):
			}
			runtime.ReadMemStats(&m)
			if m.HeapAlloc > peak.Load() {
				peak.Store(m.HeapAlloc)
			}
		}
	}()
	days, err := a.Pack(ctx, 1)
	close(done)
	wg.Wait()
	if err != nil || len(days) != 1 {
		t.Fatalf("packed %v %v", days, err)
	}
	grew := int64(peak.Load()) - int64(base)
	t.Logf("%d objects: pack %d bytes, heap grew %.1f MB", n, sb.written.Load(), float64(grew)/(1<<20))
	if grew > bound {
		t.Fatalf("heap grew %d bytes packing %d objects, bound %d", grew, n, bound)
	}
	if sb.getsAfter.Load() < n/2 {
		t.Fatalf("only %d object reads after the pack started writing: not streamed", sb.getsAfter.Load())
	}
	if len(a.cache) != 0 {
		t.Fatalf("pack left %d jobs in the search cache", len(a.cache))
	}
}

// TestStreamedPackReadsBack checks the streamed format (jobs before names)
// round-trips through the reader, with vectors intact.
func TestStreamedPackReadsBack(t *testing.T) {
	ctx := context.Background()
	e := testutil.New()
	w := newArchive(e)
	putJobs(t, w, 150, "s")
	want, err := newArchive(e).Recent(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Pack(ctx, 1); err != nil {
		t.Fatal(err)
	}
	p, err := w.readPack(ctx, days(e, 0))
	if err != nil || p == nil || len(p.Names) != 150 || len(p.Jobs) != 150 {
		t.Fatalf("pack %v %v", p != nil, err)
	}
	head, _ := w.readPack(ctx, days(e, 0), false)
	if head == nil || len(head.Names) != 150 || head.Jobs != nil {
		t.Fatalf("names-only read: %+v", head)
	}
	// A fresh archive answers today from the pack (150 uncached > packWorth).
	cb := &countBlob{Mem: e.Blob}
	got, err := (&Archive{Blob: cb, Lister: MemLister{e.Blob}, Now: e.Clock.Now}).Recent(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if cb.gets() != 1 {
		t.Fatalf("%d gets, want the one pack", cb.gets())
	}
	sameJobs(t, got, want)
}

// TestPackFailureKeepsOldPack aborts mid-stream (a cancelled context makes
// an object read fail) and checks the previous pack is still readable.
func TestPackFailureKeepsOldPack(t *testing.T) {
	ctx := context.Background()
	e := testutil.New()
	w := newArchive(e)
	putJobs(t, w, 100, "f")
	if _, err := w.Pack(ctx, 1); err != nil {
		t.Fatal(err)
	}
	putJobs(t, w, 120, "g")
	fb := &failBlob{Mem: e.Blob, after: 50}
	if _, err := (&Archive{Blob: fb, Lister: MemLister{e.Blob}, Now: e.Clock.Now}).Pack(ctx, 1); err == nil {
		t.Fatal("pack should fail")
	}
	p, _ := w.readPack(ctx, days(e, 0))
	if p == nil || len(p.Names) != 100 {
		t.Fatalf("old pack lost: %+v", p != nil)
	}
}

type failBlob struct {
	*blob.Mem
	after int64
	n     atomic.Int64
}

func (f *failBlob) Get(ctx context.Context, key string) ([]byte, int64, error) {
	if f.n.Add(1) > f.after {
		return nil, 0, fmt.Errorf("storage down")
	}
	return f.Mem.Get(ctx, key)
}
