package snapshot

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
)

// PartitionsPath is the Lab-only semantic partitioning written by the ml
// lane's tooling for the nearest-k and bounded modes.
const PartitionsPath = "index/partitions.json"

// Partitions is index/partitions.json, resolved against one Index.
type Partitions struct {
	Version      int64               `json:"version"`
	P            int                 `json:"P"`
	Centroids    [][]float32         `json:"centroids"`
	RadiiRad     []float64           `json:"radii_rad"`
	MinThreshold []float64           `json:"min_threshold"`
	Members      map[string][]string `json:"members"`

	// Rows[p] are the index rows of partition p's members that exist in
	// the Index it was resolved against.
	Rows [][]Row `json:"-"`
}

// Row addresses one subscription inside an Index.
type Row struct {
	Shard *Shard
	I     int
}

// LoadPartitions reads partitions.json and resolves members to rows of ix.
// Members missing from ix (deleted since partitioning) are skipped.
func LoadPartitions(ctx context.Context, st Store, ix *Index) (*Partitions, error) {
	raw, err := st.Get(ctx, PartitionsPath)
	if err != nil {
		return nil, fmt.Errorf("read partitions: %w", err)
	}
	var p Partitions
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, fmt.Errorf("decode partitions: %w", err)
	}
	if len(p.Centroids) != p.P || len(p.RadiiRad) != p.P || len(p.MinThreshold) != p.P {
		return nil, fmt.Errorf("partitions: P=%d but %d centroids, %d radii, %d min thresholds",
			p.P, len(p.Centroids), len(p.RadiiRad), len(p.MinThreshold))
	}
	for i, c := range p.Centroids {
		if len(c) != ix.Meta.Dim && ix.Meta.Dim != 0 {
			return nil, fmt.Errorf("partitions: centroid %d has %d dims, index has %d", i, len(c), ix.Meta.Dim)
		}
		normalize(c)
	}
	where := map[string]Row{}
	for _, sh := range ix.Shards {
		for i, s := range sh.Subs {
			where[s.SubID] = Row{Shard: sh, I: i}
		}
	}
	p.Rows = make([][]Row, p.P)
	for i := range p.P {
		for _, id := range p.Members[strconv.Itoa(i)] {
			if r, ok := where[id]; ok {
				p.Rows[i] = append(p.Rows[i], r)
			}
		}
	}
	return &p, nil
}

// ScanRows appends every row in rows at or above its threshold, with the
// same arithmetic as Shard.Scan.
func ScanRows(v []float32, attrs map[string]string, rows []Row, out []Match) []Match {
	for _, r := range rows {
		d := r.Shard.Dim
		if len(v) != d {
			continue
		}
		sub := r.Shard.Subs[r.I]
		if !sub.Rules.Allows(attrs) {
			continue
		}
		score := Dot(v, r.Shard.Vecs[r.I*d:(r.I+1)*d])
		if float64(score) >= sub.Threshold {
			out = append(out, Match{SubID: sub.SubID, Score: score, Threshold: float32(sub.Threshold)})
		}
	}
	return out
}

// CanSkip is the lossless bound from .tsf/research/pruning-check.md: no
// member of partition p can reach its threshold when the event is more than
// radius + arccos(min threshold) from the centroid.
func (p *Partitions) CanSkip(i int, v []float32) bool {
	a := math.Acos(clamp(float64(Dot(v, p.Centroids[i]))))
	return math.Cos(math.Max(0, a-p.RadiiRad[i])) < p.MinThreshold[i]
}

func clamp(x float64) float64 { return math.Max(-1, math.Min(1, x)) }

func normalize(v []float32) {
	var n float64
	for _, x := range v {
		n += float64(x) * float64(x)
	}
	if n == 0 {
		return
	}
	s := float32(1 / math.Sqrt(n))
	for i := range v {
		v[i] *= s
	}
}
