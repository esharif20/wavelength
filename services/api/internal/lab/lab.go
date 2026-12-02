// Package lab runs Experiment Lab runs: it creates runs/{id}, applies matcher
// faults through the router, asks ingest to replay via lab.runs, and folds
// each run's Matches into latency histograms and recall in runs/{id}.results.
package lab

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"sync"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/core"
	"github.com/esharif20/wavelength/services/api/internal/store"
)

var Modes = map[string]bool{"sharded": true, "exact": true, "broadcast": true, "nearest-k": true, "bounded": true}

const (
	MaxCount   = 5000
	MaxRate    = 200
	MaxSeconds = 540
	flushEvery = time.Second
	// A run whose last event is this old is closed even if fewer than count
	// events arrived: ingest skips duplicate content, so a run can be short.
	idleTimeout = 30 * time.Second
)

// Publisher sends one message to the lab.runs topic.
type Publisher interface {
	Publish(ctx context.Context, data []byte) error
}

// Faults sets a matcher fault through the router's POST /admin/faults.
type Faults interface {
	SetFault(ctx context.Context, worker string, f store.Fault) error
}

type Lab struct {
	Store  store.Store
	Pub    Publisher
	Faults Faults
	Now    func() time.Time

	mu   sync.Mutex
	runs map[string]*state
}

type state struct {
	run       store.Run
	seen      map[string]bool
	lastFlush time.Time
}

func (l *Lab) now() time.Time {
	if l.Now != nil {
		return l.Now()
	}
	return time.Now()
}

func errInvalid(format string, a ...any) error {
	return &core.Error{Code: "invalid", Message: fmt.Sprintf(format, a...)}
}

func validate(c store.RunConfig) error {
	if !Modes[c.Mode] {
		return errInvalid("mode must be one of sharded, exact, broadcast, nearest-k, bounded")
	}
	if c.Mode == "nearest-k" && c.K <= 0 {
		return errInvalid("nearest-k needs k > 0")
	}
	if c.RatePerS <= 0 || c.RatePerS > MaxRate {
		return errInvalid("rate_per_s must be in (0, %d]", MaxRate)
	}
	if c.Count <= 0 || c.Count > MaxCount {
		return errInvalid("count must be 1 to %d", MaxCount)
	}
	if float64(c.Count)/c.RatePerS > MaxSeconds {
		// ingest replays inside one push request, so a run must finish
		// within the lab.runs push ack deadline (600 s).
		return errInvalid("count / rate_per_s must be at most %d seconds", MaxSeconds)
	}
	for w, f := range c.Faults {
		switch f.Kind {
		case "delay":
			if f.DelayMS <= 0 || f.DelayMS > 10000 {
				return errInvalid("fault %s: delay_ms must be 1 to 10000", w)
			}
		case "unavailable", "none":
		default:
			return errInvalid("fault %s: kind must be delay, unavailable or none", w)
		}
	}
	return nil
}

func newID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// Create writes runs/{id} as pending, applies the faults, then publishes the
// replay request. Faults go first so the first event already sees them.
func (l *Lab) Create(ctx context.Context, cfg store.RunConfig) (store.Run, error) {
	if err := validate(cfg); err != nil {
		return store.Run{}, err
	}
	r := store.Run{ID: newID(), Config: cfg, Status: "pending", StartedAt: l.now().UTC(),
		Results: store.RunResults{Histograms: map[string][]int64{}, PerHopMS: map[string]store.HopStat{}}}
	if err := l.Store.CreateRun(ctx, r); err != nil {
		return r, err
	}
	for w, f := range cfg.Faults {
		if err := l.Faults.SetFault(ctx, w, f); err != nil {
			l.finish(context.WithoutCancel(ctx), &r)
			return r, fmt.Errorf("set fault on %s: %w", w, err)
		}
	}
	msg, _ := json.Marshal(map[string]any{"run_id": r.ID, "mode": cfg.Mode, "k": cfg.K, "rate_per_s": cfg.RatePerS, "count": cfg.Count})
	if err := l.Pub.Publish(ctx, msg); err != nil {
		l.finish(context.WithoutCancel(ctx), &r)
		return r, fmt.Errorf("publish lab.runs: %w", err)
	}
	l.mu.Lock()
	if l.runs == nil {
		l.runs = map[string]*state{}
	}
	l.runs[r.ID] = &state{run: r, seen: map[string]bool{}}
	l.mu.Unlock()
	return r, nil
}

