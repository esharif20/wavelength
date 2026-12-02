// Package matcher is the Matcher gRPC service: threshold matching over the
// shards placed on this worker, lazy reload on a newer index version, and
// Lab fault injection.
package matcher

import (
	"context"
	"log/slog"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	wavelengthv1 "github.com/esharif20/wavelength/gen/go/wavelength/v1"
	"github.com/esharif20/wavelength/services/matcher/internal/snapshot"
)

type fault struct {
	kind  wavelengthv1.FaultRequest_Kind
	delay time.Duration
}

// Server holds the current index behind an atomic pointer so Match never
// blocks on a reload it does not need.
type Server struct {
	wavelengthv1.UnimplementedMatcherServer

	workerID string
	store    snapshot.Store
	index    atomic.Pointer[snapshot.Index]
	fault    atomic.Pointer[fault]
	reloadMu sync.Mutex
	now      func() time.Time
}

// New returns a Server with an empty index; call Reload to load the snapshot.
func New(workerID string, store snapshot.Store) *Server {
	s := &Server{workerID: workerID, store: store, now: time.Now}
	s.index.Store(snapshot.Empty())
	s.fault.Store(&fault{})
	return s
}

// Index returns the index currently served.
func (s *Server) Index() *snapshot.Index { return s.index.Load() }

// Reload loads meta.json and this worker's placed shards if the stored
// version is newer than the one served. It reports whether it swapped.
func (s *Server) Reload(ctx context.Context) (bool, error) {
	s.reloadMu.Lock()
	defer s.reloadMu.Unlock()
	return s.reloadLocked(ctx)
}

func (s *Server) reloadLocked(ctx context.Context) (bool, error) {
	cur := s.index.Load()
	next, err := snapshot.Load(ctx, s.store, cur, func(_ int32, replicas []string) bool {
		return slices.Contains(replicas, s.workerID)
	})
	if err != nil {
		return false, err
	}
	if next.Meta.Version <= cur.Meta.Version {
		return false, nil
	}
	s.index.Store(next)
	slog.Info("index loaded", "worker", s.workerID, "version", next.Meta.Version,
		"shards", len(next.Shards), "subscriptions", next.Subscriptions())
	return true, nil
}

// ensureVersion reloads before answering a request that carries a newer
// index version, so the next event after a PATCH sees the new vector.
func (s *Server) ensureVersion(ctx context.Context, want int64) (*snapshot.Index, bool, error) {
	ix := s.index.Load()
	if want <= ix.Meta.Version {
		return ix, false, nil
	}
	s.reloadMu.Lock()
	defer s.reloadMu.Unlock()
	// Another request may have reloaded while this one waited for the lock.
	if ix = s.index.Load(); want <= ix.Meta.Version {
		return ix, false, nil
	}
	reloaded, err := s.reloadLocked(ctx)
	return s.index.Load(), reloaded, err
}

func (s *Server) Match(ctx context.Context, req *wavelengthv1.MatchRequest) (*wavelengthv1.MatchResponse, error) {
	if err := s.applyFault(ctx); err != nil {
		return nil, err
	}
	ix, reloaded, err := s.ensureVersion(ctx, req.GetIndexVersion())
	if err != nil {
		return nil, status.Errorf(codes.Unavailable, "reload index v%d: %v", req.GetIndexVersion(), err)
	}
	if ix.Meta.Version < req.GetIndexVersion() {
		// GCS reads are strongly consistent, so this means the api has not
		// written meta yet. Refuse rather than answer from an older version
		// the caller did not ask for.
		return nil, status.Errorf(codes.Unavailable, "index v%d requested, v%d stored", req.GetIndexVersion(), ix.Meta.Version)
	}
	start := s.now()
	var found []snapshot.Match
	for _, id := range req.GetShardIds() {
		if id < 0 || int(id) >= ix.Meta.Shards {
			return nil, status.Errorf(codes.InvalidArgument, "shard %d out of range [0,%d)", id, ix.Meta.Shards)
		}
		if !slices.Contains(ix.Meta.Replicas(id), s.workerID) {
			return nil, status.Errorf(codes.FailedPrecondition, "shard %d is not placed on %s", id, s.workerID)
		}
		if sh, ok := ix.Shards[id]; ok {
			found = sh.Scan(req.GetVector(), found)
		}
	}
	end := s.now()
	resp := &wavelengthv1.MatchResponse{
		Matches:            make([]*wavelengthv1.Match, len(found)),
		WorkerId:           s.workerID,
		IndexVersion:       ix.Meta.Version,
		ComputeUs:          end.Sub(start).Microseconds(),
		MatchedAtUnixNanos: end.UnixNano(),
		Reloaded:           reloaded,
	}
	for i, m := range found {
		resp.Matches[i] = &wavelengthv1.Match{SubId: m.SubID, Score: m.Score, Threshold: m.Threshold}
	}
	return resp, nil
}

func (s *Server) applyFault(ctx context.Context) error {
	f := s.fault.Load()
	switch f.kind {
	case wavelengthv1.FaultRequest_KIND_UNAVAILABLE:
		return status.Error(codes.Unavailable, "fault injected: unavailable")
	case wavelengthv1.FaultRequest_KIND_DELAY:
		t := time.NewTimer(f.delay)
		defer t.Stop()
		select {
		case <-t.C:
		case <-ctx.Done():
			return status.FromContextError(ctx.Err()).Err()
		}
	}
	return nil
}

func (s *Server) Health(context.Context, *wavelengthv1.HealthRequest) (*wavelengthv1.HealthResponse, error) {
	ix := s.index.Load()
	ids := make([]int32, 0, len(ix.Shards))
	for id := range ix.Shards {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return &wavelengthv1.HealthResponse{
		WorkerId:      s.workerID,
		IndexVersion:  ix.Meta.Version,
		ShardIds:      ids,
		Subscriptions: int32(ix.Subscriptions()),
	}, nil
}

func (s *Server) SetFault(_ context.Context, req *wavelengthv1.FaultRequest) (*wavelengthv1.FaultResponse, error) {
	f := &fault{kind: req.GetKind()}
	switch req.GetKind() {
	case wavelengthv1.FaultRequest_KIND_NONE, wavelengthv1.FaultRequest_KIND_UNAVAILABLE:
	case wavelengthv1.FaultRequest_KIND_DELAY:
		if req.GetDelayMs() <= 0 {
			return nil, status.Error(codes.InvalidArgument, "delay_ms must be > 0 for KIND_DELAY")
		}
		f.delay = time.Duration(req.GetDelayMs()) * time.Millisecond
	default:
		return nil, status.Errorf(codes.InvalidArgument, "unknown fault kind %d", req.GetKind())
	}
	s.fault.Store(f)
	slog.Info("fault set", "worker", s.workerID, "kind", req.GetKind().String(), "delay_ms", req.GetDelayMs())
	return &wavelengthv1.FaultResponse{WorkerId: s.workerID}, nil
}
