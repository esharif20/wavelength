// Package index writes the subscription index snapshot that the router and
// matchers read from GCS: hash shards, rendezvous placement, per-shard vector
// files, and meta.json written last.
package index

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"slices"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/blob"
	"github.com/esharif20/wavelength/services/api/internal/store"
	"github.com/esharif20/wavelength/services/api/internal/vec"
)

const (
	DefaultShards = 12
	Replication   = 2
	EmbedModel    = "bge-small-en-v1.5"
	MetaKey       = "index/meta.json"
)

var DefaultWorkers = []string{"matcher-0", "matcher-1", "matcher-2"}

func fnv1a64(s string) uint64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte(s))
	return h.Sum64()
}

// ShardOf is fnv1a64(sub_id) % shards. A subscription never changes shard,
// so a PATCH rewrites exactly one shard file.
func ShardOf(subID string, shards int) int {
	return int(fnv1a64(subID) % uint64(shards))
}

// Placement assigns each shard rf workers by rendezvous hashing with bounded
// load. Every (shard, worker) pair has the weight fnv1a64("shard:worker");
// pairs are taken heaviest first while the shard needs a replica and the
// worker holds fewer than ceil(shards*rf/workers). Plain rendezvous put
// 10/10/4 replicas on three matchers for 12 shards; the cap gives 8/8/8, and
// because the order is still the rendezvous weights, a worker joining or
// leaving moves a bounded number of replicas. Within a shard, workers are
// listed heaviest first.
func Placement(shards int, workers []string, rf int) map[string][]string {
	if rf > len(workers) {
		rf = len(workers)
	}
	type pair struct {
		s int
		w string
		h uint64
	}
	pairs := make([]pair, 0, shards*len(workers))
	for s := 0; s < shards; s++ {
		for _, w := range workers {
			pairs = append(pairs, pair{s, w, weight(s, w)})
		}
	}
	sort.Slice(pairs, func(i, j int) bool {
		if pairs[i].h != pairs[j].h {
			return pairs[i].h > pairs[j].h
		}
		if pairs[i].s != pairs[j].s {
			return pairs[i].s < pairs[j].s
		}
		return pairs[i].w < pairs[j].w
	})
	limit := 0
	if len(workers) > 0 {
		limit = (shards*rf + len(workers) - 1) / len(workers)
	}
	load := make(map[string]int, len(workers))
	got := make([][]string, shards)
	for _, p := range pairs {
		if len(got[p.s]) < rf && load[p.w] < limit {
			got[p.s] = append(got[p.s], p.w)
			load[p.w]++
		}
	}
	// A shard can be left short when the only workers with room already
	// hold it. Swap: a worker w the shard lacks gives one of its replicas
	// (on a shard that lacks the roomy worker r) to r, and w takes this
	// shard instead. Loads stay within the cap.
	for s := 0; s < shards; s++ {
		for len(got[s]) < rf && repair(s, got, load, workers, limit) {
		}
	}
	out := make(map[string][]string, shards)
	for s := 0; s < shards; s++ {
		ws := got[s]
		if ws == nil {
			ws = []string{}
		}
		sort.SliceStable(ws, func(i, j int) bool { return weight(s, ws[i]) > weight(s, ws[j]) })
		out[strconv.Itoa(s)] = ws
	}
	return out
}

func repair(s int, got [][]string, load map[string]int, workers []string, limit int) bool {
	for _, r := range workers {
		if load[r] >= limit {
			continue
		}
		if !slices.Contains(got[s], r) {
			got[s] = append(got[s], r)
			load[r]++
			return true
		}
		for _, w := range rank(s, workers) {
			if slices.Contains(got[s], w) {
				continue
			}
			for s2 := range got {
				if i := slices.Index(got[s2], w); s2 != s && i >= 0 && !slices.Contains(got[s2], r) {
					got[s2][i] = r
					got[s] = append(got[s], w)
					load[r]++
					return true
				}
			}
		}
	}
	return false
}

func weight(s int, w string) uint64 { return fnv1a64(fmt.Sprintf("%d:%s", s, w)) }

