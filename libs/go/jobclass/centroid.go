package jobclass

import (
	_ "embed"
	"encoding/json"
	"math"
	"sync"
)

//go:embed field_centroids.json
var centroidJSON []byte

type centroidSet struct {
	Dim       int                  `json:"dim"`
	Margin    float64              `json:"margin"`
	Centroids map[string][]float64 `json:"centroids"`
}

var (
	centroidOnce sync.Once
	centroids    centroidSet
)

// fieldOrder fixes the tie-break so two runs name the same field.
var fieldOrder = []string{FieldSoftware, FieldData, FieldML, FieldSecurity, FieldInfra, FieldOtherEng, FieldNonTech}

// FieldFromVector places a job the title rules left undecided by the nearest
// field centroid (build_centroids.py), and only when the nearest beats the
// second nearest by the margin. v is the job's embedding, any length equal to
// the centroids' (384, bge-small); it need not be normalised.
func FieldFromVector(v []float64) (string, bool) {
	centroidOnce.Do(func() { _ = json.Unmarshal(centroidJSON, &centroids) })
	if len(v) == 0 || len(v) != centroids.Dim {
		return FieldUndecided, false
	}
	var norm float64
	for _, x := range v {
		norm += x * x
	}
	if norm == 0 {
		return FieldUndecided, false
	}
	norm = math.Sqrt(norm)
	best, second, bestF := -2.0, -2.0, ""
	for _, f := range fieldOrder {
		var dot float64
		for i, c := range centroids.Centroids[f] {
			dot += c * v[i]
		}
		dot /= norm
		if dot > best {
			best, second, bestF = dot, best, f
		} else if dot > second {
			second = dot
		}
	}
	if best-second < centroids.Margin {
		return FieldUndecided, false
	}
	return bestF, true
}
