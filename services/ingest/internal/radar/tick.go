// Package radar runs the Job Radar poll: on each tick it picks the sources
// that are due, fetches them politely and hands each listing to the pipeline
// that publishes job Events.
package radar

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"sort"
	"time"

	"github.com/esharif20/wavelength/services/ingest/internal/fetch"
	"github.com/esharif20/wavelength/services/ingest/internal/jobs"
	"github.com/esharif20/wavelength/services/ingest/internal/pipeline"
	"github.com/esharif20/wavelength/services/ingest/internal/sources"
)

// CompanyRow is the part of companies/{id} the poll needs.
type CompanyRow struct {
	ID      string
	Name    string
	ATSType string
	ATSSlug string
	Sponsor *bool
	// Fast is a board someone watches or one learned from the baselines
	// (JR-39): it is polled every FastInterval to beat daily alert emails.
	Fast bool
}

// FastInterval is the poll interval of a Fast board. Conditional GETs make
// an unchanged board a 304 with no body, so the extra polls cost little.
const FastInterval = 5 * time.Minute

// ErrorRetry is how soon a failed poll is tried again, doubling per failure in
// a row up to the source's own interval. A failed poll used to wait a whole
// interval: Workable's feed (24 h) timed out on 2026-12-04 15:47 and would next
// have run a day later. The source breaker still governs repeated failures.
const ErrorRetry = time.Hour

func retryAfter(fails int, every time.Duration) time.Duration {
	if fails < 1 {
		fails = 1
	}
	d := ErrorRetry << min(fails-1, 10)
	if d <= 0 || d > every {
		return every
	}
	return d
}

// rateLimitLadder is how long a host that answered 429 is left alone: 1 h, 4 h, 12 h, then a day for every 429 after
// that. A longer Retry-After from the host wins; a shorter one never shortens a step. The hourly fault retry above
// does not apply: a host that does not want us gets one polite retry per step.
var rateLimitLadder = []time.Duration{time.Hour, 4 * time.Hour, 12 * time.Hour, 24 * time.Hour}

func rateLimitedAfter(fails int, hostAsked time.Duration) time.Duration {
	fails = max(fails, 1)
	// Retry-After beyond a day is read as a day: the longest step, and the longest hold the tick keeps (the old rule
	// stored a week, which this must not extend on already stored states).
	day := rateLimitLadder[len(rateLimitLadder)-1]
	return max(rateLimitLadder[min(fails, len(rateLimitLadder))-1], min(hostAsked, day))
}

// SilentAfter is how long a source may go without a good poll before its next failed poll logs a warning.
const SilentAfter = 6 * time.Hour

func interval(kind string, fast bool) time.Duration {
	if fast && kind != sources.Workable && kind != sources.HNHiring {
		return FastInterval
	}
	return Intervals[kind]
}

// SourceState is ingest_sources/{source id}: validators and the last poll.
type SourceState struct {
	Validators fetch.Validators `firestore:"validators"`
	PolledAt   time.Time        `firestore:"polled_at"`
	Error      string           `firestore:"error"`
	// Outcome of the last poll for the sweep panel: "unchanged" (304 or
	// nothing new), "published" with Published Events, or "error".
	Outcome   string `firestore:"outcome"`
	Published int    `firestore:"published"`
	// The last poll's published events by lifecycle, and the closes the
	// breaker held (pipeline.HeldError); all 0 for an unchanged poll.
	Opened    int       `firestore:"opened"`
	Closed    int       `firestore:"closed"`
	Edited    int       `firestore:"edited"`
	Refreshed int       `firestore:"refreshed"`
	Held      int       `firestore:"held"`
	NextDueAt time.Time `firestore:"next_due_at"`
	// CloseShares are the closed share of open jobs in the source's last
	// complete polls, newest last: the breaker's limit is derived from
	// them (closeLimit).
	CloseShares []float64 `firestore:"close_shares,omitempty"`
	// ReleaseHold, set by hand on a held source, lets its next poll
	// through the breaker once (a genuine mass close); the tick clears it.
	ReleaseHold bool `firestore:"release_hold,omitempty"`
	// LevelV is the pipeline.LevelVersion this source was last read in full under. Below it, the source is
	// polled once without validators (a 304 would skip every unchanged job), then LevelV is set: the archive
	// learns inferred levels by itself, spread over ticks by the budget.
	LevelV int `firestore:"level_v"`
	// Signal marks a signal source (news feed, YC directory, Companies House, GitHub): it lists no jobs, so 0 jobs
	// is its normal state, not a broken poll.
	Signal bool `firestore:"signal,omitempty"`
	Health
}

