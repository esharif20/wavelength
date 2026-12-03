package search

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/store"
	"github.com/esharif20/wavelength/services/api/internal/testutil"
	"github.com/esharif20/wavelength/services/api/internal/verdict"
)

// A subscription's bar is calibrated to its own score distribution: the
// score of its k-th best job of the last RecentDays that its rules let
// through (junk titles, removed jobs and duplicate postings don't count).
// Raw cosines are compressed (2026-12-03: the owner's best search score
// was .682 against a fixed bar of .69, and push delivered 0 in 7 days),
// so a fixed bar either never fires or always does.
func TestBarIsTheKthBestPassingJob(t *testing.T) {
	ctx := context.Background()
	e := testutil.New()
	a := newArchive(e)
	q := testutil.RandUnit(41)
	for i := range 30 {
		j := Job{EventID: fmt.Sprintf("j%02d", i), Title: fmt.Sprintf("Engineer %02d", i), Lifecycle: "opened",
			URL: fmt.Sprintf("https://x.example/%d", i), Vector: testutil.Toward(q, 0.9-float64(i)*0.02, uint64(100+i)),
			Attrs: map[string]string{"country": "GB"}}
		switch i {
		case 0: // the best, but abroad: the rules remove it
			j.Attrs["country"] = "US"
		case 1: // a junk title names no role
			j.Title = "Full-time"
		case 3: // the same posting as j02 under another id
			j.URL = "https://x.example/2"
		case 4: // posted 40 days ago: an old open posting, not this month's flow
			j.PublishedAt = e.Clock.Now().AddDate(0, 0, -40).Format(time.RFC3339)
		case 5: // posted 10 days ago: inside the window
			j.PublishedAt = e.Clock.Now().AddDate(0, 0, -10).Format(time.RFC3339)
		}
		if err := a.Put(ctx, j); err != nil {
			t.Fatal(err)
		}
	}
	vj := verdict.WithGate(&store.Rules{Country: "GB"}, nil)
	bar, n, err := a.Bar(ctx, q, 5, vj)
	if err != nil {
		t.Fatal(err)
	}
	// Passing, in score order: j02 (j03 is its twin), j05, j06, j07, j08.
	want := Judge(mustGet(t, a, "j08"), q, 0, nil).Score
	if n != 26 || bar != want {
		t.Fatalf("bar %v over %d jobs, want %v over 26", bar, n, want)
	}
	// Fewer passing jobs than k: too little to calibrate; the caller keeps
	// its bar.
	if bar, n, _ = a.Bar(ctx, q, 100, vj); bar != 0 || n != 0 {
		t.Fatalf("short archive: bar %v over %d", bar, n)
	}
	// An empty archive leaves the bar unset (the caller keeps its own).
	if bar, n, _ := newArchive(testutil.New()).Bar(ctx, q, 5, vj); bar != 0 || n != 0 {
		t.Fatalf("empty: %v %d", bar, n)
	}
}

func mustGet(t *testing.T, a *Archive, id string) Job {
	t.Helper()
	jobs, err := a.Recent(context.Background(), RecentDays)
	if err != nil {
		t.Fatal(err)
	}
	for _, j := range jobs {
		if j.EventID == id {
			return j
		}
	}
	t.Fatalf("no job %s", id)
	return Job{}
}

// Search's "above your bar" uses the query's own calibrated bar (its 20th
// best, core.DefaultSearchPickK), the bar "Watch this" would push at, not
// the profile's: on 2026-12-03 the owner's best search score was .682
// against the profile's .69, so nothing was ever above.
func TestSearchBarIsTheQuerysOwn(t *testing.T) {
	ctx := context.Background()
	e := testutil.New()
	if _, err := e.Core.UploadCV(ctx, "alice", "\\begin{document}x\\end{document}"); err != nil {
		t.Fatal(err)
	}
	a := newArchive(e)
	q := testutil.RandUnit(77)
	for i := range 40 {
		j := Job{EventID: fmt.Sprintf("j%02d", i), Title: fmt.Sprintf("Engineer %02d", i), Lifecycle: "opened",
			Vector: testutil.Toward(q, 0.68-float64(i)*0.005, uint64(300+i))}
		if err := a.Put(ctx, j); err != nil {
			t.Fatal(err)
		}
	}
	e.Embed.Vectors["compiler engineer"] = q
	s := &Service{Profiles: &Profiles{Store: e.Store, Blob: e.Blob, Concepts: testutil.Concepts()}, Archive: a, Embed: e.Embed, Concepts: testutil.Concepts()}
	res, err := s.Search(ctx, "alice", Query{Text: "compiler engineer", All: true})
	if err != nil {
		t.Fatal(err)
	}
	above := 0
	for _, r := range res.Results {
		if r.Outcome == OutcomeAbove {
			above++
		}
		if r.Bar != res.Bar || r.Gap != round(r.Score-res.Bar) {
			t.Fatalf("%s: bar %v gap %v, response bar %v", r.EventID, r.Bar, r.Gap, res.Bar)
		}
	}
	if above != 20 || res.Bar != res.Results[19].Score || res.Bar >= 0.69 {
		t.Fatalf("above %d, bar %v (20th %v)", above, res.Bar, res.Results[19].Score)
	}
}
