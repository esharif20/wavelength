package payest

import (
	"strings"
	"testing"
)

func vec(x, y float64) []float64 { return []float64{x, y, 0.1} }

func TestKNNNeedsEnoughNeighboursInGroup(t *testing.T) {
	g := Group{Field: "software", Level: "grad", Region: "GB-London"}
	var pool []Point
	for i := 0; i < 7; i++ {
		pool = append(pool, Point{Vec: vec(1, 0.1*float64(i)), Group: g, Currency: "GBP", Annual: 30000 + 1000*float64(i)})
	}
	// Other groups and currencies never count.
	pool = append(pool, Point{Vec: vec(1, 0), Group: Group{Field: "software", Level: "senior", Region: "GB-London"}, Currency: "GBP", Annual: 120000})
	pool = append(pool, Point{Vec: vec(1, 0), Group: g, Currency: "USD", Annual: 150000})
	if _, ok := KNN(vec(1, 0), g, "GBP", pool); ok {
		t.Fatal("estimated from 7 neighbours")
	}
	pool = append(pool, Point{Vec: vec(1, 0.05), Group: g, Currency: "GBP", Annual: 33000})
	e, ok := KNN(vec(1, 0), g, "GBP", pool)
	if !ok || e.N != 8 || e.Method != "knn" || e.Currency != "GBP" {
		t.Fatalf("%+v %v", e, ok)
	}
	if e.Min < 30000 || e.Max > 36000 || e.Min > e.Point || e.Point > e.Max {
		t.Fatalf("interval %+v", e)
	}
}

func TestKNNDropsDistantNeighbours(t *testing.T) {
	g := Group{Field: "data", Region: "GB"}
	var pool []Point
	for i := 0; i < 10; i++ {
		pool = append(pool, Point{Vec: []float64{0, 1, 0}, Group: g, Currency: "GBP", Annual: 50000})
	}
	if _, ok := KNN([]float64{1, 0, 0}, g, "GBP", pool); ok {
		t.Fatal("orthogonal postings used")
	}
}

func TestWeightedPercentile(t *testing.T) {
	xs := []float64{10, 20, 30, 40, 50}
	ws := []float64{1, 1, 1, 1, 1}
	if wpct(xs, ws, 0.2) != 10 || wpct(xs, ws, 0.5) != 30 || wpct(xs, ws, 0.8) != 40 {
		t.Fatal(wpct(xs, ws, 0.2), wpct(xs, ws, 0.5), wpct(xs, ws, 0.8))
	}
	// A heavy weight pulls the median.
	if wpct(xs, []float64{1, 1, 1, 1, 10}, 0.5) != 50 {
		t.Fatal("weights ignored")
	}
}

func TestASHEUsesLowerPercentilesForGraduates(t *testing.T) {
	grad, ok := ASHE("software", "grad")
	if !ok {
		t.Fatal("no ASHE for software")
	}
	senior, _ := ASHE("software", "senior")
	if grad.Point >= senior.Point || grad.Max > senior.Point || grad.Currency != "GBP" || grad.Method != "ashe" {
		t.Fatalf("grad %+v senior %+v", grad, senior)
	}
	if !strings.Contains(grad.Source, "2134") || !strings.Contains(grad.Source, "Open Government Licence") {
		t.Fatalf("source %q", grad.Source)
	}
	// ONS 2025: 2134 p10 and p30 for full-time jobs.
	if grad.Min < 25000 || grad.Max > 50000 {
		t.Fatalf("%+v", grad)
	}
	if _, ok := ASHE("non_tech", ""); ok {
		t.Fatal("non_tech has no occupation")
	}
}

// Security's p80 is suppressed at 4 digits; the parent group fills in.
func TestASHEFallsBackToParentGroup(t *testing.T) {
	e, ok := ASHE("security", "senior")
	if !ok || strings.Contains(e.Source, "2135 ") {
		t.Fatalf("%+v %v", e, ok)
	}
}

func TestRegion(t *testing.T) {
	if Region("GB", "London") != "GB-London" || Region("GB", "Leeds") != "GB" || Region("US", "Seattle") != "US" || Region("", "x") != "" {
		t.Fatal("region")
	}
}
