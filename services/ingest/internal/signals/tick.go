package signals

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"sort"
	"sync"
	"time"

	"github.com/esharif20/wavelength/services/ingest/internal/fetch"
	"github.com/esharif20/wavelength/services/ingest/internal/radar"
	"github.com/esharif20/wavelength/services/ingest/internal/sources"
)

// Intervals per signal source. News feeds change through the day; the YC
// export is rebuilt daily; a company's filings and GitHub activity are
// read once a day per watched company.
var Intervals = map[string]time.Duration{
	"rss":    time.Hour,
	"yc":     24 * time.Hour,
	"ch":     24 * time.Hour,
	"github": 24 * time.Hour,
}

// Store is what the signal tick reads and writes. Source states share
// ingest_sources with the job boards, so the sweep panel shows both.
type Store interface {
	Watched(ctx context.Context) ([]Watched, error)
	SourceStates(ctx context.Context, ids []string) (map[string]radar.SourceState, error)
	PutSourceState(ctx context.Context, id string, s radar.SourceState) error
}

// Ticker polls the signal sources for watched companies.
type Ticker struct {
	Store  Store
	Getter sources.Getter
	// CH reads Companies House; nil until the API key is configured.
	CH   *CHClient
	Emit *Emitter
	Now  func() time.Time
}

// Result summarises a signal tick.
type Result struct {
	Due        int      `json:"due"`
	Polled     int      `json:"polled"`
	Signals    int      `json:"signals"`
	HiringSoon int      `json:"hiring_soon"`
	Deferred   int      `json:"deferred"`
	Errors     []string `json:"errors,omitempty"`
}

type job struct {
	id, kind string
	w        Watched // ch and github only
}

// Tick polls every due source, oldest first, and stops starting new ones
// at deadline. With nobody watching anything there is nothing to match,
// so nothing is fetched.
func (t *Ticker) Tick(ctx context.Context, deadline time.Time) (Result, error) {
	ws, err := t.Store.Watched(ctx)
	if err != nil || len(ws) == 0 {
		return Result{}, err
	}
	all := []job{{id: "rss:" + SrcSifted, kind: "rss"}, {id: "rss:" + SrcUKTN, kind: "rss"}, {id: "yc:directory", kind: "yc"}}
	for _, w := range ws {
		if w.CHNumber != "" && t.CH != nil {
			all = append(all, job{id: "ch:" + w.CHNumber, kind: "ch", w: w})
		}
		if w.GitHubOrg != "" {
			all = append(all, job{id: "github:" + w.GitHubOrg, kind: "github", w: w})
		}
	}
	ids := make([]string, len(all))
	for i, j := range all {
		ids[i] = j.id
	}
	states, err := t.Store.SourceStates(ctx, ids)
	if err != nil {
		return Result{}, err
	}
	now := t.Now()
	var due []job
	for _, j := range all {
		if now.Sub(states[j.id].PolledAt) >= Intervals[j.kind] {
			due = append(due, j)
		}
	}
	sort.SliceStable(due, func(a, b int) bool { return states[due[a].id].PolledAt.Before(states[due[b].id].PolledAt) })
	res := Result{Due: len(due)}
	m := NewMatcher(ws)
	for i, j := range due {
		if !deadline.IsZero() && !t.Now().Before(deadline) {
			res.Deferred = len(due) - i
			break
		}
		polled := t.Now()
		st := radar.SourceState{Validators: states[j.id].Validators, PolledAt: polled, Outcome: "unchanged",
			NextDueAt: polled.Add(Intervals[j.kind]), Signal: true, Health: states[j.id].Health}
		sigs, v, err := t.poll(ctx, j, ws, m, states[j.id].Validators)
		switch {
		case errors.Is(err, fetch.ErrNotModified):
		case err != nil:
			st.Error, st.Outcome = err.Error(), "error"
			res.Errors = append(res.Errors, j.id+": "+err.Error())
		default:
			res.Polled++
			st.Validators = v
			for _, s := range sigs {
				isNew, fired, err := t.Emit.Emit(ctx, s)
				if err != nil {
					// Keep the old validators so the next poll reads the
					// evidence again instead of a 304.
					st.Validators, st.Error, st.Outcome = states[j.id].Validators, err.Error(), "error"
					res.Errors = append(res.Errors, j.id+": "+err.Error())
					break
				}
				if isNew {
					res.Signals++
					st.Published++
				}
				if fired {
					res.HiringSoon++
				}
			}
			if st.Published > 0 && st.Outcome != "error" {
				st.Outcome = "published"
			}
		}
		// Jobs stays 0 (notModified keeps the count); the record sets last_good_at and the fail count.
		st.Health.Record(st.Outcome != "error", t.Now().Sub(polled), 0, true, 0, 0, Intervals[j.kind], t.Now())
		if err := t.Store.PutSourceState(ctx, j.id, st); err != nil {
			slog.Error("put signal source state", "source", j.id, "err", err)
		}
		if ctx.Err() != nil {
			return res, ctx.Err()
		}
	}
	return res, nil
}

