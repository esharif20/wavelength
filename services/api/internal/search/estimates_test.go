package search

import (
	"bytes"
	"compress/gzip"
	"context"
	"testing"

	"github.com/esharif20/wavelength/services/api/internal/testutil"
)

// The payest batch's file sets PayEstimate on jobs stating no pay; the pay
// sort uses it only with include_estimates, and it stays labelled.
func TestSearchPayEstimatesFromFile(t *testing.T) {
	ctx := context.Background()
	e := testutil.New()
	if _, err := e.Core.UploadCV(ctx, "alice", "\\begin{document}x\\end{document}"); err != nil {
		t.Fatal(err)
	}
	q := testutil.RandUnit(42)
	e.Embed.Vectors["engineer"] = q
	a := newArchive(e)
	f := func(x float64) *float64 { return &x }
	for _, j := range []Job{
		{EventID: "est", Title: "Graduate Engineer", Vector: testutil.Toward(q, 0.95, 5)},
		{EventID: "stated", Title: "Graduate Engineer", Vector: testutil.Toward(q, 0.85, 7), Pay: &Pay{Min: f(30000), Max: f(35000), Currency: "GBP", Period: "year"}},
	} {
		if err := a.Put(ctx, j); err != nil {
			t.Fatal(err)
		}
	}
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	// "stated" has an estimate too: stated pay always wins.
	gz.Write([]byte(`{"estimates":{"est":{"min":45000,"max":55000,"currency":"GBP","period":"year","source":"knn","n":12,"confidence":"medium"},"stated":{"min":90000,"max":99000,"currency":"GBP","period":"year"}}}`))
	gz.Close()
	if err := a.Blob.Put(ctx, EstimatesKey, buf.Bytes()); err != nil {
		t.Fatal(err)
	}
	s := &Service{Profiles: &Profiles{Store: e.Store, Blob: e.Blob, Concepts: testutil.Concepts()}, Archive: a, Embed: e.Embed, Concepts: testutil.Concepts()}
	order := func(inc bool) ([]string, []Result) {
		res, err := s.Search(ctx, "alice", Query{Text: "engineer", All: true, Sort: SortPay, IncludeEstimates: inc})
		if err != nil {
			t.Fatal(err)
		}
		var o []string
		for _, r := range res.Results {
			o = append(o, r.EventID)
		}
		return o, res.Results
	}
	o, rs := order(false)
	if len(o) != 2 || o[0] != "stated" || o[1] != "est" {
		t.Fatalf("stated only: %v", o)
	}
	if p := rs[1].Pay; p == nil || p.Layer != "estimated" || p.N != 12 || p.Source != "knn" {
		t.Fatalf("estimate on hit %+v", p)
	}
	if *rs[0].Pay.Max != 35000 || rs[0].Pay.Layer == "estimated" {
		t.Fatalf("stated pay replaced: %+v", rs[0].Pay)
	}
	if o, _ := order(true); o[0] != "est" || o[1] != "stated" {
		t.Fatalf("include estimates: %v", o)
	}
}

// No file, or a broken one, means no estimates, never a failed search.
func TestEstimatesMissingOrBroken(t *testing.T) {
	ctx := context.Background()
	a := newArchive(testutil.New())
	if m := a.estimatesFor(ctx); m != nil {
		t.Fatal(m)
	}
	if _, err := decodeEstimates([]byte("{")); err == nil {
		t.Fatal("broken file decoded")
	}
}
