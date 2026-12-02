package route

import (
	"context"
	"errors"
	"slices"
	"sort"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	wavelengthv1 "github.com/esharif20/wavelength/gen/go/wavelength/v1"
	"github.com/esharif20/wavelength/services/router/internal/snapshot"
)

type callResult struct {
	idx     int
	resp    *wavelengthv1.MatchResponse
	err     error
	latency time.Duration
}

// scatter tracks one Event's in-flight calls. Only the goroutine running
// sharded/broadcast touches it; call goroutines report on results.
type scatter struct {
	r       *Router
	ctx     context.Context
	ix      *snapshot.Index
	ev      *Event
	results chan callResult
	calls   []Call
	done    []bool // calls[i] has reported
	started []time.Time
	roles   []string
}

func (r *Router) newScatter(ctx context.Context, ix *snapshot.Index, ev *Event) *scatter {
	// Each shard is tried at most once per replica, so there are at most
	// shards × replication calls; a buffer that size means late calls never
	// block after the scatter has returned.
	n := ix.Meta.Shards*max(ix.Meta.Replication, 2) + len(ix.Meta.Workers)
	return &scatter{r: r, ctx: ctx, ix: ix, ev: ev, results: make(chan callResult, n)}
}

func (s *scatter) launch(worker string, shards []int32, role string) {
	idx := len(s.calls)
	s.calls = append(s.calls, Call{Worker: worker, Shards: shards, Role: role})
	s.done = append(s.done, false)
	start := s.r.now()
	s.started = append(s.started, start)
	req := &wavelengthv1.MatchRequest{
		EventId: s.ev.EventID, Vector: s.ev.Vector, IndexVersion: s.ix.Meta.Version, ShardIds: shards, Attrs: s.ev.Attrs(),
	}
	go func() {
		cctx, cancel := context.WithTimeout(s.ctx, s.r.cfg.Deadline)
		defer cancel()
		resp, err := s.r.matchers.Match(cctx, worker, req)
		s.results <- callResult{idx: idx, resp: resp, err: err, latency: s.r.now().Sub(start)}
	}()
}

// finish records a reported call's status and latency.
func (s *scatter) finish(res callResult) {
	c := &s.calls[res.idx]
	s.done[res.idx] = true
	c.LatencyUs = res.latency.Microseconds()
	switch {
	case res.err == nil && c.Role == RoleHedge:
		c.Status = StatusHedged
	case res.err == nil && c.Role == RoleFailover:
		c.Status = StatusFailover
	case res.err == nil:
		c.Status = StatusOK
	case isTimeout(res.err):
		c.Status = StatusTimeout
	default:
		c.Status = StatusUnavailable
	}
}

// cancelPending marks calls still in flight once the answer is complete.
// Their goroutines are cancelled by the caller's context.
func (s *scatter) cancelPending() {
	now := s.r.now()
	for i := range s.calls {
		if !s.done[i] {
			s.calls[i].Status = StatusCancelled
			s.calls[i].LatencyUs = now.Sub(s.started[i]).Microseconds()
		}
	}
}

func isTimeout(err error) bool {
	return errors.Is(err, context.DeadlineExceeded) || status.Code(err) == codes.DeadlineExceeded
}

type shardState struct {
	replicas []string
	tried    map[string]bool
	pending  int
	resolved bool
	failed   bool
}

func (st *shardState) untried() string {
	for _, w := range st.replicas {
		if !st.tried[w] {
			return w
		}
	}
	return ""
}