// rank orders workers for shard s by rendezvous weight, highest first.
func rank(s int, workers []string) []string {
	ws := append([]string(nil), workers...)
	sort.SliceStable(ws, func(i, j int) bool {
		hi, hj := weight(s, ws[i]), weight(s, ws[j])
		if hi != hj {
			return hi > hj
		}
		return ws[i] < ws[j]
	})
	return ws
}

// Meta is index/meta.json.
type Meta struct {
	Version     int                 `json:"version"`
	Dim         int                 `json:"dim"`
	EmbedModel  string              `json:"embed_model"`
	Shards      int                 `json:"shards"`
	Replication int                 `json:"replication"`
	Workers     []string            `json:"workers"`
	Placement   map[string][]string `json:"placement"`
	ShardFiles  map[string]string   `json:"shard_files"`
	CreatedAt   string              `json:"created_at"`
}

// Entry is one subscription row: ids.json carries sub_id and threshold, the
// .f32 file carries the unit-normalised steered vector in the same row order.
type Entry struct {
	SubID     string    `json:"sub_id"`
	Threshold float64   `json:"threshold"`
	Vec       []float64 `json:"-"`
	// Rules are the matcher's hard filters for job Events; nil never filters.
	Rules *store.Rules `json:"rules,omitempty"`
	// Radar is "job" for a profile subscription (job Events only); empty
	// is research (papers only). The matcher drops cross-radar Events.
	Radar string `json:"radar,omitempty"`
}

// Change is a batch of upserts and deletes applied as one version bump.
type Change struct {
	Upserts []Entry
	Deletes []string
}

type Writer struct {
	Blob    blob.Store
	Shards  int
	Workers []string
	// Drop, if set, removes rows from any shard being rewritten (used to
	// expire sandbox subscriptions without a sweeper).
	Drop func(subID string) bool
	Now  func() time.Time

	mu sync.Mutex
}

// ReadMeta returns the current meta and its generation; ErrNotFound if the
// index was never written.
func (w *Writer) ReadMeta(ctx context.Context) (Meta, int64, error) {
	b, gen, err := w.Blob.Get(ctx, MetaKey)
	if err != nil {
		return Meta{}, 0, err
	}
	var m Meta
	if err := json.Unmarshal(b, &m); err != nil {
		return Meta{}, 0, fmt.Errorf("meta.json: %w", err)
	}
	return m, gen, nil
}

// ReadShard reads the rows of one shard file base path ("" means empty).
func ReadShard(ctx context.Context, st blob.Store, file string) ([]Entry, error) {
	if file == "" {
		return nil, nil
	}
	ids, _, err := st.Get(ctx, file+".ids.json")
	if err != nil {
		return nil, fmt.Errorf("%s.ids.json: %w", file, err)
	}
	var es []Entry
	if err := json.Unmarshal(ids, &es); err != nil {
		return nil, err
	}
	raw, _, err := st.Get(ctx, file+".f32")
	if err != nil {
		return nil, fmt.Errorf("%s.f32: %w", file, err)
	}
	rows, err := vec.DecodeF32(raw, vec.Dim)
	if err != nil {
		return nil, err
	}
	if len(rows) != len(es) {
		return nil, fmt.Errorf("%s: %d ids but %d vectors", file, len(es), len(rows))
	}
	for i := range es {
		es[i].Vec = rows[i]
	}
	return es, nil
}

// Init writes v1 with every shard empty if no index exists yet, so readers
// always find a complete meta.json.
func (w *Writer) Init(ctx context.Context) (int, error) {
	m, _, err := w.ReadMeta(ctx)
	if err == nil {
		return m.Version, nil
	}
	if !errors.Is(err, blob.ErrNotFound) {
		return 0, err
	}
	return w.Apply(ctx, Change{})
}

// Apply writes the changed shards under index/v{N+1}-{rand}/ and then meta.json with
// a generation precondition. Shard files are new paths, so a reader holding
// vN never sees a half-written file, and meta.json last means a reader that
// sees v(N+1) can load every file it names.
func (w *Writer) Apply(ctx context.Context, ch Change) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for attempt := 0; attempt < 5; attempt++ {
		v, err := w.apply(ctx, ch)
		if errors.Is(err, blob.ErrPrecondition) {
			continue // another writer bumped the version; rebuild on top of it
		}
		return v, err
	}
	return 0, fmt.Errorf("index: meta.json kept changing: %w", blob.ErrPrecondition)
}