// finish marks a run done and clears every fault it set (the router never
// learns the event count, so only the api knows when a run is over).
func (l *Lab) finish(ctx context.Context, r *store.Run) {
	t := l.now().UTC()
	r.Status, r.FinishedAt = "done", &t
	for w, f := range r.Config.Faults {
		if f.Kind == "none" {
			continue
		}
		if err := l.Faults.SetFault(ctx, w, store.Fault{Kind: "none"}); err != nil {
			slog.Error("clear fault", "run_id", r.ID, "worker", w, "err", err)
		}
	}
	if err := l.Store.PutRun(ctx, *r); err != nil {
		slog.Error("save finished run", "run_id", r.ID, "err", err)
	}
}

func (l *Lab) state(ctx context.Context, id string) (*state, error) {
	l.mu.Lock()
	st, ok := l.runs[id]
	l.mu.Unlock()
	if ok {
		return st, nil
	}
	// Not in memory (api restarted): resume from the stored histograms. The
	// seen-set is lost, so a redelivery that straddles a restart can count twice.
	r, err := l.Store.GetRun(ctx, id)
	if err != nil {
		return nil, err
	}
	if r.Results.Histograms == nil {
		r.Results.Histograms = map[string][]int64{}
	}
	st = &state{run: r, seen: map[string]bool{}, lastFlush: l.now()}
	l.mu.Lock()
	if l.runs == nil {
		l.runs = map[string]*state{}
	}
	if cur, ok := l.runs[id]; ok {
		st = cur
	} else {
		l.runs[id] = st
	}
	l.mu.Unlock()
	return st, nil
}

// Hop names in per_hop_ms; "end_to_end" is published → delivered and feeds p50/p95/p99_ms.
var hops = []string{"published_embedded", "embedded_routed", "routed_matched", "matched_delivered", "end_to_end"}

func parse(s string) (time.Time, bool) {
	t, err := time.Parse(time.RFC3339Nano, s)
	return t, err == nil
}

