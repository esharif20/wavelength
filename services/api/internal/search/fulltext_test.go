package search

import (
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"strings"
	"testing"

	"github.com/esharif20/wavelength/services/api/internal/testutil"
)

// JR-60: the uncut ad is kept by event id, outside the job object and the
// day pack; the stated requirements travel in both.
func TestFullTextKeptOutsidePacks(t *testing.T) {
	ctx := context.Background()
	raw := `{"event_id":"e1","kind":"job","title":"Graduate Engineer","lifecycle":"opened",
		"stated":[{"kind":"years","value":"0","essential":true,"quote":"No experience required."}],
		"full_text":"` + strings.Repeat("long ad ", 400) + `pay: 30000 GBP"}`
	j, ok, err := JobFromEvent([]byte(raw))
	if err != nil || !ok || len(j.Stated) != 1 || !strings.HasSuffix(j.FullText, "GBP") {
		t.Fatalf("decode: %v %v %+v", ok, err, j.Stated)
	}
	env := testutil.New()
	a := newArchive(env)
	if err := a.Put(ctx, j); err != nil {
		t.Fatal(err)
	}
	check := func() {
		for _, k := range env.Blob.Keys("jobs/vectors/") {
			b, _, _ := env.Blob.Get(ctx, k)
			zr, err := gzip.NewReader(bytes.NewReader(b))
			if err != nil {
				t.Fatal(err)
			}
			plain, _ := io.ReadAll(zr)
			if strings.Contains(string(plain), "long ad") {
				t.Fatalf("full text leaked into %s", k)
			}
		}
	}
	check()
	got, err := a.FullText(ctx, "e1")
	if err != nil || got != j.FullText {
		t.Fatalf("full text %d runes, err %v", len(got), err)
	}
	if none, err := a.FullText(ctx, "old"); none != "" || err != nil {
		t.Fatalf("pre-JR-60 job: %q %v", none, err)
	}
	if _, err := a.Pack(ctx, 1); err != nil {
		t.Fatal(err)
	}
	check()
	jobs, err := newArchive(env).Recent(ctx, 1)
	if err != nil || len(jobs) != 1 || len(jobs[0].Stated) != 1 || jobs[0].FullText != "" {
		t.Fatalf("recent: %v %+v", err, jobs)
	}
}