// sharded scatters to the primary replica of every shard, grouped into one
// call per worker. A shard whose call fails is retried on its other
// replica (failover); a shard whose call is still outstanding after the
// hedge delay is also sent to its other replica (hedge). The first answer
// per shard wins. Matches are attributed to shards by fnv1a64(sub_id) % S,
// so a late duplicate answer for a resolved shard adds nothing.
func (r *Router) sharded(ctx context.Context, ix *snapshot.Index, ev *Event) result {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	s := r.newScatter(ctx, ix, ev)
	S := ix.Meta.Shards

	states := make([]*shardState, S)
	shards := make([]int32, 0, S)
	open := 0
	byWorker := map[string][]int32{}
	for id := range int32(S) {
		reps := ix.Meta.Replicas(id)
		st := &shardState{replicas: reps, tried: map[string]bool{}}
		states[id] = st
		shards = append(shards, id)
		if len(reps) == 0 {
			st.failed = true
			continue
		}
		open++
		byWorker[reps[0]] = append(byWorker[reps[0]], id)
	}
	// launchGroups sends each worker one call for its shards, in a stable
	// order so route.calls is deterministic for equal inputs.
	launchGroups := func(groups map[string][]int32, role string) {
		workers := make([]string, 0, len(groups))
		for w := range groups {
			workers = append(workers, w)
		}
		sort.Strings(workers)
		for _, w := range workers {
			for _, id := range groups[w] {
				states[id].tried[w] = true
				states[id].pending++
			}
			s.launch(w, groups[w], role)
		}
	}
	launchGroups(byWorker, RolePrimary)

	hedgeAfter := r.hedge.delay()
	hedgeTimer := time.NewTimer(hedgeAfter)
	defer hedgeTimer.Stop()

	var found []Match
	var matchedAt time.Time
	for open > 0 {
		select {
		case <-hedgeTimer.C:
			groups := map[string][]int32{}
			for id, st := range states {
				if st.resolved || st.failed || st.pending == 0 {
					continue
				}
				if w := st.untried(); w != "" {
					groups[w] = append(groups[w], int32(id))
				}
			}
			launchGroups(groups, RoleHedge)

		case res := <-s.results:
			s.finish(res)
			call := s.calls[res.idx]
			if res.err == nil && call.Role == RolePrimary {
				r.hedge.observe(res.latency)
			}
			if res.err == nil {
				newly := map[int32]bool{}
				for _, id := range call.Shards {
					st := states[id]
					st.pending--
					if !st.resolved && !st.failed {
						st.resolved = true
						newly[id] = true
						open--
					}
				}
				for _, m := range res.resp.GetMatches() {
					if newly[snapshot.ShardOf(m.GetSubId(), S)] {
						found = append(found, Match{SubID: m.GetSubId(), Score: m.GetScore(), Threshold: m.GetThreshold()})
					}
				}
				if len(newly) > 0 {
					if t := time.Unix(0, res.resp.GetMatchedAtUnixNanos()); t.After(matchedAt) {
						matchedAt = t
					}
				}
				continue
			}
			groups := map[string][]int32{}
			for _, id := range call.Shards {
				st := states[id]
				st.pending--
				if st.resolved || st.failed {
					continue
				}
				if w := st.untried(); w != "" {
					groups[w] = append(groups[w], id)
				} else if st.pending == 0 {
					st.failed = true
					open--
				}
			}
			launchGroups(groups, RoleFailover)
		}
	}
	s.cancelPending()

	degraded := false
	for _, st := range states {
		degraded = degraded || st.failed
	}
	if matchedAt.IsZero() {
		matchedAt = r.now()
	}
	return result{matches: found, route: Route{Shards: shards, Calls: s.calls, Degraded: degraded}, matchedAt: matchedAt}
}

// broadcast sends every worker all the shards placed on it and waits for
// all of them: the Lab baseline with maximum fan-out and no hedging.
func (r *Router) broadcast(ctx context.Context, ix *snapshot.Index, ev *Event) result {
	s := r.newScatter(ctx, ix, ev)
	S := ix.Meta.Shards
	shards := make([]int32, 0, S)
	held := map[string][]int32{}
	for id := range int32(S) {
		shards = append(shards, id)
		for _, w := range ix.Meta.Replicas(id) {
			held[w] = append(held[w], id)
		}
	}
	workers := make([]string, 0, len(held))
	for w := range held {
		workers = append(workers, w)
	}
	sort.Strings(workers)
	for _, w := range workers {
		s.launch(w, held[w], RoleBroadcast)
	}

	answered := make([]bool, S)
	seen := map[string]bool{}
	var found []Match
	var matchedAt time.Time
	for range workers {
		res := <-s.results
		s.finish(res)
		if res.err != nil {
			continue
		}
		for _, id := range s.calls[res.idx].Shards {
			answered[id] = true
		}
		for _, m := range res.resp.GetMatches() {
			if !seen[m.GetSubId()] {
				seen[m.GetSubId()] = true
				found = append(found, Match{SubID: m.GetSubId(), Score: m.GetScore(), Threshold: m.GetThreshold()})
			}
		}
		if t := time.Unix(0, res.resp.GetMatchedAtUnixNanos()); t.After(matchedAt) {
			matchedAt = t
		}
	}
	if matchedAt.IsZero() {
		matchedAt = r.now()
	}
	return result{matches: found, route: Route{Shards: shards, Calls: s.calls, Degraded: slices.Contains(answered, false)}, matchedAt: matchedAt}
}
