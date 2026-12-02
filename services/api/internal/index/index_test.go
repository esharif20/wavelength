package index

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/esharif20/wavelength/services/api/internal/blob"
	"github.com/esharif20/wavelength/services/api/internal/vec"
)

func unit(i int) []float64 {
	v := make([]float64, vec.Dim)
	v[i%vec.Dim] = 1
	return v
}

func TestShardOfMatchesFNV1a(t *testing.T) {
	// FNV-1a 64 of "" is the offset basis 0xcbf29ce484222325; of "a" is 0xaf63dc4c8601ec8c.
	if fnv1a64("") != 0xcbf29ce484222325 || fnv1a64("a") != 0xaf63dc4c8601ec8c {
		t.Fatal("fnv1a64 is not FNV-1a 64")
	}
	if ShardOf("a", 12) != int(uint64(0xaf63dc4c8601ec8c)%12) {
		t.Fatal("ShardOf")
	}
}

// JR-16: plain rendezvous gave 10/10/4 for 12 shards x 2 replicas on three
// matchers; bounded load gives 8/8/8.
func TestPlacementBoundedLoad(t *testing.T) {
	p := Placement(12, DefaultWorkers, 2)
	load := map[string]int{}
	for s := 0; s < 12; s++ {
		ws := p[fmt.Sprint(s)]
		if len(ws) != 2 || ws[0] == ws[1] {
			t.Fatalf("shard %d placed on %v", s, ws)
		}
		if weight(s, ws[0]) < weight(s, ws[1]) {
			t.Fatalf("shard %d: replicas not heaviest first", s)
		}
		load[ws[0]]++
		load[ws[1]]++
	}
	want := map[string]int{"matcher-0": 8, "matcher-1": 8, "matcher-2": 8}
	if !reflect.DeepEqual(load, want) {
		t.Fatalf("load %v, want %v", load, want)
	}
}

// Adding a 4th worker moves at most ceil(S*R/W) replicas (W = 3 before).
func TestPlacementAddWorkerMovesBounded(t *testing.T) {
	before := Placement(12, DefaultWorkers, 2)
	after := Placement(12, append(append([]string{}, DefaultWorkers...), "matcher-3"), 2)
	moved := 0
	for k, ws := range before {
		for _, w := range ws {
			if !contains(after[k], w) {
				moved++
			}
		}
	}
	if limit := (12*2 + 2) / 3; moved > limit {
		t.Fatalf("moved %d replicas, limit %d", moved, limit)
	}
}

// Every shard gets rf distinct workers and no worker exceeds the cap, across
// shard counts, worker counts and replication factors.
func TestPlacementInvariants(t *testing.T) {
	for shards := 1; shards <= 64; shards++ {
		for nw := 1; nw <= 6; nw++ {
			var ws []string
			for i := 0; i < nw; i++ {
				ws = append(ws, fmt.Sprintf("matcher-%d", i))
			}
			for rf := 1; rf <= 3; rf++ {
				eff := min(rf, nw)
				limit := (shards*eff + nw - 1) / nw
				p := Placement(shards, ws, rf)
				load := map[string]int{}
				for s := 0; s < shards; s++ {
					got := p[fmt.Sprint(s)]
					if len(got) != eff {
						t.Fatalf("S=%d W=%d R=%d shard %d: %v", shards, nw, rf, s, got)
					}
					seen := map[string]bool{}
					for _, w := range got {
						if seen[w] {
							t.Fatalf("S=%d W=%d R=%d shard %d: duplicate %s", shards, nw, rf, s, w)
						}
						seen[w] = true
						load[w]++
					}
				}
				for w, n := range load {
					if n > limit {
						t.Fatalf("S=%d W=%d R=%d: %s holds %d > %d", shards, nw, rf, w, n, limit)
					}
				}
			}
		}
	}
}

func contains(xs []string, x string) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}

func readAll(t *testing.T, st blob.Store) (Meta, map[string]Entry) {
	t.Helper()
	w := &Writer{Blob: st}
	m, _, err := w.ReadMeta(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]Entry{}
	for s := 0; s < m.Shards; s++ {
		rows, err := ReadShard(context.Background(), st, m.ShardFiles[fmt.Sprint(s)])
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range rows {
			if ShardOf(r.SubID, m.Shards) != s {
				t.Fatalf("%s in shard %d", r.SubID, s)
			}
			out[r.SubID] = r
		}
	}
	return m, out
}

