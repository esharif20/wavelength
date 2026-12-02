package matcher

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"sort"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	wavelengthv1 "github.com/esharif20/wavelength/gen/go/wavelength/v1"
	"github.com/esharif20/wavelength/services/matcher/internal/snapshot"
)

type memStore struct {
	mu   sync.Mutex
	objs map[string][]byte
	gets int
}

func newMemStore() *memStore { return &memStore{objs: map[string][]byte{}} }

func (m *memStore) Get(_ context.Context, name string) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.gets++
	b, ok := m.objs[name]
	if !ok {
		return nil, fmt.Errorf("%s: %w", name, snapshot.ErrNotFound)
	}
	return b, nil
}

type row struct {
	id  string
	th  float64
	vec []float32
}

const dim = 4

// put writes one shard file the way the api's index writer does.
func (m *memStore) put(file string, rows []row) {
	ids := make([]snapshot.Sub, len(rows))
	raw := make([]byte, 0, len(rows)*dim*4)
	for i, r := range rows {
		ids[i] = snapshot.Sub{SubID: r.id, Threshold: r.th}
		for _, f := range r.vec {
			raw = binary.LittleEndian.AppendUint32(raw, math.Float32bits(f))
		}
	}
	j, _ := json.Marshal(ids)
	m.mu.Lock()
	m.objs[file+".ids.json"] = j
	m.objs[file+".f32"] = raw
	m.mu.Unlock()
}

func (m *memStore) putMeta(version int64, files map[string]string) {
	meta := snapshot.Meta{
		Version: version, Dim: dim, Shards: 3, Replication: 2,
		Workers: []string{"matcher-0", "matcher-1", "matcher-2"},
		Placement: map[string][]string{
			"0": {"matcher-0", "matcher-1"},
			"1": {"matcher-1", "matcher-2"},
			"2": {"matcher-2", "matcher-0"},
		},
		ShardFiles: files,
	}
	j, _ := json.Marshal(meta)
	m.mu.Lock()
	m.objs[snapshot.MetaPath] = j
	m.mu.Unlock()
}

func unit(v ...float32) []float32 {
	var n float32
	for _, x := range v {
		n += x * x
	}
	n = float32(math.Sqrt(float64(n)))
	for i := range v {
		v[i] /= n
	}
	return v
}

// tinyIndex: matcher-0 holds shards 0 and 2.
func tinyIndex() *memStore {
	st := newMemStore()
	st.put("index/v1/shard-0", []row{
		{"a", 0.9, unit(1, 0, 0, 0)},
		{"b", 0.5, unit(1, 1, 0, 0)},
		{"c", 0.1, unit(0, 0, 0, 1)},
	})
	st.put("index/v1/shard-1", []row{{"x", 0.0, unit(1, 0, 0, 0)}})
	st.put("index/v1/shard-2", []row{
		{"d", 0.7, unit(1, 0, 0, 0)},
		{"e", 0.7, unit(0, 1, 0, 0)},
	})
	st.putMeta(1, map[string]string{"0": "index/v1/shard-0", "1": "index/v1/shard-1", "2": "index/v1/shard-2"})
	return st
}

func subIDs(r *wavelengthv1.MatchResponse) []string {
	var ids []string
	for _, m := range r.GetMatches() {
		ids = append(ids, m.GetSubId())
	}
	sort.Strings(ids)
	return ids
}

func TestMatchTinyIndex(t *testing.T) {
	ctx := context.Background()
	srv := New("matcher-0", tinyIndex())
	if _, err := srv.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name   string
		vec    []float32
		shards []int32
		want   []string
		code   codes.Code
	}{
		{"exact hit plus wide threshold", unit(1, 0, 0, 0), []int32{0}, []string{"a", "b"}, codes.OK},
		{"every match across two shards, not top-k", unit(1, 0, 0, 0), []int32{0, 2}, []string{"a", "b", "d"}, codes.OK},
		// cos((1,1,0,0),(1,0,0,0)) = 0.707 < a's 0.9, >= b's 0.5 and d's and e's 0.7
		{"threshold is per subscription", unit(1, 1, 0, 0), []int32{0, 2}, []string{"b", "d", "e"}, codes.OK},
		{"orthogonal matches only low threshold", unit(0, 0, 1, 0), []int32{0}, nil, codes.OK},
		{"low threshold subscription", unit(0, 0, 1, 1), []int32{0}, []string{"c"}, codes.OK},
		{"no shards scans nothing", unit(1, 0, 0, 0), nil, nil, codes.OK},
		{"shard placed elsewhere is refused", unit(1, 0, 0, 0), []int32{1}, nil, codes.FailedPrecondition},
		{"shard out of range", unit(1, 0, 0, 0), []int32{7}, nil, codes.InvalidArgument},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			resp, err := srv.Match(ctx, &wavelengthv1.MatchRequest{EventId: "e1", Vector: tc.vec, IndexVersion: 1, ShardIds: tc.shards})
			if status.Code(err) != tc.code {
				t.Fatalf("code = %v, want %v (%v)", status.Code(err), tc.code, err)
			}
			if err != nil {
				return
			}
			if got := subIDs(resp); !slices.Equal(got, tc.want) {
				t.Fatalf("matches = %v, want %v", got, tc.want)
			}
			if resp.GetWorkerId() != "matcher-0" || resp.GetIndexVersion() != 1 || resp.GetMatchedAtUnixNanos() == 0 {
				t.Fatalf("bad response metadata: %+v", resp)
			}
			for _, m := range resp.GetMatches() {
				if float64(m.GetScore()) < float64(m.GetThreshold()) {
					t.Fatalf("match %s below threshold: %v < %v", m.GetSubId(), m.GetScore(), m.GetThreshold())
				}
			}
		})
	}
}