// Record folds one Lab-run Matches message into its run. Redeliveries of the
// same event are ignored. It never returns a transient error for an unknown
// run: that message can never succeed.
func (l *Lab) Record(ctx context.Context, m core.Matches) error {
	st, err := l.state(ctx, m.Run.RunID)
	if errors.Is(err, store.ErrNotFound) {
		return core.PermanentError{Err: fmt.Errorf("unknown run %s", m.Run.RunID)}
	}
	if err != nil {
		return err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	r := &st.run
	if r.Status == "done" || st.seen[m.EventID] {
		return nil
	}
	st.seen[m.EventID] = true
	now := l.now().UTC()
	res := &r.Results
	times := []string{m.Trace.PublishedAt, m.Trace.EmbeddedAt, m.Trace.RoutedAt, m.Trace.MatchedAt, now.Format(time.RFC3339Nano)}
	for i := 0; i < 4; i++ {
		a, okA := parse(times[i])
		b, okB := parse(times[i+1])
		if okA && okB {
			observe(res.Histograms, hops[i], b.Sub(a))
		}
	}
	if pub, ok := parse(m.Trace.PublishedAt); ok {
		observe(res.Histograms, "end_to_end", now.Sub(pub))
		if first, ok := parse(res.FirstPub); !ok || pub.Before(first) {
			res.FirstPub = pub.UTC().Format(time.RFC3339Nano)
		}
	}
	res.LastDeliv = now.Format(time.RFC3339Nano)
	res.Events++
	res.MsgsTotal += int64(len(m.Route.Calls))
	if m.RecallVsExact != nil {
		res.RecallSum += *m.RecallVsExact
		res.RecallN++
	}
	if m.Route.Degraded {
		res.DegradedEvents++
	}
	summarise(res)
	r.Status = "running"

	if res.Events >= r.Config.Count {
		l.finish(ctx, r)
		return nil
	}
	if now.Sub(st.lastFlush) >= flushEvery {
		// Flushing at most once a second keeps runs/{id} under Firestore's
		// sustained one-write-per-second per document.
		st.lastFlush = now
		if err := l.Store.PutRun(ctx, *r); err != nil {
			return err
		}
	}
	return nil
}

// Get returns a run, closing it first if it has gone idle.
func (l *Lab) Get(ctx context.Context, id string) (store.Run, error) {
	l.mu.Lock()
	st, ok := l.runs[id]
	l.mu.Unlock()
	if !ok {
		r, err := l.Store.GetRun(ctx, id)
		if errors.Is(err, store.ErrNotFound) {
			return r, &core.Error{Code: "not_found", Message: "run " + id + " not found"}
		}
		return r, err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	last, ok := parse(st.run.Results.LastDeliv)
	if !ok {
		last = st.run.StartedAt
	}
	if st.run.Status != "done" && l.now().Sub(last) > idleTimeout {
		l.finish(ctx, &st.run)
	} else if st.run.Status != "done" {
		_ = l.Store.PutRun(ctx, st.run) // bring the stored copy up to date for listeners
	}
	return st.run, nil
}

func (l *Lab) List(ctx context.Context) ([]store.Run, error) { return l.Store.ListRuns(ctx, 50) }

// --- histograms: log-spaced buckets over microseconds, 5% wide, so any
// percentile is within about 2.5% and runs merge by adding counts.

const (
	growth   = 1.05
	nBuckets = 400 // 1.05^400 µs ≈ 3e8 µs = 5 min
)

func bucket(d time.Duration) int {
	us := float64(d.Microseconds())
	if us < 1 {
		return 0
	}
	b := int(math.Log(us) / math.Log(growth))
	if b >= nBuckets {
		b = nBuckets - 1
	}
	return b
}

func observe(h map[string][]int64, name string, d time.Duration) {
	if d < 0 {
		d = 0 // clock skew between services; count it rather than drop it
	}
	if len(h[name]) != nBuckets {
		h[name] = make([]int64, nBuckets)
	}
	h[name][bucket(d)]++
}

// Percentile returns the q-quantile in ms from a bucket histogram, using the
// geometric middle of the bucket that holds it.
func Percentile(h []int64, q float64) float64 {
	var total int64
	for _, c := range h {
		total += c
	}
	if total == 0 {
		return 0
	}
	rank := int64(math.Ceil(q * float64(total)))
	if rank < 1 {
		rank = 1
	}
	var cum int64
	for i, c := range h {
		cum += c
		if cum >= rank {
			return math.Pow(growth, float64(i)+0.5) / 1000
		}
	}
	return 0
}

func round(x float64) float64 { return math.Round(x*100) / 100 }

func summarise(res *store.RunResults) {
	if res.PerHopMS == nil {
		res.PerHopMS = map[string]store.HopStat{}
	}
	for _, name := range hops {
		if h := res.Histograms[name]; len(h) > 0 {
			res.PerHopMS[name] = store.HopStat{P50: round(Percentile(h, 0.5)), P95: round(Percentile(h, 0.95)), P99: round(Percentile(h, 0.99))}
		}
	}
	e := res.PerHopMS["end_to_end"]
	res.P50MS, res.P95MS, res.P99MS = e.P50, e.P95, e.P99
	if res.Events > 0 {
		res.MsgsPerEvent = round(float64(res.MsgsTotal) / float64(res.Events))
	}
	if res.RecallN > 0 {
		r := res.RecallSum / float64(res.RecallN)
		res.RecallVsExact = &r
	}
	a, okA := parse(res.FirstPub)
	b, okB := parse(res.LastDeliv)
	if okA && okB && b.After(a) {
		res.ThroughputPerS = round(float64(res.Events) / b.Sub(a).Seconds())
	}
}
