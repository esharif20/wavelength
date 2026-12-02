package route

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"math"
	"math/rand/v2"
	"sort"
	"strconv"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	wavelengthv1 "github.com/esharif20/wavelength/gen/go/wavelength/v1"
	"github.com/esharif20/wavelength/services/router/internal/snapshot"
)

const (
	testDim    = 8
	testShards = 12
)

var testWorkers = []string{"matcher-0", "matcher-1", "matcher-2"}

type memStore struct {
	mu   sync.Mutex
	objs map[string][]byte
}

func (m *memStore) Get(_ context.Context, name string) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, ok := m.objs[name]
	if !ok {
		return nil, fmt.Errorf("%s: %w", name, snapshot.ErrNotFound)
	}
	return b, nil
}

func (m *memStore) put(name string, b []byte) {
	m.mu.Lock()
	m.objs[name] = b
	m.mu.Unlock()
}

type sub struct {
	id  string
	th  float64
	vec []float32
}

func fnv64(s string) uint64 {
	h := fnv.New64a()
	h.Write([]byte(s))
	return h.Sum64()
}

// placement is rendezvous hashing as specified in the plan, written out
// independently of the router so the test checks the contract.
func placement(shards int, workers []string) map[string][]string {
	out := map[string][]string{}
	for s := range shards {
		ws := append([]string(nil), workers...)
		sort.Slice(ws, func(a, b int) bool {
			return fnv64(fmt.Sprintf("%d:%s", s, ws[a])) > fnv64(fmt.Sprintf("%d:%s", s, ws[b]))
		})
		out[strconv.Itoa(s)] = ws[:2]
	}
	return out
}

func randUnit(rng *rand.Rand) []float32 {
	v := make([]float32, testDim)
	var n float64
	for i := range v {
		x := rng.NormFloat64()
		v[i] = float32(x)
		n += x * x
	}
	for i := range v {
		v[i] /= float32(math.Sqrt(n))
	}
	return v
}

// writeIndex writes version v of subs the way the api does: shard files
// under index/v{v}/, meta.json last.
func writeIndex(st *memStore, v int64, subs []sub) {
	byShard := map[int32][]sub{}
	for _, s := range subs {
		id := snapshot.ShardOf(s.id, testShards)
		byShard[id] = append(byShard[id], s)
	}
	files := map[string]string{}
	for id, rows := range byShard {
		file := fmt.Sprintf("index/v%d/shard-%d", v, id)
		ids := make([]snapshot.Sub, len(rows))
		var raw []byte
		for i, r := range rows {
			ids[i] = snapshot.Sub{SubID: r.id, Threshold: r.th}
			for _, f := range r.vec {
				raw = binary.LittleEndian.AppendUint32(raw, math.Float32bits(f))
			}
		}
		j, _ := json.Marshal(ids)
		st.put(file+".ids.json", j)
		st.put(file+".f32", raw)
		files[strconv.Itoa(int(id))] = file
	}
	meta, _ := json.Marshal(snapshot.Meta{
		Version: v, Dim: testDim, EmbedModel: "bge-small-en-v1.5", Shards: testShards, Replication: 2,
		Workers: testWorkers, Placement: placement(testShards, testWorkers), ShardFiles: files,
	})
	st.put(snapshot.MetaPath, meta)
}

func randomSubs(rng *rand.Rand, n int) []sub {
	subs := make([]sub, n)
	for i := range subs {
		subs[i] = sub{id: fmt.Sprintf("sub-%04d", i), th: 0.55 + 0.2*rng.Float64(), vec: randUnit(rng)}
	}
	return subs
}

type workerFault struct {
	unavailable bool
	delay       time.Duration
}

// fakeMatchers behaves like the matcher service over an in-memory store:
// each worker scans only its placed shards, honours faults and deadlines.
type fakeMatchers struct {
	st     *memStore
	mu     sync.Mutex
	faults map[string]workerFault
	calls  map[string]int
	set    []string
	// reloadDelay, when set, makes a worker take this long to move to a
	// newer index version, like GCS reads from Cloud Run. A reload cut
	// short by the caller's deadline is lost, as in the worst case.
	reloadDelay time.Duration
	loaded      map[string]int64
}

func newFakeMatchers(st *memStore) *fakeMatchers {
	return &fakeMatchers{st: st, faults: map[string]workerFault{}, calls: map[string]int{}, loaded: map[string]int64{}}
}

func (f *fakeMatchers) Workers() []string { return testWorkers }