func TestLoadsOnlyPlacedShards(t *testing.T) {
	srv := New("matcher-0", tinyIndex())
	if _, err := srv.Reload(context.Background()); err != nil {
		t.Fatal(err)
	}
	h, _ := srv.Health(context.Background(), &wavelengthv1.HealthRequest{})
	if !slices.Equal(h.GetShardIds(), []int32{0, 2}) || h.GetSubscriptions() != 5 || h.GetIndexVersion() != 1 {
		t.Fatalf("health = %+v", h)
	}
}

func TestLazyReloadOnNewerVersion(t *testing.T) {
	ctx := context.Background()
	st := tinyIndex()
	srv := New("matcher-0", st)
	if _, err := srv.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	// v2 steers "a" away and rewrites only shard 0 under a new path.
	st.put("index/v2/shard-0", []row{
		{"a", 0.9, unit(0, 0, 1, 0)},
		{"b", 0.5, unit(1, 1, 0, 0)},
		{"c", 0.1, unit(0, 0, 0, 1)},
	})
	st.putMeta(2, map[string]string{"0": "index/v2/shard-0", "1": "index/v1/shard-1", "2": "index/v1/shard-2"})
	before := srv.Index().Shards[2]

	// A request still on v1 is answered from v1 without reloading.
	resp, err := srv.Match(ctx, &wavelengthv1.MatchRequest{Vector: unit(1, 0, 0, 0), IndexVersion: 1, ShardIds: []int32{0}})
	if err != nil || resp.GetReloaded() || !slices.Equal(subIDs(resp), []string{"a", "b"}) {
		t.Fatalf("v1 request: %v %v", resp, err)
	}
	resp, err = srv.Match(ctx, &wavelengthv1.MatchRequest{Vector: unit(1, 0, 0, 0), IndexVersion: 2, ShardIds: []int32{0}})
	if err != nil {
		t.Fatal(err)
	}
	if !resp.GetReloaded() || resp.GetIndexVersion() != 2 || !slices.Equal(subIDs(resp), []string{"b"}) {
		t.Fatalf("v2 request: reloaded=%v version=%d matches=%v", resp.GetReloaded(), resp.GetIndexVersion(), subIDs(resp))
	}
	if srv.Index().Shards[2] != before {
		t.Fatal("unchanged shard 2 was reloaded instead of reused")
	}
}

