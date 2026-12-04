// Package vec holds the float32 little-endian file format and the small
// amount of vector maths the api needs. Maths is done in float64 and stored
// as float32.
package vec

import (
	"encoding/binary"
	"fmt"
	"math"
	"runtime"
	"sync"
)

// Dim is the bge-small-en-v1.5 embedding size.
const Dim = 384

// EncodeF32 writes row-major little-endian float32.
func EncodeF32(rows ...[]float64) []byte {
	n := 0
	for _, r := range rows {
		n += len(r)
	}
	out := make([]byte, 0, 4*n)
	for _, r := range rows {
		for _, x := range r {
			out = binary.LittleEndian.AppendUint32(out, math.Float32bits(float32(x)))
		}
	}
	return out
}

// DecodeF32 reads row-major little-endian float32 rows of width dim.
func DecodeF32(b []byte, dim int) ([][]float64, error) {
	if dim <= 0 || len(b)%(4*dim) != 0 {
		return nil, fmt.Errorf("f32 data of %d bytes is not a multiple of %d-d rows", len(b), dim)
	}
	n := len(b) / (4 * dim)
	rows := make([][]float64, n)
	for i := range rows {
		r := make([]float64, dim)
		for j := range r {
			r[j] = float64(math.Float32frombits(binary.LittleEndian.Uint32(b[4*(i*dim+j):])))
		}
		rows[i] = r
	}
	return rows, nil
}

func Dot(a, b []float64) float64 {
	var s float64
	for i := range a {
		s += a[i] * b[i]
	}
	return s
}

// dot4 is Dot with four running sums: one sum waits on each add before the
// next, so splitting it ran 22k 384-d products in 5 ms instead of 12.7
// (M1, 2026-12-04). The sums meet in a different order from Dot's, so a
// result can differ from Dot's in the last bit.
func dot4(a, b []float64) float64 {
	b = b[:len(a)]
	var s0, s1, s2, s3 float64
	i := 0
	for ; i+4 <= len(a); i += 4 {
		s0 += a[i] * b[i]
		s1 += a[i+1] * b[i+1]
		s2 += a[i+2] * b[i+2]
		s3 += a[i+3] * b[i+3]
	}
	for ; i < len(a); i++ {
		s0 += a[i] * b[i]
	}
	return (s0 + s1) + (s2 + s3)
}

// DotsInto sets out[i] to rows[i]·q, or to miss for a row not q's size.
// A long list is split across the CPUs: search takes one pass a query over
// every archive job.
func DotsInto(out []float64, rows [][]float64, q []float64, miss float64) {
	one := func(lo, hi int) {
		for i := lo; i < hi; i++ {
			if r := rows[i]; len(r) == len(q) && len(q) > 0 {
				out[i] = dot4(r, q)
			} else {
				out[i] = miss
			}
		}
	}
	parts := min(runtime.GOMAXPROCS(0), 4, len(rows)/4096)
	if parts < 2 {
		one(0, len(rows))
		return
	}
	var wg sync.WaitGroup
	size := (len(rows) + parts - 1) / parts
	for lo := 0; lo < len(rows); lo += size {
		wg.Add(1)
		go func(lo int) {
			defer wg.Done()
			one(lo, min(lo+size, len(rows)))
		}(lo)
	}
	wg.Wait()
}

func Norm(a []float64) float64 { return math.Sqrt(Dot(a, a)) }

// Normalize returns a/‖a‖ and ‖a‖. A zero vector is returned unchanged.
func Normalize(a []float64) ([]float64, float64) {
	n := Norm(a)
	out := make([]float64, len(a))
	if n == 0 {
		copy(out, a)
		return out, 0
	}
	for i, x := range a {
		out[i] = x / n
	}
	return out, n
}
