package search

import (
	"context"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"cloud.google.com/go/storage"

	"github.com/esharif20/wavelength/services/api/internal/blob"
	"github.com/esharif20/wavelength/services/api/internal/testutil"
)

// TestColdRecentAtScale times a cold Recent over the ingest backfill (12k
// jobs arriving in one day) against a GCS emulator, which answers faster
// than real GCS, so the time is a lower bound. Run with
// STORAGE_EMULATOR_HOST=localhost:4443 SCALE_GCS=1.
func TestColdRecentAtScale(t *testing.T) {
	if os.Getenv("SCALE_GCS") != "1" || os.Getenv("STORAGE_EMULATOR_HOST") == "" {
		t.Skip("set SCALE_GCS=1 and STORAGE_EMULATOR_HOST")
	}
	const n = 12000
	ctx := context.Background()
	c, err := storage.NewClient(ctx, storage.WithJSONReads())
	if err != nil {
		t.Fatal(err)
	}
	bucket := fmt.Sprintf("scale-%d", time.Now().UnixNano())
	if err := c.Bucket(bucket).Create(ctx, "scale", nil); err != nil {
		t.Fatal(err)
	}
	st := blob.GCS{Bucket: c.Bucket(bucket), Name: bucket}
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	writer := &Archive{Blob: st, Lister: GCSLister{Bucket: c.Bucket(bucket)}, Now: func() time.Time { return now }}
	start := time.Now()
	var wg sync.WaitGroup
	sem := make(chan struct{}, 64)
	for i := 0; i < n; i++ {
		wg.Add(1)
		sem <- struct{}{}
		go func(i int) {
			defer wg.Done()
			defer func() { <-sem }()
			j := Job{EventID: fmt.Sprintf("%016x", i), Title: "Backend Engineer", URL: "https://example.com/j",
				Company: Company{ID: "acme", Name: "Acme"}, Lifecycle: "opened", Skills: []string{"Go", "Kubernetes"},
				Attrs: map[string]string{"country": "GB", "field": "software"}, Vector: testutil.RandUnit(uint64(i))}
			if err := writer.Put(ctx, j); err != nil {
				t.Error(err)
			}
		}(i)
	}
	wg.Wait()
	t.Logf("wrote %d objects in %s", n, time.Since(start).Round(time.Millisecond))
	if t.Failed() {
		return
	}
	writePacks(t, ctx, writer)

	cold := &Archive{Blob: st, Lister: GCSLister{Bucket: c.Bucket(bucket)}, Now: func() time.Time { return now }}
	start = time.Now()
	jobs, err := cold.Recent(ctx, 7)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("cold Recent(7): %d jobs in %s", len(jobs), time.Since(start).Round(time.Millisecond))
	start = time.Now()
	if _, err := cold.Recent(ctx, 7); err != nil {
		t.Fatal(err)
	}
	t.Logf("warm Recent(7): %s", time.Since(start).Round(time.Millisecond))
}