func TestConcurrentReloadHappensOnce(t *testing.T) {
	ctx := context.Background()
	st := tinyIndex()
	srv := New("matcher-0", st)
	srv.Reload(ctx)
	st.putMeta(2, map[string]string{"0": "index/v1/shard-0", "1": "index/v1/shard-1", "2": "index/v1/shard-2"})
	var wg sync.WaitGroup
	var mu sync.Mutex
	reloads := 0
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			resp, err := srv.Match(ctx, &wavelengthv1.MatchRequest{Vector: unit(1, 0, 0, 0), IndexVersion: 2, ShardIds: []int32{0}})
			if err != nil {
				t.Error(err)
				return
			}
			if resp.GetReloaded() {
				mu.Lock()
				reloads++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if reloads != 1 {
		t.Fatalf("reloads = %d, want 1", reloads)
	}
}

func TestRequestAheadOfStoredVersionIsUnavailable(t *testing.T) {
	srv := New("matcher-0", tinyIndex())
	_, err := srv.Match(context.Background(), &wavelengthv1.MatchRequest{Vector: unit(1, 0, 0, 0), IndexVersion: 5, ShardIds: []int32{0}})
	if status.Code(err) != codes.Unavailable {
		t.Fatalf("code = %v, want Unavailable", status.Code(err))
	}
}

func TestNoSnapshotYetServesEmpty(t *testing.T) {
	srv := New("matcher-0", newMemStore())
	if _, err := srv.Reload(context.Background()); err != nil {
		t.Fatal(err)
	}
	resp, err := srv.Match(context.Background(), &wavelengthv1.MatchRequest{Vector: unit(1, 0, 0, 0)})
	if err != nil || len(resp.GetMatches()) != 0 {
		t.Fatalf("%v %v", resp, err)
	}
}

func TestFaultUnavailable(t *testing.T) {
	ctx := context.Background()
	srv := New("matcher-0", tinyIndex())
	srv.Reload(ctx)
	req := &wavelengthv1.MatchRequest{Vector: unit(1, 0, 0, 0), IndexVersion: 1, ShardIds: []int32{0}}
	if _, err := srv.SetFault(ctx, &wavelengthv1.FaultRequest{Kind: wavelengthv1.FaultRequest_KIND_UNAVAILABLE}); err != nil {
		t.Fatal(err)
	}
	if _, err := srv.Match(ctx, req); status.Code(err) != codes.Unavailable {
		t.Fatalf("code = %v, want Unavailable", status.Code(err))
	}
	// Health is not faulted, so the Inspector can still see the worker.
	if _, err := srv.Health(ctx, &wavelengthv1.HealthRequest{}); err != nil {
		t.Fatal(err)
	}
	srv.SetFault(ctx, &wavelengthv1.FaultRequest{Kind: wavelengthv1.FaultRequest_KIND_NONE})
	if _, err := srv.Match(ctx, req); err != nil {
		t.Fatalf("after reset: %v", err)
	}
}

func TestFaultDelay(t *testing.T) {
	ctx := context.Background()
	srv := New("matcher-0", tinyIndex())
	srv.Reload(ctx)
	req := &wavelengthv1.MatchRequest{Vector: unit(1, 0, 0, 0), IndexVersion: 1, ShardIds: []int32{0}}
	srv.SetFault(ctx, &wavelengthv1.FaultRequest{Kind: wavelengthv1.FaultRequest_KIND_DELAY, DelayMs: 40})
	start := time.Now()
	if _, err := srv.Match(ctx, req); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d < 40*time.Millisecond {
		t.Fatalf("delay fault took %v, want >= 40ms", d)
	}
	// The delay respects the caller's deadline.
	dctx, cancel := context.WithTimeout(ctx, 5*time.Millisecond)
	defer cancel()
	if _, err := srv.Match(dctx, req); status.Code(err) != codes.DeadlineExceeded {
		t.Fatalf("code = %v, want DeadlineExceeded", status.Code(err))
	}
}

func TestFaultDelayRequiresPositiveDelay(t *testing.T) {
	srv := New("matcher-0", newMemStore())
	_, err := srv.SetFault(context.Background(), &wavelengthv1.FaultRequest{Kind: wavelengthv1.FaultRequest_KIND_DELAY})
	if status.Code(err) != codes.InvalidArgument {
		t.Fatalf("code = %v", status.Code(err))
	}
}

// slowStore adds a fixed latency to every read, like GCS from Cloud Run.
type slowStore struct {
	*memStore
	latency time.Duration
}

func (s *slowStore) Get(ctx context.Context, name string) ([]byte, error) {
	select {
	case <-time.After(s.latency):
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return s.memStore.Get(ctx, name)
}

// A reload that needs longer than one request's deadline must still finish
// and be kept, or every later request restarts it and times out too.
func TestReloadOutlivesRequestDeadline(t *testing.T) {
	mem := tinyIndex()
	srv := New("matcher-0", mem)
	if _, err := srv.Reload(context.Background()); err != nil {
		t.Fatal(err)
	}
	srv.store = &slowStore{memStore: mem, latency: 60 * time.Millisecond}
	// v2 changes shard 0: meta + ids.json + f32 = 3 reads = 180 ms.
	mem.put("index/v2/shard-0", []row{{"a", 0.9, unit(0, 0, 1, 0)}})
	mem.putMeta(2, map[string]string{"0": "index/v2/shard-0", "1": "index/v1/shard-1", "2": "index/v1/shard-2"})
	gets := mem.gets

	req := &wavelengthv1.MatchRequest{Vector: unit(1, 0, 0, 0), IndexVersion: 2, ShardIds: []int32{0}}
	call := func() (*wavelengthv1.MatchResponse, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
		defer cancel()
		return srv.Match(ctx, req)
	}
	if _, err := call(); status.Code(err) != codes.DeadlineExceeded {
		t.Fatalf("first call: %v, want DeadlineExceeded while the reload runs", err)
	}
	// The reload started by the first call finishes about 30 ms later.
	resp, err := call()
	if err != nil {
		t.Fatalf("second call: %v; the first call's reload was lost", err)
	}
	if resp.GetIndexVersion() != 2 || len(resp.GetMatches()) != 0 {
		t.Fatalf("second call: version %d matches %v", resp.GetIndexVersion(), subIDs(resp))
	}
	if n := mem.gets - gets; n != 3 {
		t.Fatalf("%d store reads, want 3 (one reload)", n)
	}
}
