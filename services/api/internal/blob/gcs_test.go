package blob

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"cloud.google.com/go/storage"
)

// TestGCSEmulator runs the GCS store against fake-gcs-server. It skips unless
// STORAGE_EMULATOR_HOST is set, e.g. STORAGE_EMULATOR_HOST=http://localhost:4443.
func TestGCSEmulator(t *testing.T) {
	if os.Getenv("STORAGE_EMULATOR_HOST") == "" {
		t.Skip("STORAGE_EMULATOR_HOST not set")
	}
	ctx := context.Background()
	c, err := storage.NewClient(ctx, storage.WithJSONReads())
	if err != nil {
		t.Fatal(err)
	}
	name := fmt.Sprintf("wl-test-%d", time.Now().UnixNano())
	if err := c.Bucket(name).Create(ctx, "wavelength-test", nil); err != nil {
		t.Fatal(err)
	}
	g := GCS{Bucket: c.Bucket(name), Name: name}
	if _, _, err := g.Get(ctx, "index/meta.json"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing object: %v", err)
	}
	if err := g.PutIfGeneration(ctx, "index/meta.json", []byte("v1"), 0); err != nil {
		t.Fatal(err)
	}
	if err := g.PutIfGeneration(ctx, "index/meta.json", []byte("v1 again"), 0); !errors.Is(err, ErrPrecondition) {
		t.Fatalf("create over existing: %v", err)
	}
	b, gen, err := g.Get(ctx, "index/meta.json")
	if err != nil || string(b) != "v1" || gen == 0 {
		t.Fatalf("get %q %d %v", b, gen, err)
	}
	if err := g.PutIfGeneration(ctx, "index/meta.json", []byte("v2"), gen+12345); !errors.Is(err, ErrPrecondition) {
		t.Fatalf("stale generation: %v", err)
	}
	if err := g.PutIfGeneration(ctx, "index/meta.json", []byte("v2"), gen); err != nil {
		t.Fatal(err)
	}
	if err := g.Put(ctx, "subs/a/base.f32", []byte{1, 2}); err != nil {
		t.Fatal(err)
	}
	if err := g.Delete(ctx, "subs/a/base.f32"); err != nil {
		t.Fatal(err)
	}
	if err := g.Delete(ctx, "subs/a/base.f32"); err != nil {
		t.Fatalf("delete missing: %v", err)
	}
	if g.URI("k") != "gs://"+name+"/k" {
		t.Fatal(g.URI("k"))
	}
}
