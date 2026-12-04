package jobclass

import "testing"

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
