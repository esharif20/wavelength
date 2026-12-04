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
