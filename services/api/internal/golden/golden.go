package golden

import (
	"encoding/json"
	"math"
)

// Close reports whether two JSON documents are equal, with numbers equal within tol. Golden files are written on
// one machine and checked on another: arm64 fuses multiply-adds where amd64 does not, so the last bits of a float can
// differ while the result is the same.
func Close(a, b []byte, tol float64) bool {
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return false
	}
	return closeValue(x, y, tol)
}

func closeValue(x, y any, tol float64) bool {
	switch a := x.(type) {
	case float64:
		b, ok := y.(float64)
		return ok && math.Abs(a-b) <= tol*math.Max(1, math.Max(math.Abs(a), math.Abs(b)))
	case []any:
		b, ok := y.([]any)
		if !ok || len(a) != len(b) {
			return false
		}
		for i := range a {
			if !closeValue(a[i], b[i], tol) {
				return false
			}
		}
		return true
	case map[string]any:
		b, ok := y.(map[string]any)
		if !ok || len(a) != len(b) {
			return false
		}
		for k, v := range a {
			w, ok := b[k]
			if !ok || !closeValue(v, w, tol) {
				return false
			}
		}
		return true
	default:
		return x == y
	}
}
