package core

import "testing"

// Only the first ReorderTop eligible positions move, by evidence; the
// ineligible ones keep their places, and ties keep their order.
func TestReorderByEvidence(t *testing.T) {
	type it struct {
		id int
		ok bool
		ev float64
	}
	var items []it
	for i := range ReorderTop + 10 {
		items = append(items, it{id: i, ok: i != 1, ev: float64(i % 7)})
	}
	ReorderByEvidence(items, func(x it) bool { return x.ok }, func(x it) float64 { return x.ev })
	if items[1].id != 1 {
		t.Fatalf("ineligible moved: %+v", items[1])
	}
	if items[0].ev != 6 || items[0].id != 6 {
		t.Fatalf("first %+v", items[0])
	}
	// Positions past the first ReorderTop eligible ones are untouched.
	for i := ReorderTop + 1; i < len(items); i++ {
		if items[i].id != i {
			t.Fatalf("position %d moved: %+v", i, items[i])
		}
	}
	if ev, b := Evidence(nil, nil, nil); ev != 0 || b != nil {
		t.Fatal("no bullets")
	}
}
