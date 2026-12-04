package radar

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/esharif20/wavelength/services/ingest/internal/fetch"
	"github.com/esharif20/wavelength/services/ingest/internal/sources"
)

// failWorkable fails the Workable feed (as its body timed out on 2026-12-04)
// and records the budget the request carried.
type failWorkable struct {
	rewrite
	fail   *bool
	budget *time.Duration
}

func (f failWorkable) Get(ctx context.Context, u string, v fetch.Validators) (*fetch.Response, error) {
	if u == sources.WorkableFeed().URL {
		if d, ok := fetch.Budget(ctx); ok {
			*f.budget = d
		}
		if *f.fail {
			return nil, errors.New("context deadline exceeded (Client.Timeout or context cancellation while reading body)")
		}
	}
	return f.rewrite.Get(ctx, u, v)
}

// A failed poll is tried again in an hour, then two, not a whole interval
// later (Workable's is 24 h); a good poll goes back to the interval.
func TestFailedPollRetriesSoonThenBacksOff(t *testing.T) {
	tk, st, _, now := setup(t)
	fail, budget := true, time.Duration(0)
	tk.Getter = failWorkable{tk.Getter.(rewrite), &fail, &budget}
	if _, err := tk.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	ws := st.states["workable:feed"]
	if ws.Outcome != "error" || !ws.NextDueAt.Equal(now.Add(ErrorRetry)) {
		t.Fatalf("after one failure %+v", ws)
	}
	if budget != sources.WorkableBudget {
		t.Fatalf("the feed's request carried budget %v", budget)
	}
	*now = now.Add(ErrorRetry)
	tk.Tick(context.Background())
	if ws := st.states["workable:feed"]; !ws.NextDueAt.Equal(now.Add(2 * ErrorRetry)) {
		t.Fatalf("after two failures due %v, want %v", ws.NextDueAt, now.Add(2*ErrorRetry))
	}
	fail = false
	*now = now.Add(2 * ErrorRetry)
	tk.Tick(context.Background())
	if ws := st.states["workable:feed"]; ws.Outcome == "error" || !ws.NextDueAt.Equal(now.Add(Intervals[sources.Workable])) {
		t.Fatalf("after a good poll %+v", ws)
	}
}

func TestRetryAfterIsCappedByTheInterval(t *testing.T) {
	for _, c := range []struct {
		fails int
		every time.Duration
		want  time.Duration
	}{{1, 24 * time.Hour, time.Hour}, {3, 24 * time.Hour, 4 * time.Hour}, {6, 24 * time.Hour, 24 * time.Hour}, {1, time.Hour, time.Hour}, {2, time.Hour, time.Hour}, {0, 6 * time.Hour, time.Hour}} {
		if got := retryAfter(c.fails, c.every); got != c.want {
			t.Fatalf("retryAfter(%d, %v) = %v, want %v", c.fails, c.every, got, c.want)
		}
	}
}

// next_due_at set to now (a retry, or an operator asking for a poll) makes a
// source due before its interval has passed.
func TestNextDueAtNowMakesTheFeedDue(t *testing.T) {
	tk, st, _, now := setup(t)
	tk.Tick(context.Background())
	feed := sources.WorkableFeed().ID
	*now = now.Add(2 * time.Hour)
	if res, _ := tk.Tick(context.Background()); st.states[feed].PolledAt.After(now.Add(-time.Minute)) {
		t.Fatalf("feed polled before its 24 h: %+v", res)
	}
	s := st.states[feed]
	s.NextDueAt = *now
	st.states[feed] = s
	*now = now.Add(time.Minute)
	tk.Tick(context.Background())
	if !st.states[feed].PolledAt.Equal(*now) {
		t.Fatalf("feed not polled at next_due_at: %+v", st.states[feed])
	}
}

// A feed whose next_due_at was asked for (before polled_at + interval) goes
// first, so due boards filling the budget cannot defer it every tick.
func TestAskedFeedIsNotDeferredBehindBoards(t *testing.T) {
	tk, st, _, now := setup(t)
	feed := sources.WorkableFeed().ID
	polled := now.Add(-2 * time.Hour)
	st.states[feed] = SourceState{PolledAt: polled, NextDueAt: now.Add(-time.Minute)}
	for _, id := range []string{"greenhouse:gocardless", "lever:palantir", "ashby:synthesia", sources.HNThread().ID} {
		st.states[id] = SourceState{PolledAt: now.Add(-3 * time.Hour)} // due, and older than the feed
	}
	calls := 0
	tk.Now = func() time.Time { calls++; return now.Add(time.Duration(calls) * time.Minute) }
	tk.Budget = 2 * time.Minute // room to start one source
	tk.Tick(context.Background())
	if !st.states[feed].PolledAt.After(*now) {
		t.Fatalf("asked-for feed deferred behind the boards: %+v", st.states[feed])
	}

	// Without the ask (next_due_at a full interval on) a due feed still goes after the boards.
	tk2, st2, _, now2 := setup(t)
	st2.states[feed] = SourceState{PolledAt: now2.Add(-25 * time.Hour), NextDueAt: now2.Add(-time.Hour)}
	for _, id := range []string{"greenhouse:gocardless", "lever:palantir", "ashby:synthesia", sources.HNThread().ID} {
		st2.states[id] = SourceState{PolledAt: now2.Add(-3 * time.Hour)}
	}
	calls = 0
	tk2.Now = func() time.Time { calls++; return now2.Add(time.Duration(calls) * time.Minute) }
	tk2.Budget = 2 * time.Minute
	tk2.Tick(context.Background())
	if st2.states[feed].PolledAt.After(*now2) {
		t.Fatal("a feed on its own schedule jumped the boards")
	}
}

// A board's error retry does not jump the queue: only feeds do.
func TestBoardRetryKeepsItsPlace(t *testing.T) {
	tk, st, _, now := setup(t)
	gh := "greenhouse:gocardless"
	st.states[gh] = SourceState{PolledAt: now.Add(-90 * time.Minute), NextDueAt: now.Add(-30 * time.Minute), Outcome: "error"}
	for _, id := range []string{"lever:palantir", "ashby:synthesia"} {
		st.states[id] = SourceState{PolledAt: now.Add(-3 * time.Hour)}
	}
	st.states[sources.WorkableFeed().ID] = SourceState{PolledAt: now.Add(-time.Hour), NextDueAt: now.Add(23 * time.Hour)}
	st.states[sources.HNThread().ID] = SourceState{PolledAt: now.Add(-time.Hour), NextDueAt: now.Add(23 * time.Hour)}
	calls := 0
	tk.Now = func() time.Time { calls++; return now.Add(time.Duration(calls) * time.Minute) }
	tk.Budget = 2 * time.Minute
	tk.Tick(context.Background())
	if st.states[gh].PolledAt.After(*now) {
		t.Fatal("a board's retry jumped older due boards")
	}
}