// Breaker limits (pipeline.HeldError). A poll may close up to 3x the
// largest share the source closed in its last closeHistory polls, within
// [MinCloseLimit, DefaultCloseLimit]; with no history, DefaultCloseLimit.
const (
	DefaultCloseLimit = 0.5
	MinCloseLimit     = 0.1
	closeHistory      = 10
)

func closeLimit(st SourceState) float64 {
	if st.ReleaseHold {
		return 0 // off for this poll
	}
	if len(st.CloseShares) == 0 {
		return DefaultCloseLimit
	}
	return min(max(3*slices.Max(st.CloseShares), MinCloseLimit), DefaultCloseLimit)
}

// Store is what the tick reads and writes besides the events docs.
type Store interface {
	// PollableCompanies are companies with an ATS board that someone watches
	// or that the seed tagged as tech.
	PollableCompanies(ctx context.Context) ([]CompanyRow, error)
	SourceStates(ctx context.Context, ids []string) (map[string]SourceState, error)
	PutSourceState(ctx context.Context, id string, s SourceState) error
}

// Pipeline turns one fetched listing into published Events.
type Pipeline interface {
	Process(ctx context.Context, src sources.Source, res sources.Result, sponsor *bool) (published int, err error)
}

// Intervals per source kind. ATS boards answer 304 when unchanged, so polling
// them hourly is cheap; the Workable feed answers 429 to a second download
// within an hour and is one large file, and the HN thread changes slowly.
var Intervals = map[string]time.Duration{
	sources.Greenhouse:    time.Hour,
	sources.Lever:         time.Hour,
	sources.Ashby:         time.Hour,
	sources.WorkableBoard: time.Hour,
	// A Workday poll is up to 60 ad fetches, 10 s apart, on a cold start; later polls fetch only new ads.
	sources.Workday: 6 * time.Hour,
	// Careers sites without a JSON API: one page per job, so polled as
	// rarely as Workday; the sitemap's lastmod skips unchanged pages.
	sources.JSONLD:   6 * time.Hour,
	sources.Oracle:   6 * time.Hour,
	sources.Amazon:   6 * time.Hour,
	sources.Workable: 24 * time.Hour,
	sources.HNHiring: 6 * time.Hour,
}

// Ticker holds the dependencies of a tick.
type Ticker struct {
	Store    Store
	Getter   sources.Getter
	Pipeline Pipeline
	Now      func() time.Time
	// DLQ receives a source whose fetch or parse failed; nil turns it off.
	DLQ func(ctx context.Context, d DeadLetter) error
	// Raw keeps the postings of a poll that published something; nil
	// turns it off.
	Raw RawStore
	// Budget stops starting new sources once spent, so a tick finishes inside
	// the scheduler's request timeout; the rest are oldest-first next time.
	Budget time.Duration
}

// Result summarises a tick for the /tick response and logs.
type Result struct {
	Due         int `json:"due"`
	Polled      int `json:"polled"`
	NotModified int `json:"not_modified"`
	Published   int `json:"published"`
	Deferred    int `json:"deferred"`
	// Cost guard: events sent to the embedder this tick and how many a
	// country or field gate would have dropped (sources.PollReport.Gate).
	Embedded int      `json:"embedded"`
	NonGB    int      `json:"non_gb"`
	NonTech  int      `json:"non_tech"`
	Errors   []string `json:"errors,omitempty"`
}

type due struct {
	src     sources.Source
	state   SourceState
	sponsor *bool
}

