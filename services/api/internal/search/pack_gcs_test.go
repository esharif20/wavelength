package search

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"cloud.google.com/go/storage"

	"github.com/esharif20/wavelength/services/api/internal/blob"
	"github.com/esharif20/wavelength/services/api/internal/testutil"
)

// TestPackGCSEmulator runs the streamed pack through the real GCS writer and
// reader (blob.GCS takes the streaming path). Skips without
// STORAGE_EMULATOR_HOST, e.g. http://localhost:4443.
func TestPackGCSEmulator(t *testing.T) {
	if os.Getenv("STORAGE_EMULATOR_HOST") == "" {
		t.Skip("STORAGE_EMULATOR_HOST not set")
	}
	ctx := context.Background()
	c, err := storage.NewClient(ctx, storage.WithJSONReads())
	if err != nil {
		t.Fatal(err)
	}
	name := fmt.Sprintf("wl-pack-%d", time.Now().UnixNano())
	if err := c.Bucket(name).Create(ctx, "wavelength-test", nil); err != nil {
		t.Fatal(err)
	}
	e := testutil.New()
	g := blob.GCS{Bucket: c.Bucket(name), Name: name}
	a := &Archive{Blob: g, Lister: GCSLister{Bucket: g.Bucket}, Now: e.Clock.Now}
	if a.streamer() == nil {
		t.Fatal("blob.GCS should stream")
	}
	putJobs(t, a, 100, "q")
	want, err := (&Archive{Blob: g, Lister: GCSLister{Bucket: g.Bucket}, Now: e.Clock.Now}).Recent(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if days, err := a.Pack(ctx, 1); err != nil || len(days) != 1 {
		t.Fatalf("pack %v %v", days, err)
	}
	p, err := a.readPack(ctx, days(e, 0))
	if err != nil || p == nil || len(p.Names) != 100 {
		t.Fatalf("read back %v %v", p != nil, err)
	}
	got, err := (&Archive{Blob: g, Lister: GCSLister{Bucket: g.Bucket}, Now: e.Clock.Now}).Recent(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	sameJobs(t, got, want)
}
