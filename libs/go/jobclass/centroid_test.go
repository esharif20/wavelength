package jobclass

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestFieldFromVector(t *testing.T) {
	if _, ok := FieldFromVector(nil); ok {
		t.Error("an empty vector decides nothing")
	}
	if _, ok := FieldFromVector(make([]float64, 384)); ok {
		t.Error("a zero vector decides nothing")
	}
	// A field's own centroid is its nearest field, and by more than the margin for the well-separated ones.
	hit := 0
	for _, f := range fieldOrder {
		got, ok := FieldFromVector(centroids.Centroids[f])
		if ok && got != f {
			t.Errorf("centroid of %s read as %s", f, got)
		}
		if ok {
			hit++
		}
	}
	if hit < 4 {
		t.Errorf("only %d of 7 centroids clear the margin", hit)
	}
}

// A narrow phrase names few fields, a domain most: "robotics" stays off a
// software QA job, "fintech" does not.
func TestFieldsNear(t *testing.T) {
	b, err := os.ReadFile("testdata/phrases.json")
	if err != nil {
		t.Fatal(err)
	}
	var f struct{ Phrases map[string][]float64 }
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	got := func(p string) string { return strings.Join(FieldsNear(f.Phrases[p]), " ") }
	if g := got("robotics"); g != "other_engineering ml" {
		t.Errorf("robotics: %s", g)
	}
	if g := got("developer tools"); g != "software infra" {
		t.Errorf("developer tools: %s", g)
	}
	if g := got("fintech"); !strings.Contains(g, FieldSoftware) {
		t.Errorf("fintech: %s", g)
	}
	if FieldsNear(nil) != nil {
		t.Error("no vector named fields")
	}
}
