package search

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"testing"
	"time"
)

func writePacks(t *testing.T, ctx context.Context, a *Archive) {
	t.Helper()
	start := time.Now()
	days, err := a.Pack(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("packed %v in %s", days, time.Since(start).Round(time.Millisecond))
}

func writePackForTest(t *testing.T, a *Archive, p *pack) {
	t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	json.NewEncoder(zw).Encode(p)
	zw.Close()
	if err := a.Blob.Put(context.Background(), packName(p.Day), buf.Bytes()); err != nil {
		t.Fatal(err)
	}
}
