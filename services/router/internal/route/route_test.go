package route

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"testing"
	"time"

	wavelengthv1 "github.com/esharif20/wavelength/gen/go/wavelength/v1"
)

func TestPlacementIsTopTwoRendezvous(t *testing.T) {
	p := placement(testShards, testWorkers)
	for s, reps := range p {
		if len(reps) != 2 || reps[0] == reps[1] {
			t.Fatalf("shard %s replicas %v", s, reps)
		}
	}
}

func TestExactMatchesBruteForce(t *testing.T) {
	f := newFixture(t, Config{})
	total := 0
	for i, v := range f.events {
		m, err := f.r.Route(context.Background(), labEvent("e", v, ModeExact, 0))
		if err != nil {
			t.Fatal(err)
		}
		if want := bruteForce(f.subs, v); !slices.Equal(ids(m.Matches), want) {
			t.Fatalf("event %d: got %v want %v", i, ids(m.Matches), want)
		}
		total += len(m.Matches)
		if len(m.Route.Calls) != 0 || m.Route.Mode != ModeExact || *m.RecallVsExact != 1 {
			t.Fatalf("exact route: %+v", m.Route)
		}
		if m.Trace["routed_at"] == "" || m.Trace["matched_at"] == "" || m.Trace["published_at"] == "" {
			t.Fatalf("trace: %v", m.Trace)
		}
	}
	if total == 0 {
		t.Fatal("fixture produced no matches; test proves nothing")
	}
}

func TestShardedEqualsExact(t *testing.T) {
	f := newFixture(t, Config{})
	for i, v := range f.events {
		m, err := f.r.Route(context.Background(), labEvent("e", v, ModeSharded, 0))
		if err != nil {
			t.Fatal(err)
		}
		if *m.RecallVsExact != 1 || *m.ExactCount != len(m.Matches) || m.Route.Degraded {
			t.Fatalf("event %d: recall %v exact %d found %d degraded %v", i, *m.RecallVsExact, *m.ExactCount, len(m.Matches), m.Route.Degraded)
		}
		if !slices.Equal(ids(m.Matches), bruteForce(f.subs, v)) {
			t.Fatalf("event %d: sharded differs from brute force", i)
		}
		// One primary call per worker. Hedges fire once the p95 of these fast
		// fakes is learnt, so which call wins a shard is a race: a primary
		// may answer (a losing hedge is cancelled) or a hedge may (the
		// primary is cancelled). Either way every shard must be answered by
		// an OK primary or a winning hedge, whatever the scheduling.
		primaries := 0
		answered := map[int32]bool{}
		for _, c := range m.Route.Calls {
			switch {
			case c.Role == RolePrimary && (c.Status == StatusOK || c.Status == StatusCancelled):
				primaries++
			case c.Role == RoleHedge && (c.Status == StatusHedged || c.Status == StatusCancelled):
			default:
				t.Fatalf("unexpected call %+v", c)
			}
			if c.Status == StatusOK || c.Status == StatusHedged {
				for _, sh := range c.Shards {
					answered[sh] = true
				}
			}
		}
		if primaries > len(testWorkers) || len(m.Route.Shards) != testShards || len(answered) != testShards {
			t.Fatalf("route %+v answered %d shards", m.Route, len(answered))
		}
	}
}

func TestKillingOneMatcherKeepsRecall(t *testing.T) {
	for _, dead := range testWorkers {
		t.Run(dead, func(t *testing.T) {
			f := newFixture(t, Config{})
			f.m.fault(dead, workerFault{unavailable: true})
			for i, v := range f.events {
				m, err := f.r.Route(context.Background(), labEvent("e", v, ModeSharded, 0))
				if err != nil {
					t.Fatal(err)
				}
				if *m.RecallVsExact != 1 || m.Route.Degraded {
					t.Fatalf("event %d: recall %v degraded %v", i, *m.RecallVsExact, m.Route.Degraded)
				}
				// Every shard the dead worker was asked for is answered by a
				// failover or hedge call to its other replica.
				var failed bool
				answered := map[int32]bool{}
				for _, c := range m.Route.Calls {
					failed = failed || (c.Worker == dead && c.Status == StatusUnavailable)
					if c.Status == StatusFailover || c.Status == StatusHedged {
						for _, s := range c.Shards {
							answered[s] = true
						}
					}
				}
				if !failed {
					t.Fatalf("event %d: no failed call to %s: %+v", i, dead, m.Route.Calls)
				}
				for _, c := range m.Route.Calls {
					for _, s := range c.Shards {
						if c.Worker == dead && c.Role == RolePrimary && !answered[s] {
							t.Fatalf("event %d: shard %d of %s not answered elsewhere: %+v", i, s, dead, m.Route.Calls)
						}
					}
				}
			}
		})
	}
}

