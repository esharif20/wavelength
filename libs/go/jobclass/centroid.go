package jobclass

import (
	_ "embed"
	"encoding/json"
	"math"
	"sort"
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

// FieldsNear is every field whose centroid is within the margin of v's
// nearest, nearest first: the fields v cannot be told apart from. Nil when
// v does not fit the centroids. A narrow phrase ("robotics": other
// engineering and ml) names few; a domain ("fintech") names most.
func FieldsNear(v []float64) []string {
	centroidOnce.Do(func() { _ = json.Unmarshal(centroidJSON, &centroids) })
	if len(v) == 0 || len(v) != centroids.Dim {
		return nil
	}
	nv := vecNorm(v)
	if nv == 0 {
		return nil
	}
	sims := make(map[string]float64, len(fieldOrder))
	best := math.Inf(-1)
	for _, f := range fieldOrder {
		var dot float64
		for i, c := range centroids.Centroids[f] {
			dot += c * v[i]
		}
		sims[f] = dot / nv
		best = math.Max(best, sims[f])
	}
	var out []string
	for _, f := range fieldOrder {
		if sims[f] >= best-centroids.Margin {
			out = append(out, f)
		}
	}
	sort.SliceStable(out, func(a, b int) bool { return sims[out[a]] > sims[out[b]] })
	return out
}

func vecNorm(v []float64) float64 {
	var n float64
	for _, x := range v {
		n += x * x
	}
	return math.Sqrt(n)
}