// Tick polls every due source, oldest poll first. One source failing does not
// stop the others; its error is stored and it is retried on its interval.
func (t *Ticker) Tick(ctx context.Context) (Result, error) {
	start := t.Now()
	all, sponsors, fast, err := t.sources(ctx)
	if err != nil {
		return Result{}, err
	}
	ids := make([]string, len(all))
	for i, s := range all {
		ids[i] = s.ID
	}
	states, err := t.Store.SourceStates(ctx, ids)
	if err != nil {
		return Result{}, err
	}
	var list []due
	for _, s := range all {
		st := states[s.ID]
		// Due a whole interval after its last poll, or at its next_due_at if that is sooner (a failed poll's
		// retry, retryAfter; or an operator asking for a poll now).
		soon := !st.NextDueAt.IsZero() && !start.Before(st.NextDueAt) && st.NextDueAt.Sub(st.PolledAt) <= rateLimitLadder[len(rateLimitLadder)-1]
		// A board not yet read in full under this level version is due now, whatever its interval (feeds wait for
		// their own: they are polled without validators then).
		stale := st.LevelV < pipeline.LevelVersion && !isFeed(s)
		// A failed poll's back-off longer than the interval (the rate-limit ladder reaches a day, Workday's interval
		// is 6 h) holds: only next_due_at ends it.
		backoff := st.Outcome == "error" && st.NextDueAt.After(st.PolledAt.Add(interval(s.Kind, fast[s.ID]))) && start.Before(st.NextDueAt) && st.NextDueAt.Sub(st.PolledAt) <= rateLimitLadder[len(rateLimitLadder)-1]
		if (start.Sub(st.PolledAt) >= interval(s.Kind, fast[s.ID]) || soon || stale) && !backoff && !st.Health.Shut(start) {
			list = append(list, due{src: s, state: st, sponsor: sponsors[s.ID]})
		}
	}
	// Oldest poll first, but per-company boards before the big feeds: the
	// Workable feed (about 870 MB) can take the whole request, and on a
	// cold sweep, when everything is equally old, it went first and the
	// boards were never polled (e2e F9). A feed still runs every tick it is
	// due, after the boards; one overdue by twice its interval (the boards
	// filled the budget) goes back to oldest-first so it cannot starve.
	// A feed whose next_due_at comes before polled_at + interval was asked for (a failed poll's retry, or an
	// operator's "poll now") and goes first: oldest-first is not enough, as never-polled boards (Workday cold
	// starts) are older than any feed and fill the budget. Boards' retries keep their oldest-first place, or a
	// failing Workday cold start would take the front of every tick.
	asked := func(d due) bool {
		return !d.state.NextDueAt.IsZero() && d.state.NextDueAt.Before(d.state.PolledAt.Add(interval(d.src.Kind, false)))
	}
	last := func(d due) bool {
		return isFeed(d.src) && (d.state.PolledAt.IsZero() || start.Sub(d.state.PolledAt) < 2*interval(d.src.Kind, false))
	}
	tier := func(d due) int {
		switch {
		case isFeed(d.src) && asked(d):
			return 0
		case last(d):
			return 2
		}
		return 1
	}
	sort.SliceStable(list, func(i, j int) bool {
		if ti, tj := tier(list[i]), tier(list[j]); ti != tj {
			return ti < tj
		}
		return list[i].state.PolledAt.Before(list[j].state.PolledAt)
	})
	res := Result{Due: len(list)}
	for i, d := range list {
		if t.Budget > 0 && t.Now().Sub(start) >= t.Budget {
			res.Deferred = len(list) - i
			break
		}
		st, out := t.poll(ctx, d, fast[d.src.ID])
		res.Published += out.published
		res.Embedded += out.rep.Embedded
		res.NonGB += out.rep.NonGB
		res.NonTech += out.rep.NonTech
		switch {
		case out.notModified:
			res.NotModified++
		case out.err != nil:
			res.Errors = append(res.Errors, d.src.ID+": "+out.err.Error())
			if out.polled {
				res.Polled++
			}
		default:
			res.Polled++
		}
		// Saved even past the request deadline: a source whose poll ran out
		// of time must still be marked polled, or it stays oldest and goes
		// first again every tick.
		if err := t.Store.PutSourceState(context.WithoutCancel(ctx), d.src.ID, st); err != nil {
			slog.Error("put source state", "source", d.src.ID, "err", err)
		}
		if ctx.Err() != nil {
			return res, ctx.Err()
		}
	}
	return res, nil
}