func TestTimeoutFailsOver(t *testing.T) {
	// Hedge later than the deadline so the failover path, not the hedge, answers.
	f := newFixture(t, Config{Deadline: 30 * time.Millisecond, HedgeStart: time.Second})
	f.r.hedge = newHedgeDelay(time.Second, time.Second)
	f.m.fault("matcher-1", workerFault{delay: 200 * time.Millisecond})
	m, err := f.r.Route(context.Background(), labEvent("e", f.events[0], ModeSharded, 0))
	if err != nil {
		t.Fatal(err)
	}
	var timedOut bool
	for _, c := range m.Route.Calls {
		timedOut = timedOut || (c.Worker == "matcher-1" && c.Status == StatusTimeout)
	}
	if !timedOut || *m.RecallVsExact != 1 || m.Route.Degraded {
		t.Fatalf("calls %+v recall %v", m.Route.Calls, *m.RecallVsExact)
	}
}

func TestHedgeWinsOverSlowPrimary(t *testing.T) {
	f := newFixture(t, Config{Deadline: time.Second, HedgeStart: 20 * time.Millisecond})
	// Load the index first so the 0 -> 1 warm-up is not timed below.
	if _, err := f.r.Refresh(context.Background(), time.Now()); err != nil {
		t.Fatal(err)
	}
	f.m.fault("matcher-1", workerFault{delay: 300 * time.Millisecond})
	start := time.Now()
	m, err := f.r.Route(context.Background(), labEvent("e", f.events[0], ModeSharded, 0))
	if err != nil {
		t.Fatal(err)
	}
	if took := time.Since(start); took > 200*time.Millisecond {
		t.Fatalf("took %v; the hedge should answer well before the 300 ms primary", took)
	}
	var hedged, cancelled bool
	for _, c := range m.Route.Calls {
		hedged = hedged || (c.Role == RoleHedge && c.Status == StatusHedged)
		cancelled = cancelled || (c.Worker == "matcher-1" && c.Status == StatusCancelled)
	}
	if !hedged || !cancelled || *m.RecallVsExact != 1 || m.Route.Degraded {
		t.Fatalf("calls %+v recall %v", m.Route.Calls, *m.RecallVsExact)
	}
}

func TestDegradedOnlyWhenBothReplicasFail(t *testing.T) {
	f := newFixture(t, Config{})
	f.m.fault("matcher-0", workerFault{unavailable: true})
	f.m.fault("matcher-1", workerFault{unavailable: true})
	p := placement(testShards, testWorkers)
	lost := map[int32]bool{}
	for s := range int32(testShards) {
		reps := p[strconv.Itoa(int(s))]
		if !slices.Contains(reps, "matcher-2") {
			lost[s] = true
		}
	}
	if len(lost) == 0 {
		t.Skip("placement puts matcher-2 on every shard; nothing to lose")
	}
	m, err := f.r.Route(context.Background(), labEvent("e", f.events[0], ModeSharded, 0))
	if err != nil {
		t.Fatal(err)
	}
	if !m.Route.Degraded {
		t.Fatal("route not marked degraded")
	}
	for _, s := range bruteForce(f.subs, f.events[0]) {
		got := slices.Contains(ids(m.Matches), s)
		if lostShard := lost[shardOfTest(s)]; got == lostShard {
			t.Fatalf("sub %s: found=%v but its shard lost=%v", s, got, lostShard)
		}
	}
}

func TestBroadcastFansOutToEveryWorker(t *testing.T) {
	f := newFixture(t, Config{})
	m, err := f.r.Route(context.Background(), labEvent("e", f.events[1], ModeBroadcast, 0))
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Route.Calls) != 3 || *m.RecallVsExact != 1 || len(m.Matches) != *m.ExactCount {
		t.Fatalf("calls %d recall %v found %d exact %d", len(m.Route.Calls), *m.RecallVsExact, len(m.Matches), *m.ExactCount)
	}
}

func TestReadYourWritesAfterVersionBump(t *testing.T) {
	f := newFixture(t, Config{})
	ctx := context.Background()
	v := f.events[2]
	m, _ := f.r.Route(ctx, &Event{EventID: "e1", Vector: v})
	if m.IndexVersion != 1 || slices.Contains(ids(m.Matches), "steered") {
		t.Fatalf("v1: version %d", m.IndexVersion)
	}
	// PATCH: a new subscription steered onto the event's vector lands in v2.
	writeIndex(f.st, 2, append(f.subs, sub{id: "steered", th: 0.9, vec: v}))
	m, err := f.r.Route(ctx, &Event{EventID: "e2", Vector: v})
	if err != nil {
		t.Fatal(err)
	}
	if m.IndexVersion != 2 || !slices.Contains(ids(m.Matches), "steered") {
		t.Fatalf("v2: version %d matches %v", m.IndexVersion, ids(m.Matches))
	}
	if m.ExactCount != nil || m.RecallVsExact != nil {
		t.Fatal("non-Lab event carries Lab fields")
	}
}

