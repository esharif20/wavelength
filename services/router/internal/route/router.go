// Package route turns an embedded Event into a Matches message: it keeps
// the index snapshot current, picks the routing mode, scatters Match calls
// to matchers (or scans in-process for the Lab modes) and, for Lab runs,
// measures recall against the exact match set.
package route

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	wavelengthv1 "github.com/esharif20/wavelength/gen/go/wavelength/v1"
	"github.com/esharif20/wavelength/services/router/internal/snapshot"
)

// Matchers sends RPCs to a named matcher worker.
type Matchers interface {
	Match(ctx context.Context, worker string, req *wavelengthv1.MatchRequest) (*wavelengthv1.MatchResponse, error)
	SetFault(ctx context.Context, worker string, req *wavelengthv1.FaultRequest) error
	Workers() []string
}

// ErrPermanent marks an Event that can never be routed (bad vector, unknown
// mode). The push handler acks it instead of letting Pub/Sub retry it.
var ErrPermanent = errors.New("permanent")

// Config holds the router's tunables. Defaults come from the plan.
type Config struct {
	// Deadline bounds each Match call (default 150 ms).
	Deadline time.Duration
	// HedgeStart is the hedge delay used until enough latencies are seen
	// to take their p95 (default 50 ms).
	HedgeStart time.Duration
	// DefaultMode routes normal (non-Lab) traffic (default sharded).
	DefaultMode string
}

// Router is safe for concurrent use.
type Router struct {
	cfg      Config
	store    snapshot.Store
	matchers Matchers
	hedge    *hedgeDelay
	now      func() time.Time

	index        atomic.Pointer[snapshot.Index]
	mu           sync.Mutex // serialises index refreshes
	refreshedAt  time.Time  // start time of the last successful refresh
	partsMu      sync.Mutex
	parts        *snapshot.Partitions
	partsVersion int64
}

// New returns a Router with an empty index; the first Route loads it.
func New(cfg Config, store snapshot.Store, m Matchers) *Router {
	if cfg.Deadline == 0 {
		cfg.Deadline = 150 * time.Millisecond
	}
	if cfg.HedgeStart == 0 {
		cfg.HedgeStart = 50 * time.Millisecond
	}
	if cfg.DefaultMode == "" {
		cfg.DefaultMode = ModeSharded
	}
	r := &Router{cfg: cfg, store: store, matchers: m, hedge: newHedgeDelay(cfg.HedgeStart, cfg.Deadline), now: time.Now}
	r.index.Store(snapshot.Empty())
	return r
}

// Index returns the index currently held.
func (r *Router) Index() *snapshot.Index { return r.index.Load() }

// Refresh makes sure the held index is at least as new as the meta.json
// stored at time arrived. A refresh that started after arrived already
// satisfies the caller, so concurrent Events share one GCS read. This is
// what gives read-your-writes: the api returns from PATCH only after
// writing meta.json, so an Event arriving later sees the new version.
func (r *Router) Refresh(ctx context.Context, arrived time.Time) (*snapshot.Index, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.refreshedAt.Before(arrived) {
		return r.index.Load(), nil
	}
	start := r.now()
	cur := r.index.Load()
	next, err := snapshot.Load(ctx, r.store, cur, func(int32, []string) bool { return true })
	if err != nil {
		return cur, err
	}
	if next.Meta.Version > cur.Meta.Version {
		r.warm(ctx, next)
	}
	if next.Meta.Version >= cur.Meta.Version {
		r.index.Store(next)
	}
	r.refreshedAt = start
	return r.index.Load(), nil
}

// warmTimeout bounds how long the first Event on a new version waits for
// matchers to reload. A reload is several GCS reads, longer than a Match
// deadline.
const warmTimeout = 5 * time.Second

// warm asks every matcher to move to ix's version before any Event is
// scattered on it: a Match with no shards makes the matcher reload and
// answers nothing. Without this, both replicas of a changed shard reload
// inside the 150 ms deadline of the first Event's calls, time out, and
// that Event is published degraded with matches missing. Errors are
// ignored: a dead matcher is handled by failover on the real calls.
func (r *Router) warm(ctx context.Context, ix *snapshot.Index) {
	ctx, cancel := context.WithTimeout(ctx, warmTimeout)
	defer cancel()
	var wg sync.WaitGroup
	for _, w := range ix.Meta.Workers {
		if !slices.Contains(r.matchers.Workers(), w) {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			r.matchers.Match(ctx, w, &wavelengthv1.MatchRequest{EventId: "warm", IndexVersion: ix.Meta.Version})
		}()
	}
	wg.Wait()
}

