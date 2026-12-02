// Package vec holds the float32 little-endian file format and the small
// amount of vector maths the api needs. Maths is done in float64 and stored
// as float32.
package vec

import (
	"encoding/binary"
	"fmt"
	"math"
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