// pollOut is one source's poll as the tick counts it.
type pollOut struct {
	polled, notModified bool
	published, roles    int
	err                 error
	rep                 sources.PollReport
}

// poll fetches one source and hands it to the pipeline, behind the close
// breaker, and returns the state to store. It does not store it.
func (t *Ticker) poll(ctx context.Context, d due, fast bool) (st SourceState, out pollOut) {
	polled := t.Now()
	st = SourceState{Validators: d.state.Validators, PolledAt: polled, Outcome: "unchanged",
		NextDueAt:   polled.Add(interval(d.src.Kind, fast)),
		CloseShares: d.state.CloseShares, ReleaseHold: d.state.ReleaseHold, LevelV: d.state.LevelV, Health: d.state.Health}
	// Below the current level version the poll asks for the whole listing: with validators, a board that has not
	// changed answers 304 and its open jobs are never read again.
	validators := d.state.Validators
	if d.state.LevelV < pipeline.LevelVersion {
		validators = fetch.Validators{}
	}
	fr, err := sources.Fetch(ctx, t.Getter, d.src, validators, t.Now())
	latency := t.Now().Sub(polled)
	defer func() {
		// A held poll is the close breaker doing its job, not a failing source.
		ok := out.err == nil || st.Outcome == "held"
		st.Health.Record(ok, latency, out.roles, out.notModified, st.Opened, st.Closed, interval(d.src.Kind, fast), t.Now())
		if out.err != nil && st.Outcome == "error" {
			st.NextDueAt = polled.Add(retryAfter(st.Health.Fails, interval(d.src.Kind, fast)))
			if errors.Is(out.err, fetch.ErrRateLimited) {
				st.NextDueAt = polled.Add(rateLimitedAfter(st.Health.Fails, fetch.RetryAfterOf(out.err)))
				// The ladder is the cool-off; the breaker (interval-long, 6 h to a day) would only lengthen it.
				st.Health.Breaker, st.Health.Until = "", time.Time{}
			}
		}
		// One clear line when a source has had no good poll for SilentAfter and this poll failed too. A source that
		// is only quiet (a 304, nothing new) polls fine and never reaches here.
		// A source that has never read (a new board that fails from the start) says so from its second failure.
		if lg := st.Health.LastGoodAt; !ok && ((!lg.IsZero() && t.Now().Sub(lg) > SilentAfter) || (lg.IsZero() && st.Health.Fails >= 2)) {
			since := "never"
			if !lg.IsZero() {
				since = lg.Format(time.RFC3339)
			}
			slog.Warn("source silent", "source", d.src.ID, "last_good", since, "fails", st.Health.Fails, "error", out.err.Error())
		}
		if !ok && t.DLQ != nil {
			dl := DeadLetter{SourceID: d.src.ID, Kind: d.src.Kind, Slug: d.src.Slug, Error: out.err.Error(), Fails: st.Fails, At: polled}
			if err := t.DLQ(context.WithoutCancel(ctx), dl); err != nil {
				slog.Error("dead letter", "source", d.src.ID, "err", err)
			}
		}
		if ok && t.Raw != nil && out.published > 0 && err == nil {
			if _, rerr := t.Raw.PutRaw(context.WithoutCancel(ctx), d.src.ID, polled, fr.Postings); rerr != nil {
				slog.Error("raw postings", "source", d.src.ID, "err", rerr)
			}
		}
	}()
	switch {
	case errors.Is(err, fetch.ErrNotModified):
		out.notModified = true
	case err != nil:
		st.Error, st.Outcome = err.Error(), "error"
		out.err = err
	default:
		out.polled = true
		out.roles = max(len(fr.Postings), fr.Listed)
		fr.FirstPoll = d.state.PolledAt.IsZero()
		fr.CloseLimit = closeLimit(d.state)
		rep := &sources.PollReport{}
		fr.Report = rep
		st.ReleaseHold = false // used by this poll
		n, perr := t.Pipeline.Process(ctx, d.src, fr, d.sponsor)
		out.published = n
		out.rep = *rep
		st.Opened, st.Closed, st.Edited, st.Refreshed, st.Held = rep.Opened, rep.Closed, rep.Edited, rep.Refreshed, rep.Held
		if st.Published = n; n > 0 {
			st.Outcome = "published"
		}
		var held *pipeline.HeldError
		if errors.As(perr, &held) {
			// Nothing was published or stored; the old validators make
			// the next poll fetch the listing again (and hold again
			// until it looks normal or a human sets release_hold).
			st.Error, st.Outcome, st.Held = perr.Error(), "held", held.Closes
			out.err = perr
			slog.Error("source held by the close breaker", "source", d.src.ID, "closes", held.Closes, "open", held.Open, "limit", held.Limit)
			return st, out
		}
		if perr == nil && fr.Complete && rep.Open > 0 {
			st.CloseShares = append(st.CloseShares, float64(rep.Closes)/float64(rep.Open))
			if len(st.CloseShares) > closeHistory {
				st.CloseShares = st.CloseShares[len(st.CloseShares)-closeHistory:]
			}
		}
		if perr != nil {
			// Keep the old validators so the next poll fetches the
			// listing again instead of getting a 304 for it.
			st.Error, st.Outcome = perr.Error(), "error"
			out.err = perr
			return st, out
		}
		st.Validators = fr.Validators
		st.LevelV = pipeline.LevelVersion // read in full and processed; an error or a held poll leaves it for the next try
	}
	return st, out
}

