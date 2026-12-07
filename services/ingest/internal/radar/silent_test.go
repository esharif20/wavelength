package radar

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/esharif20/wavelength/services/ingest/internal/fetch"
	"github.com/esharif20/wavelength/services/ingest/internal/pipeline"
	"github.com/esharif20/wavelength/services/ingest/internal/sources"
)

// feedBroken makes the Workable feed fail with err, and every other source answer from the fixtures.
type feedBroken struct {
	rewrite
	err error
}

func (f feedBroken) Get(ctx context.Context, u string, v fetch.Validators) (*fetch.Response, error) {
	if u == sources.WorkableFeed().URL {
		return nil, f.err
	}
	return f.rewrite.Get(ctx, u, v)
}

func captureLog(t *testing.T) *bytes.Buffer {
	var buf bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelInfo})))
	t.Cleanup(func() { slog.SetDefault(old) })
	return &buf
}

// search-health-1206: a source whose polls fail while its last good poll is over 6 h old says so in one warning line;
// one that is only quiet (nothing new, or a recent good poll before a failure) does not.
func TestSourceWithoutAGoodPollForSixHoursWarnsOnce(t *testing.T) {
	tk, st, _, now := setup(t)
	feed := sources.WorkableFeed().ID
	tk.Getter = feedBroken{tk.Getter.(rewrite), errors.New("context deadline exceeded")}
	st.states[feed] = SourceState{PolledAt: now.Add(-25 * time.Hour), Health: Health{LastGoodAt: now.Add(-30 * time.Hour), Fails: 1}}
	buf := captureLog(t)
	if _, err := tk.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, l := range strings.Split(buf.String(), "\n") {
		if strings.Contains(l, "source silent") {
			lines = append(lines, l)
		}
	}
	if len(lines) != 1 || !strings.Contains(lines[0], "level=WARN") || !strings.Contains(lines[0], feed) || !strings.Contains(lines[0], "context deadline exceeded") {
		t.Fatalf("want one warning naming the source and the error, got %q", lines)
	}
	// A failure soon after a good poll is not silence yet.
	tk2, st2, _, now2 := setup(t)
	tk2.Getter = feedBroken{tk2.Getter.(rewrite), errors.New("boom")}
	st2.states[feed] = SourceState{PolledAt: now2.Add(-25 * time.Hour), Health: Health{LastGoodAt: now2.Add(-2 * time.Hour)}}
	buf2 := captureLog(t)
	tk2.Tick(context.Background())
	if strings.Contains(buf2.String(), "source silent") {
		t.Fatalf("warned after only 2 h: %s", buf2)
	}
	// A source that has never read warns from its second failure in a row.
	tk4, st4, _, now4 := setup(t)
	tk4.Getter = feedBroken{tk4.Getter.(rewrite), errors.New("boom")}
	st4.states[feed] = SourceState{PolledAt: now4.Add(-25 * time.Hour), Health: Health{Fails: 1}}
	buf4 := captureLog(t)
	tk4.Tick(context.Background())
	if !strings.Contains(buf4.String(), "source silent") || !strings.Contains(buf4.String(), "last_good=never") {
		t.Fatalf("no warning for a source that never read: %s", buf4)
	}
	// Healthy sources, quiet or not, never warn.
	tk3, _, _, _ := setup(t)
	buf3 := captureLog(t)
	tk3.Tick(context.Background())
	if strings.Contains(buf3.String(), "source silent") {
		t.Fatalf("warned on a healthy tick: %s", buf3)
	}
}

// A host that answers 429 is not asked again for 1 h, then 4 h, 12 h, then a day: one polite retry per step, never a
// loop (Workday's six tenants answered 429 from GCP on 2026-12-04, search-health-1206).
func TestRateLimitedSourceBacksOffOnALadder(t *testing.T) {
	tk, st, _, now := setup(t)
	feed := sources.WorkableFeed().ID
	tk.Getter = feedBroken{tk.Getter.(rewrite), fmt.Errorf("GET %s: %w", sources.WorkableFeed().URL, fetch.ErrRateLimited)}
	for fails, want := range []time.Duration{time.Hour, 4 * time.Hour, 12 * time.Hour, 24 * time.Hour, 24 * time.Hour} {
		tk.Tick(context.Background())
		s := st.states[feed]
		if s.Outcome != "error" || !s.NextDueAt.Equal(now.Add(want)) {
			t.Fatalf("after %d rate-limited polls next due %v, want %v (%+v)", fails+1, s.NextDueAt.Sub(*now), want, s)
		}
		*now = now.Add(want)
	}
}

// Retry-After longer than the ladder step wins; a shorter one never shortens the step.
func TestRateLimitedSourceHonoursRetryAfter(t *testing.T) {
	for _, c := range []struct{ after, want time.Duration }{{6 * time.Hour, 6 * time.Hour}, {time.Minute, time.Hour}} {
		tk, st, _, now := setup(t)
		feed := sources.WorkableFeed().ID
		err := fmt.Errorf("GET %s: %w", sources.WorkableFeed().URL, &fetch.RateLimitError{URL: sources.WorkableFeed().URL, RetryAfter: c.after})
		tk.Getter = feedBroken{tk.Getter.(rewrite), err}
		tk.Tick(context.Background())
		if got := st.states[feed].NextDueAt.Sub(*now); got != c.want {
			t.Fatalf("Retry-After %v: next due in %v, want %v", c.after, got, c.want)
		}
	}
}

// A rate-limit back-off longer than the source's interval holds: Workday's interval is 6 h but its ladder reaches a
// day, and the interval rule used to make the source due again after 6 h whatever next_due_at said.
func TestBackoffLongerThanIntervalHolds(t *testing.T) {
	tk, st, _, now := setup(t)
	id := "lever:palantir"
	held := SourceState{PolledAt: now.Add(-2 * time.Hour), Outcome: "error", NextDueAt: now.Add(10 * time.Hour), LevelV: pipeline.LevelVersion, Health: Health{Fails: 3}}
	st.states[id] = held
	if _, err := tk.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := st.states[id]; !got.PolledAt.Equal(held.PolledAt) {
		t.Fatalf("polled during back-off: %+v", got)
	}
	*now = now.Add(10 * time.Hour)
	if _, err := tk.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := st.states[id]; !got.PolledAt.Equal(*now) {
		t.Fatalf("not polled when the back-off ended: %+v", got)
	}
}