func TestPermanentErrors(t *testing.T) {
	f := newFixture(t, Config{})
	cases := map[string]*Event{
		"short vector":        {EventID: "e", Vector: []float32{1, 0}},
		"unknown mode":        labEvent("e", f.events[0], "telepathy", 0),
		"nearest-k without k": labEvent("e", f.events[0], ModeNearestK, 0),
		"no partitions file":  labEvent("e", f.events[0], ModeBounded, 0),
	}
	for name, ev := range cases {
		if _, err := f.r.Route(context.Background(), ev); !errors.Is(err, ErrPermanent) {
			t.Errorf("%s: err = %v, want ErrPermanent", name, err)
		}
	}
}

func TestEmptyIndexRoutesToNothing(t *testing.T) {
	st := &memStore{objs: map[string][]byte{}}
	r := New(Config{}, st, newFakeMatchers(st))
	m, err := r.Route(context.Background(), &Event{EventID: "e", Vector: []float32{1, 0, 0}})
	if err != nil || len(m.Matches) != 0 || m.IndexVersion != 0 || len(m.Route.Calls) != 0 {
		t.Fatalf("%+v %v", m, err)
	}
}

func TestHedgeDelayIsP95(t *testing.T) {
	h := newHedgeDelay(50*time.Millisecond, 150*time.Millisecond)
	if h.delay() != 50*time.Millisecond {
		t.Fatal("start value not used before samples")
	}
	for i := 1; i <= 100; i++ {
		h.observe(time.Duration(i) * time.Millisecond)
	}
	if d := h.delay(); d != 95*time.Millisecond {
		t.Fatalf("p95 = %v, want 95ms", d)
	}
	for range 300 {
		h.observe(time.Second)
	}
	if d := h.delay(); d != 150*time.Millisecond {
		t.Fatalf("delay = %v, want capped at deadline", d)
	}
}

func TestFaultForwardedToWorker(t *testing.T) {
	f := newFixture(t, Config{})
	ctx := context.Background()
	if err := f.r.SetFault(ctx, "matcher-2", &wavelengthv1.FaultRequest{Kind: wavelengthv1.FaultRequest_KIND_DELAY, DelayMs: 100}); err != nil {
		t.Fatal(err)
	}
	if err := f.r.SetFault(ctx, "matcher-9", &wavelengthv1.FaultRequest{}); !errors.Is(err, ErrPermanent) {
		t.Fatalf("unknown worker: %v", err)
	}
	if !slices.Equal(f.m.set, []string{"matcher-2:KIND_DELAY:100"}) {
		t.Fatalf("forwarded %v", f.m.set)
	}
}

func TestFaultAppliedThenClearedRestoresPrimaryRoute(t *testing.T) {
	f := newFixture(t, Config{})
	ctx := context.Background()
	f.r.SetFault(ctx, "matcher-0", &wavelengthv1.FaultRequest{Kind: wavelengthv1.FaultRequest_KIND_UNAVAILABLE})
	m, _ := f.r.Route(ctx, labEvent("e", f.events[0], ModeSharded, 0))
	if *m.RecallVsExact != 1 || len(m.Route.Calls) <= 3 {
		t.Fatalf("faulted: calls %d recall %v", len(m.Route.Calls), *m.RecallVsExact)
	}
	f.r.SetFault(ctx, "matcher-0", &wavelengthv1.FaultRequest{Kind: wavelengthv1.FaultRequest_KIND_NONE})
	m, _ = f.r.Route(ctx, labEvent("e", f.events[0], ModeSharded, 0))
	for _, c := range m.Route.Calls {
		if c.Status != StatusOK {
			t.Fatalf("after clear: %+v", c)
		}
	}
}

func shardOfTest(id string) int32 { return int32(fnv64(id) % testShards) }

// The first event after a version bump must not degrade while matchers
// reload: a reload (here 180 ms) is longer than the Match deadline.
func TestFirstEventAfterVersionBumpWaitsForReload(t *testing.T) {
	f := newFixture(t, Config{})
	f.m.reloadDelay = 180 * time.Millisecond
	ctx := context.Background()
	// Warm v1 everywhere first.
	if _, err := f.r.Route(ctx, labEvent("e0", f.events[0], ModeSharded, 0)); err != nil {
		t.Fatal(err)
	}
	writeIndex(f.st, 2, append(f.subs, sub{id: "steered", th: 0.9, vec: f.events[1]}))
	m, err := f.r.Route(ctx, labEvent("e1", f.events[1], ModeSharded, 0))
	if err != nil {
		t.Fatal(err)
	}
	if m.IndexVersion != 2 || m.Route.Degraded || *m.RecallVsExact != 1 || !slices.Contains(ids(m.Matches), "steered") {
		t.Fatalf("version %d degraded %v recall %v calls %+v", m.IndexVersion, m.Route.Degraded, *m.RecallVsExact, m.Route.Calls)
	}
}