func (f *fakeMatchers) fault(w string, wf workerFault) {
	f.mu.Lock()
	f.faults[w] = wf
	f.mu.Unlock()
}

func (f *fakeMatchers) Match(ctx context.Context, worker string, req *wavelengthv1.MatchRequest) (*wavelengthv1.MatchResponse, error) {
	f.mu.Lock()
	f.calls[worker]++
	wf := f.faults[worker]
	f.mu.Unlock()
	if wf.unavailable {
		return nil, status.Error(codes.Unavailable, "down")
	}
	if f.reloadDelay > 0 {
		f.mu.Lock()
		have := f.loaded[worker]
		f.mu.Unlock()
		if req.GetIndexVersion() > have {
			select {
			case <-time.After(f.reloadDelay):
			case <-ctx.Done():
				return nil, status.FromContextError(ctx.Err()).Err()
			}
			f.mu.Lock()
			f.loaded[worker] = req.GetIndexVersion()
			f.mu.Unlock()
		}
	}
	if wf.delay > 0 {
		select {
		case <-time.After(wf.delay):
		case <-ctx.Done():
			return nil, status.FromContextError(ctx.Err()).Err()
		}
	}
	ix, err := snapshot.Load(ctx, f.st, nil, func(_ int32, reps []string) bool {
		for _, r := range reps {
			if r == worker {
				return true
			}
		}
		return false
	})
	if err != nil {
		return nil, err
	}
	if ix.Meta.Version != req.GetIndexVersion() {
		return nil, fmt.Errorf("version %d, asked %d", ix.Meta.Version, req.GetIndexVersion())
	}
	var found []snapshot.Match
	for _, id := range req.GetShardIds() {
		if sh, ok := ix.Shards[id]; ok {
			found = sh.Scan(req.GetVector(), req.GetAttrs(), found)
		}
	}
	resp := &wavelengthv1.MatchResponse{WorkerId: worker, IndexVersion: ix.Meta.Version, MatchedAtUnixNanos: time.Now().UnixNano()}
	for _, m := range found {
		resp.Matches = append(resp.Matches, &wavelengthv1.Match{SubId: m.SubID, Score: m.Score, Threshold: m.Threshold})
	}
	return resp, nil
}

func (f *fakeMatchers) SetFault(_ context.Context, worker string, req *wavelengthv1.FaultRequest) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.set = append(f.set, fmt.Sprintf("%s:%s:%d", worker, req.GetKind(), req.GetDelayMs()))
	switch req.GetKind() {
	case wavelengthv1.FaultRequest_KIND_UNAVAILABLE:
		f.faults[worker] = workerFault{unavailable: true}
	case wavelengthv1.FaultRequest_KIND_DELAY:
		f.faults[worker] = workerFault{delay: time.Duration(req.GetDelayMs()) * time.Millisecond}
	default:
		delete(f.faults, worker)
	}
	return nil
}

type fixture struct {
	st     *memStore
	subs   []sub
	m      *fakeMatchers
	r      *Router
	events [][]float32
}

func newFixture(t *testing.T, cfg Config) *fixture {
	t.Helper()
	rng := rand.New(rand.NewPCG(1, 2))
	st := &memStore{objs: map[string][]byte{}}
	subs := randomSubs(rng, 400)
	writeIndex(st, 1, subs)
	m := newFakeMatchers(st)
	var evs [][]float32
	for range 30 {
		evs = append(evs, randUnit(rng))
	}
	return &fixture{st: st, subs: subs, m: m, r: New(cfg, st, m), events: evs}
}

func labEvent(id string, vec []float32, mode string, k int) *Event {
	run, _ := json.Marshal(Run{RunID: "run-1", Mode: mode, K: k})
	return &Event{EventID: id, Vector: vec, Run: run, Trace: map[string]string{"published_at": "2026-12-02T00:00:00Z"}}
}

// bruteForce is the expected match set, computed without the snapshot package.
func bruteForce(subs []sub, v []float32) []string {
	var ids []string
	for _, s := range subs {
		var d float32
		for i := range v {
			d += v[i] * s.vec[i]
		}
		if float64(d) >= s.th {
			ids = append(ids, s.id)
		}
	}
	sort.Strings(ids)
	return ids
}

func ids(ms []Match) []string {
	out := make([]string, len(ms))
	for i, m := range ms {
		out[i] = m.SubID
	}
	sort.Strings(out)
	return out
}
