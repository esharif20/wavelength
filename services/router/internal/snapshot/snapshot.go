// Package snapshot reads the subscription index written by the api service
// (index/meta.json plus one .f32/.ids.json pair per shard) and scans it.
//
// Copied from services/matcher/internal/snapshot. The plan forbids importing
// across service modules, so keep the two copies identical: the router's
// exact mode is the ground truth for the matchers, and both must compute the
// same float32 scores in the same order to agree at threshold boundaries.
package snapshot

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"math"
	"strconv"
)

// MetaPath is the object written last by the api, so a reader that sees a
// version also sees every shard file it names.
const MetaPath = "index/meta.json"

// ErrNotFound is returned by a Store when the object does not exist.
var ErrNotFound = errors.New("snapshot: object not found")

// Store reads objects from the snapshot bucket.
type Store interface {
	Get(ctx context.Context, name string) ([]byte, error)
}

// Meta is index/meta.json.
type Meta struct {
	Version     int64               `json:"version"`
	Dim         int                 `json:"dim"`
	EmbedModel  string              `json:"embed_model"`
	Shards      int                 `json:"shards"`
	Replication int                 `json:"replication"`
	Workers     []string            `json:"workers"`
	Placement   map[string][]string `json:"placement"`
	ShardFiles  map[string]string   `json:"shard_files"`
	CreatedAt   string              `json:"created_at"`
}

// Replicas returns the workers holding shard, primary first.
func (m *Meta) Replicas(shard int32) []string {
	return m.Placement[strconv.Itoa(int(shard))]
}

// Sub is one row of a shard's .ids.json.
type Sub struct {
	SubID     string  `json:"sub_id"`
	Threshold float64 `json:"threshold"`
	Rules     *Rules  `json:"rules,omitempty"`
	// Radar is "job" for a profile subscription, empty for research.
	Radar string `json:"radar,omitempty"`
}

// Shard is one shard's subscriptions, rows aligned with Vecs (n×Dim).
type Shard struct {
	ID   int32
	File string
	Dim  int
	Subs []Sub
	Vecs []float32
}

// Match is a subscription at or above its threshold.
type Match struct {
	SubID     string
	Score     float32
	Threshold float32
}

// Index is one loaded version: meta plus the shards this reader holds.
// It is immutable once built; reloads build a new Index.
type Index struct {
	Meta   Meta
	Shards map[int32]*Shard
}

// Empty is the index before any snapshot exists.
func Empty() *Index { return &Index{Shards: map[int32]*Shard{}} }

// Subscriptions counts rows across held shards.
func (ix *Index) Subscriptions() int {
	n := 0
	for _, s := range ix.Shards {
		n += len(s.Subs)
	}
	return n
}

// Load reads meta.json and every shard for which want returns true. Shards
// whose file path is unchanged from prev are reused, because a version bump
// writes only the changed shards under a new path.
func Load(ctx context.Context, st Store, prev *Index, want func(shard int32, replicas []string) bool) (*Index, error) {
	raw, err := st.Get(ctx, MetaPath)
	if errors.Is(err, ErrNotFound) {
		return Empty(), nil
	}
	if err != nil {
		return nil, fmt.Errorf("read meta: %w", err)
	}
	var m Meta
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("decode meta: %w", err)
	}
	ix := &Index{Meta: m, Shards: map[int32]*Shard{}}
	for id := int32(0); id < int32(m.Shards); id++ {
		if !want(id, m.Replicas(id)) {
			continue
		}
		file, ok := m.ShardFiles[strconv.Itoa(int(id))]
		if !ok {
			continue // shard with no subscriptions yet
		}
		if prev != nil {
			if old, ok := prev.Shards[id]; ok && old.File == file && old.Dim == m.Dim {
				ix.Shards[id] = old
				continue
			}
		}
		sh, err := LoadShard(ctx, st, id, file, m.Dim)
		if err != nil {
			return nil, err
		}
		ix.Shards[id] = sh
	}
	return ix, nil
}

// LoadShard reads <file>.f32 and <file>.ids.json.
func LoadShard(ctx context.Context, st Store, id int32, file string, dim int) (*Shard, error) {
	rawIDs, err := st.Get(ctx, file+".ids.json")
	if err != nil {
		return nil, fmt.Errorf("read %s.ids.json: %w", file, err)
	}
	var subs []Sub
	if err := json.Unmarshal(rawIDs, &subs); err != nil {
		return nil, fmt.Errorf("decode %s.ids.json: %w", file, err)
	}
	rawVecs, err := st.Get(ctx, file+".f32")
	if err != nil {
		return nil, fmt.Errorf("read %s.f32: %w", file, err)
	}
	if len(rawVecs) != len(subs)*dim*4 {
		return nil, fmt.Errorf("%s.f32: %d bytes, want %d rows × %d dims × 4", file, len(rawVecs), len(subs), dim)
	}
	vecs := make([]float32, len(subs)*dim)
	for i := range vecs {
		vecs[i] = math.Float32frombits(binary.LittleEndian.Uint32(rawVecs[i*4:]))
	}
	return &Shard{ID: id, File: file, Dim: dim, Subs: subs, Vecs: vecs}, nil
}

// Scan appends every subscription in s whose score is at or above its
// threshold and whose rules allow attrs. Every match, not top-k: a subscription's bar is absolute.
func (s *Shard) Scan(v []float32, attrs map[string]string, out []Match) []Match {
	if len(v) != s.Dim {
		return out
	}
	for i, sub := range s.Subs {
		if !sub.Allows(attrs) {
			continue // filtered before scoring: a rule or radar miss never costs a dot product
		}
		score := Dot(v, s.Vecs[i*s.Dim:(i+1)*s.Dim])
		if float64(score) >= sub.Threshold {
			out = append(out, Match{SubID: sub.SubID, Score: score, Threshold: float32(sub.Threshold)})
		}
	}
	return out
}

// Dot is the cosine of two unit vectors, accumulated in float32 in index
// order so every reader produces bit-identical scores.
func Dot(a, b []float32) float32 {
	var s float32
	for i := range a {
		s += a[i] * b[i]
	}
	return s
}

// ShardOf is fnv1a64(sub_id) % shards.
func ShardOf(subID string, shards int) int32 {
	h := fnv.New64a()
	h.Write([]byte(subID))
	return int32(h.Sum64() % uint64(shards))
}