func (t *Ticker) poll(ctx context.Context, j job, ws []Watched, m *Matcher, v fetch.Validators) ([]Signal, fetch.Validators, error) {
	switch j.kind {
	case "rss":
		src := j.id[len("rss:"):]
		resp, err := t.Getter.Get(ctx, Feeds[src], v)
		if err != nil {
			return nil, v, err
		}
		defer resp.Body.Close()
		items, err := ParseRSS(resp.Body)
		if err != nil {
			return nil, v, err
		}
		return RSSSignals(src, items, m), resp.Validators, nil
	case "yc":
		resp, err := t.Getter.Get(ctx, YCURL, v)
		if err != nil {
			return nil, v, err
		}
		defer resp.Body.Close()
		cs, err := ParseYC(resp.Body)
		if err != nil {
			return nil, v, err
		}
		return YCSignals(cs, ws), resp.Validators, nil
	case "ch":
		fs, err := t.CH.Filings(ctx, j.w.CHNumber)
		if err != nil {
			return nil, v, err
		}
		return CHSignals(j.w, fs), v, nil
	case "github":
		// Page 1 carries the validators; the older pages are read only
		// when it changed and is full.
		var times []time.Time
		var nv fetch.Validators
		for page := 1; page <= 3; page++ {
			pv := fetch.Validators{}
			if page == 1 {
				pv = v
			}
			resp, err := t.Getter.Get(ctx, GitHubEvents(j.w.GitHubOrg, page), pv)
			if err != nil {
				if page == 1 {
					return nil, v, err
				}
				break
			}
			ts, err := ParseGitHubEvents(resp.Body)
			resp.Body.Close()
			if err != nil {
				return nil, v, err
			}
			if page == 1 {
				nv = resp.Validators
			}
			times = append(times, ts...)
			if len(ts) < 100 {
				break
			}
		}
		now := t.Now()
		if spike, n, mean := Spike(times, now); spike {
			return []Signal{GitHubSignal(j.w, n, mean, now)}, nv, nil
		}
		return nil, nv, nil
	}
	return nil, v, fmt.Errorf("unknown signal source %s", j.id)
}

// CHClient reads Companies House filing histories. The API allows 600
// requests in 5 minutes per key; calls are spaced 0.5 s apart.
type CHClient struct {
	Key  string
	Base string
	HTTP *http.Client

	mu   sync.Mutex
	last time.Time
}

func (c *CHClient) Filings(ctx context.Context, number string) ([]Filing, error) {
	c.mu.Lock()
	if wait := 500*time.Millisecond - time.Since(c.last); wait > 0 {
		select {
		case <-time.After(wait):
		case <-ctx.Done():
			c.mu.Unlock()
			return nil, ctx.Err()
		}
	}
	c.last = time.Now()
	c.mu.Unlock()
	base := c.Base
	if base == "" {
		base = CHBase
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		base+"/company/"+url.PathEscape(number)+"/filing-history?category=capital&items_per_page=25", nil)
	if err != nil {
		return nil, err
	}
	// The key is the basic-auth user name with an empty password.
	req.SetBasicAuth(c.Key, "")
	hc := c.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 20 * time.Second}
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return nil, nil
	case resp.StatusCode != http.StatusOK:
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 256))
		return nil, fmt.Errorf("companies house %s: %d %s", number, resp.StatusCode, b)
	}
	return ParseFilings(resp.Body)
}