func TestApplyBumpsVersionAndRewritesOnlyChangedShards(t *testing.T) {
	ctx := context.Background()
	st := blob.NewMem()
	w := &Writer{Blob: st}
	if v, err := w.Init(ctx); err != nil || v != 1 {
		t.Fatalf("init v%d %v", v, err)
	}
	m, all := readAll(t, st)
	if len(all) != 0 || len(m.ShardFiles) != 12 || m.Dim != 384 || m.Replication != 2 {
		t.Fatalf("v1 meta %+v", m)
	}

	v, err := w.Apply(ctx, Change{Upserts: []Entry{{SubID: "s1", Threshold: 0.6, Vec: unit(1)}, {SubID: "s2", Threshold: 0.7, Vec: unit(2)}}})
	if err != nil || v != 2 {
		t.Fatalf("apply v%d %v", v, err)
	}
	m2, all := readAll(t, st)
	if len(all) != 2 || all["s2"].Threshold != 0.7 || all["s1"].Vec[1] != 1 {
		t.Fatalf("entries %+v", all)
	}
	changed := 0
	for k, f := range m2.ShardFiles {
		if f != m.ShardFiles[k] {
			changed++
			if !strings.HasPrefix(f, "index/v2-") || !strings.HasSuffix(f, "/shard-"+k) {
				t.Fatalf("changed shard path %s", f)
			}
		}
	}
	want := 2
	if ShardOf("s1", 12) == ShardOf("s2", 12) {
		want = 1
	}
	if changed != want {
		t.Fatalf("%d shard files changed, want %d", changed, want)
	}

	// Upsert replaces in place; delete removes.
	if _, err := w.Apply(ctx, Change{Upserts: []Entry{{SubID: "s1", Threshold: 0.5, Vec: unit(3)}}, Deletes: []string{"s2"}}); err != nil {
		t.Fatal(err)
	}
	m3, all := readAll(t, st)
	if m3.Version != 3 || len(all) != 1 || all["s1"].Threshold != 0.5 || all["s1"].Vec[3] != 1 {
		t.Fatalf("v%d entries %+v", m3.Version, all)
	}
}

func TestApplyDropsExpiredRows(t *testing.T) {
	ctx := context.Background()
	st := blob.NewMem()
	w := &Writer{Blob: st}
	_, _ = w.Apply(ctx, Change{Upserts: []Entry{{SubID: "old", Vec: unit(1)}}})
	w.Drop = func(id string) bool { return id == "old" }
	// Touch the same shard so it is rewritten.
	other := ""
	for i := 0; ; i++ {
		other = fmt.Sprint("x", i)
		if ShardOf(other, 12) == ShardOf("old", 12) {
			break
		}
	}
	_, _ = w.Apply(ctx, Change{Upserts: []Entry{{SubID: other, Vec: unit(2)}}})
	if _, all := readAll(t, st); len(all) != 1 {
		t.Fatalf("expired row kept: %v", all)
	}
}

// metaRacer bumps meta.json between the writer's read and its write once, the
// way a second api instance would.
type metaRacer struct {
	*blob.Mem
	once sync.Once
}

func (r *metaRacer) PutIfGeneration(ctx context.Context, key string, data []byte, gen int64) error {
	r.once.Do(func() {
		b, _, _ := r.Mem.Get(ctx, key)
		var m Meta
		_ = json.Unmarshal(b, &m)
		m.Version++
		nb, _ := json.Marshal(m)
		_ = r.Mem.Put(ctx, key, nb)
	})
	return r.Mem.PutIfGeneration(ctx, key, data, gen)
}

func TestApplyRetriesOnConcurrentBump(t *testing.T) {
	ctx := context.Background()
	st := &metaRacer{Mem: blob.NewMem()}
	w := &Writer{Blob: st.Mem}
	_, _ = w.Init(ctx) // v1, written without the racer
	w.Blob = st
	v, err := w.Apply(ctx, Change{Upserts: []Entry{{SubID: "s", Vec: unit(1)}}})
	if err != nil || v != 3 {
		t.Fatalf("got v%d %v, want v3 on top of the racing v2", v, err)
	}
}

func TestApplyRejectsWrongDim(t *testing.T) {
	w := &Writer{Blob: blob.NewMem()}
	if _, err := w.Apply(context.Background(), Change{Upserts: []Entry{{SubID: "s", Vec: []float64{1}}}}); err == nil {
		t.Fatal("want error")
	}
	if _, _, err := w.ReadMeta(context.Background()); !errors.Is(err, blob.ErrNotFound) {
		t.Fatal("failed apply must not write meta")
	}
}

// clobberOnce runs fn the first time a shard file is written, before the write.
type clobberOnce struct {
	*blob.Mem
	once sync.Once
	fn   func()
}

func (c *clobberOnce) Put(ctx context.Context, key string, data []byte) error {
	c.once.Do(c.fn)
	return c.Mem.Put(ctx, key, data)
}

// Review GH-9 H1: a writer that read an old version (a racing or crashed
// process) must not overwrite shard files that a published meta.json names.
func TestApplyStaleWriterCannotClobberPublishedShards(t *testing.T) {
	ctx := context.Background()
	mem := blob.NewMem()
	_, _ = (&Writer{Blob: mem}).Init(ctx)
	// Two subs in the same shard.
	a, b := "a0", ""
	for i := 1; ; i++ {
		b = fmt.Sprint("b", i)
		if ShardOf(b, 12) == ShardOf(a, 12) {
			break
		}
	}
	other := &Writer{Blob: mem}
	stale := &Writer{Blob: &clobberOnce{Mem: mem, fn: func() {
		// Another writer publishes v2 between the stale writer's read of v1
		// and its shard writes.
		if _, err := other.Apply(ctx, Change{Upserts: []Entry{{SubID: a, Vec: unit(1)}}}); err != nil {
			t.Error(err)
		}
	}}}
	if _, err := stale.Apply(ctx, Change{Upserts: []Entry{{SubID: b, Vec: unit(2)}}}); err != nil {
		t.Fatal(err)
	}
	m, all := readAll(t, mem)
	if m.Version != 3 || len(all) != 2 {
		t.Fatalf("v%d has %d rows, want v3 with both a and b: %v", m.Version, len(all), all)
	}
}
