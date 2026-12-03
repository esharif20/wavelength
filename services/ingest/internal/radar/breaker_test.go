package radar

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/esharif20/wavelength/services/ingest/internal/fetch"
	"github.com/esharif20/wavelength/services/ingest/internal/pipeline"
	"github.com/esharif20/wavelength/services/ingest/internal/sources"
)

// limitPipe records the CloseLimit each source was given, holds the
// sources in hold, and reports 4 closes of 100 open jobs for the rest.
type limitPipe struct {
	limits map[string]float64
	hold   map[string]bool
}

func (p *limitPipe) Process(_ context.Context, src sources.Source, res sources.Result, _ *bool) (int, error) {
	p.limits[src.ID] = res.CloseLimit
	if p.hold[src.ID] {
		return 0, &pipeline.HeldError{Closes: 7900, Open: 7900, Limit: res.CloseLimit}
	}
	if res.Report != nil {
		*res.Report = sources.PollReport{Open: 100, Closes: 4}
	}
	return 1, nil
}

// The breaker's limit comes from each source's past polls, a held poll
// shows "held" and keeps the old validators (the next poll fetches again),
// and release_hold lets one poll through and clears itself.
func TestBreakerStateInTheSourcesTable(t *testing.T) {
	tk, st, _, now := setup(t)
	p := &limitPipe{limits: map[string]float64{}, hold: map[string]bool{}}
	tk.Pipeline = p
	p.hold["workable:feed"] = true
	if _, err := tk.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	for id, l := range p.limits {
		if l != DefaultCloseLimit {
			t.Fatalf("%s: first limit %v", id, l)
		}
	}
	w := st.states["workable:feed"]
	if w.Outcome != "held" || !strings.Contains(w.Error, "held") || w.Validators.ETag != "" || len(w.CloseShares) != 0 {
		t.Fatalf("held state %+v", w)
	}
	gh := st.states["greenhouse:gocardless"]
	if len(gh.CloseShares) != 1 || gh.CloseShares[0] != 0.04 {
		t.Fatalf("history %+v", gh.CloseShares)
	}

	*now = now.Add(25 * time.Hour)
	gh.Validators = fetch.Validators{} // fetch again rather than a 304
	st.states["greenhouse:gocardless"] = gh
	p.limits = map[string]float64{}
	w.ReleaseHold = true
	st.states["workable:feed"] = w
	if _, err := tk.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	if l := p.limits["greenhouse:gocardless"]; l != 3*0.04 {
		t.Fatalf("derived limit %v", l)
	}
	if p.limits["workable:feed"] != 0 || st.states["workable:feed"].ReleaseHold {
		t.Fatalf("release: limit %v, flag %v", p.limits["workable:feed"], st.states["workable:feed"].ReleaseHold)
	}
}

// countPipe reports fixed per-poll counts, or holds.
type countPipe struct{ hold map[string]bool }

func (p countPipe) Process(_ context.Context, src sources.Source, res sources.Result, _ *bool) (int, error) {
	if p.hold[src.ID] {
		return 0, &pipeline.HeldError{Closes: 7900, Open: 7900, Limit: res.CloseLimit}
	}
	*res.Report = sources.PollReport{Open: 100, Closes: 4, Opened: 3, Closed: 4, Edited: 2, Refreshed: 9}
	return 18, nil
}

// Each poll's counts go on its ingest_sources doc; a held poll shows the
// closes it held and nothing published; an unchanged poll shows zeros.
func TestSourceStateCarriesPollCounts(t *testing.T) {
	tk, st, _, _ := setup(t)
	tk.Pipeline = countPipe{hold: map[string]bool{"workable:feed": true}}
	if _, err := tk.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	gh := st.states["greenhouse:gocardless"]
	if gh.Opened != 3 || gh.Closed != 4 || gh.Edited != 2 || gh.Refreshed != 9 || gh.Held != 0 {
		t.Fatalf("counts %+v", gh)
	}
	w := st.states["workable:feed"]
	if w.Held != 7900 || w.Opened+w.Closed+w.Edited+w.Refreshed != 0 {
		t.Fatalf("held counts %+v", w)
	}
}