func (w *Writer) apply(ctx context.Context, ch Change) (int, error) {
	shards := w.Shards
	if shards == 0 {
		shards = DefaultShards
	}
	workers := w.Workers
	if len(workers) == 0 {
		workers = DefaultWorkers
	}
	now := time.Now
	if w.Now != nil {
		now = w.Now
	}

	m, gen, err := w.ReadMeta(ctx)
	affected := map[int]bool{}
	switch {
	case errors.Is(err, blob.ErrNotFound):
		m = Meta{ShardFiles: map[string]string{}}
		gen = 0
		for s := 0; s < shards; s++ {
			affected[s] = true
		}
	case err != nil:
		return 0, err
	case m.Shards != shards:
		return 0, fmt.Errorf("index has %d shards, writer configured for %d", m.Shards, shards)
	}

	upserts := map[int][]Entry{}
	for _, e := range ch.Upserts {
		if len(e.Vec) != vec.Dim {
			return 0, fmt.Errorf("sub %s: vector has %d dims, want %d", e.SubID, len(e.Vec), vec.Dim)
		}
		s := ShardOf(e.SubID, shards)
		upserts[s] = append(upserts[s], e)
		affected[s] = true
	}
	deletes := map[string]bool{}
	for _, id := range ch.Deletes {
		deletes[id] = true
		affected[ShardOf(id, shards)] = true
	}

	next := m.Version + 1
	// A fresh directory per attempt: a writer that lost the meta.json race,
	// or crashed before it, can never overwrite files a published meta names.
	dir := fmt.Sprintf("index/v%d-%s", next, randHex(4))
	files := map[string]string{}
	for k, v := range m.ShardFiles {
		files[k] = v
	}
	for s := range affected {
		key := strconv.Itoa(s)
		rows, err := ReadShard(ctx, w.Blob, m.ShardFiles[key])
		if err != nil {
			return 0, err
		}
		pos := map[string]int{}
		kept := rows[:0]
		for _, r := range rows {
			if deletes[r.SubID] || (w.Drop != nil && w.Drop(r.SubID)) {
				continue
			}
			pos[r.SubID] = len(kept)
			kept = append(kept, r)
		}
		for _, u := range upserts[s] {
			if i, ok := pos[u.SubID]; ok {
				kept[i] = u
			} else {
				pos[u.SubID] = len(kept)
				kept = append(kept, u)
			}
		}
		file := fmt.Sprintf("%s/shard-%d", dir, s)
		if err := writeShard(ctx, w.Blob, file, kept); err != nil {
			return 0, err
		}
		files[key] = file
	}

	m = Meta{
		Version:     next,
		Dim:         vec.Dim,
		EmbedModel:  EmbedModel,
		Shards:      shards,
		Replication: Replication,
		Workers:     workers,
		Placement:   Placement(shards, workers, Replication),
		ShardFiles:  files,
		CreatedAt:   now().UTC().Format(time.RFC3339),
	}
	b, err := json.Marshal(m)
	if err != nil {
		return 0, err
	}
	if err := w.Blob.PutIfGeneration(ctx, MetaKey, b, gen); err != nil {
		return 0, err
	}
	return next, nil
}

func writeShard(ctx context.Context, st blob.Store, file string, rows []Entry) error {
	vs := make([][]float64, len(rows))
	ids := make([]Entry, len(rows))
	for i, r := range rows {
		vs[i] = r.Vec
		ids[i] = Entry{SubID: r.SubID, Threshold: r.Threshold, Rules: r.Rules, Radar: r.Radar}
	}
	idb, err := json.Marshal(ids)
	if err != nil {
		return err
	}
	if err := st.Put(ctx, file+".f32", vec.EncodeF32(vs...)); err != nil {
		return err
	}
	return st.Put(ctx, file+".ids.json", idb)
}

func randHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
