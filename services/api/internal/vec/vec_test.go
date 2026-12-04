package vec

import (
	"math"
	"testing"
)

// DotsInto agrees with Dot on every row, serial or split across CPUs, and
// marks a row of the wrong size with miss.
func TestDotsIntoMatchesDot(t *testing.T) {
	for _, n := range []int{3, 20000} {
		rows := make([][]float64, n)
		q := make([]float64, Dim)
		for k := range q {
			q[k] = math.Sin(float64(k))
		}
		for i := range rows {
			rows[i] = make([]float64, Dim)
			for k := range rows[i] {
				rows[i][k] = math.Cos(float64(i*7 + k))
			}
		}
		rows[1] = rows[1][:10]
		out := make([]float64, n)
		DotsInto(out, rows, q, -2)
		for i, r := range rows {
			want := -2.0
			if len(r) == len(q) {
				want = Dot(r, q)
			}
			if math.Abs(out[i]-want) > 1e-9 {
				t.Fatalf("n %d row %d: %v, want %v", n, i, out[i], want)
			}
		}
	}
}