// Polled is one board polled at once (PollOne).
type Polled struct {
	// Roles is how many open postings the board listed; Published how many
	// events the poll sent (all of them on a board new to the radar).
	Roles     int    `json:"roles"`
	Published int    `json:"published"`
	Outcome   string `json:"outcome"`
}

// PollOne polls one company's board now, through the same fetch, pipeline
// and breaker as a tick, and stores its state so the next tick sees it as
// just polled. For a board found by discovery: its jobs reach search
// without waiting for the next tick. Workable boards arrive through the
// feed, so they are not polled here.
func (t *Ticker) PollOne(ctx context.Context, c CompanyRow) (Polled, error) {
	if _, ok := Intervals[c.ATSType]; !ok || c.ATSType == sources.Workable || c.ATSSlug == "" {
		return Polled{Outcome: "not_polled"}, nil
	}
	src := sources.Board(c.ATSType, c.ATSSlug, jobs.Company{ID: c.ID, Name: c.Name})
	states, err := t.Store.SourceStates(ctx, []string{src.ID})
	if err != nil {
		return Polled{}, err
	}
	st, out := t.poll(ctx, due{src: src, state: states[src.ID], sponsor: c.Sponsor}, c.Fast)
	if err := t.Store.PutSourceState(context.WithoutCancel(ctx), src.ID, st); err != nil {
		slog.Error("put source state", "source", src.ID, "err", err)
	}
	return Polled{Roles: out.roles, Published: out.published, Outcome: st.Outcome}, out.err
}

func (t *Ticker) sources(ctx context.Context) ([]sources.Source, map[string]*bool, map[string]bool, error) {
	cs, err := t.Store.PollableCompanies(ctx)
	if err != nil {
		return nil, nil, nil, err
	}
	fast := map[string]bool{}
	out := []sources.Source{sources.WorkableFeed(), sources.HNThread()}
	sponsors := map[string]*bool{}
	seen := map[string]bool{}
	for _, c := range cs {
		if _, ok := Intervals[c.ATSType]; !ok || c.ATSType == sources.Workable || c.ATSSlug == "" {
			// Workable companies arrive through the feed, not per board.
			continue
		}
		s := sources.Board(c.ATSType, c.ATSSlug, jobs.Company{ID: c.ID, Name: c.Name})
		if seen[s.ID] {
			continue
		}
		seen[s.ID] = true
		sponsors[s.ID] = c.Sponsor
		fast[s.ID] = c.Fast
		out = append(out, s)
	}
	return out, sponsors, fast, nil
}

// isFeed reports a source that is one large shared listing (the Workable
// feed, the HN thread) rather than one company's board.
func isFeed(s sources.Source) bool {
	return s.ID == sources.WorkableFeed().ID || s.ID == sources.HNThread().ID
}