// Route matches one Event. It returns ErrPermanent (wrapped) for Events
// that retrying cannot fix.
func (r *Router) Route(ctx context.Context, ev *Event) (*Matches, error) {
	arrived := r.now()
	trace := map[string]string{}
	for k, v := range ev.Trace {
		trace[k] = v
	}
	trace["routed_at"] = arrived.UTC().Format(time.RFC3339Nano)

	mode, k := r.cfg.DefaultMode, 0
	var run *Run
	if len(ev.Run) > 0 && string(ev.Run) != "null" {
		run = &Run{}
		if err := json.Unmarshal(ev.Run, run); err != nil {
			return nil, fmt.Errorf("%w: decode run: %v", ErrPermanent, err)
		}
		if run.Mode != "" {
			mode, k = run.Mode, run.K
		}
	}
	if !slices.Contains([]string{ModeSharded, ModeExact, ModeBroadcast, ModeNearestK, ModeBounded}, mode) {
		return nil, fmt.Errorf("%w: unknown mode %q", ErrPermanent, mode)
	}

	ix, err := r.Refresh(ctx, arrived)
	if err != nil {
		return nil, fmt.Errorf("refresh index: %w", err)
	}
	if ix.Meta.Dim != 0 && len(ev.Vector) != ix.Meta.Dim {
		return nil, fmt.Errorf("%w: vector has %d dims, index has %d", ErrPermanent, len(ev.Vector), ix.Meta.Dim)
	}

	var res result
	switch {
	case ev.Closed():
		res.matchedAt = r.now()
	default:
		res = r.scan(ctx, ix, ev, mode, k)
	}
	if res.err != nil {
		return nil, res.err
	}
	res.route.Mode = mode
	trace["matched_at"] = res.matchedAt.UTC().Format(time.RFC3339Nano)

	out := &Matches{
		EventID: ev.EventID,
		Event: EventInfo{Source: ev.Source, SourceID: ev.SourceID, URL: ev.URL, Title: ev.Title,
			Text: ev.Text, PublishedAt: ev.PublishedAt, JobFields: ev.JobFields},
		Vector:       ev.Vector,
		Run:          ev.Run,
		IndexVersion: ix.Meta.Version,
		Route:        res.route,
		Matches:      res.matches,
		Trace:        trace,
	}
	if out.Matches == nil {
		out.Matches = []Match{}
	}
	if run != nil {
		// Ground truth for the Lab: the same index version scanned in full.
		exact := r.exact(ix, ev.Vector, ev.Attrs()).matches
		n, recall := len(exact), recallOf(out.Matches, exact)
		out.ExactCount, out.RecallVsExact = &n, &recall
	}
	return out, nil
}

// scan matches the Event's vector in the given mode.
func (r *Router) scan(ctx context.Context, ix *snapshot.Index, ev *Event, mode string, k int) result {
	var res result
	switch mode {
	case ModeExact:
		res = r.exact(ix, ev.Vector, ev.Attrs())
	case ModeSharded:
		res = r.sharded(ctx, ix, ev)
	case ModeBroadcast:
		res = r.broadcast(ctx, ix, ev)
	case ModeNearestK, ModeBounded:
		parts, err := r.partitions(ctx, ix)
		if err != nil {
			res.err = err
			return res
		}
		if mode == ModeNearestK {
			if k <= 0 {
				res.err = fmt.Errorf("%w: nearest-k needs run.k > 0", ErrPermanent)
				return res
			}
			res = nearestK(parts, ev.Vector, ev.Attrs(), k)
		} else {
			res = bounded(parts, ev.Vector, ev.Attrs())
		}
	}
	return res
}

type result struct {
	matches   []Match
	route     Route
	matchedAt time.Time
	err       error
}

func (r *Router) exact(ix *snapshot.Index, v []float32, attrs map[string]string) result {
	var found []snapshot.Match
	shards := make([]int32, 0, len(ix.Shards))
	for id := range int32(ix.Meta.Shards) {
		if sh, ok := ix.Shards[id]; ok {
			found = sh.Scan(v, attrs, found)
		}
		shards = append(shards, id)
	}
	return result{matches: toMatches(found), route: Route{Shards: shards, Calls: []Call{}}, matchedAt: r.now()}
}

func (r *Router) partitions(ctx context.Context, ix *snapshot.Index) (*snapshot.Partitions, error) {
	r.partsMu.Lock()
	defer r.partsMu.Unlock()
	if r.parts != nil && r.partsVersion == ix.Meta.Version {
		return r.parts, nil
	}
	p, err := snapshot.LoadPartitions(ctx, r.store, ix)
	if errors.Is(err, snapshot.ErrNotFound) {
		return nil, fmt.Errorf("%w: %v (run the ml lane's lab/partitions.py)", ErrPermanent, err)
	}
	if err != nil {
		return nil, err
	}
	r.parts, r.partsVersion = p, ix.Meta.Version
	return p, nil
}

// SetFault forwards a Lab fault to one matcher.
func (r *Router) SetFault(ctx context.Context, worker string, req *wavelengthv1.FaultRequest) error {
	if !slices.Contains(r.matchers.Workers(), worker) {
		return fmt.Errorf("%w: unknown worker %q", ErrPermanent, worker)
	}
	return r.matchers.SetFault(ctx, worker, req)
}

func toMatches(ms []snapshot.Match) []Match {
	out := make([]Match, len(ms))
	for i, m := range ms {
		out[i] = Match{SubID: m.SubID, Score: m.Score, Threshold: m.Threshold}
	}
	return out
}

// recallOf is |found ∩ exact| / |exact|, and 1 when exact is empty because
// nothing was missed.
func recallOf(found, exact []Match) float64 {
	if len(exact) == 0 {
		return 1
	}
	got := make(map[string]bool, len(found))
	for _, m := range found {
		got[m.SubID] = true
	}
	hit := 0
	for _, m := range exact {
		if got[m.SubID] {
			hit++
		}
	}
	return float64(hit) / float64(len(exact))
}
