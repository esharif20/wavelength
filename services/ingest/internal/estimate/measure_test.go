//go:build measure

package estimate

// Leave-one-out check of kNN estimates, by hand:
//
//	PAY_PACK=day.pack.json.gz go test -tags measure -run TestLeaveOneOut -v ./internal/estimate/

import (
	"compress/gzip"
	"encoding/json"
	"os"
	"sort"
	"testing"

	"github.com/esharif20/wavelength/libs/go/payest"
)

func TestLeaveOneOut(t *testing.T) {
	f, err := os.Open(os.Getenv("PAY_PACK"))
	if err != nil {
		t.Skip("PAY_PACK not set")
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	var p Pack
	if err := json.NewDecoder(gz).Decode(&p); err != nil {
		t.Fatal(err)
	}
	var pool []payest.Point
	for _, j := range p.Jobs {
		vec, _ := decodeVec(j.V)
		if a, cur, ok := payest.Annual(j.Pay); ok && len(vec) > 0 && j.Lifecycle != "closed" {
			pool = append(pool, payest.Point{ID: j.EventID, Vec: vec, Currency: cur, Annual: a,
				Group: payest.Group{Field: j.Attrs["field"], Level: j.Attrs["seniority"], Region: payest.Region(j.Attrs["country"], j.Location.City)}})
		}
	}
	in, n := map[string]int{}, map[string]int{}
	var errs []float64
	for i, q := range pool {
		rest := append(append([]payest.Point{}, pool[:i]...), pool[i+1:]...)
		e, ok := payest.KNN(q.Vec, q.Group, q.Currency, rest)
		if !ok {
			continue
		}
		n[e.Confidence]++
		if q.Annual >= e.Min && q.Annual <= e.Max {
			in[e.Confidence]++
		}
		d := (e.Point - q.Annual) / q.Annual
		if d < 0 {
			d = -d
		}
		errs = append(errs, d)
	}
	tot, totIn := 0, 0
	for c, k := range n {
		tot += k
		totIn += in[c]
		t.Logf("%s: %d estimates, actual inside the interval %d (%.0f%%)", c, k, in[c], 100*float64(in[c])/float64(k))
	}
	t.Logf("pool %d; estimated %d; inside %d (%.0f%%); median |point-actual|/actual %.0f%%", len(pool), tot, totIn, 100*float64(totIn)/float64(max(tot, 1)), 100*median(errs))
}

func median(xs []float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	sort.Float64s(xs)
	return xs[len(xs)/2]
}
