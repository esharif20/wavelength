package search

import (
	"context"
	"testing"

	"github.com/esharif20/wavelength/services/api/internal/store"
	"github.com/esharif20/wavelength/services/api/internal/testutil"
	"github.com/esharif20/wavelength/services/api/internal/verdict"
)

// JR-60: a job whose ad states a must-have the owner's facts contradict is
// banded blocked with its sentence and counted, but still listed: no kind
// hides until the labelled set says it may. New facts change the answer
// even with the results cache warm.
func TestSearchBandsEligibilityWithoutHiding(t *testing.T) {
	ctx := context.Background()
	e := testutil.New()
	if _, err := e.Core.UploadCV(ctx, "alice", "\\begin{document}x\\end{document}"); err != nil {
		t.Fatal(err)
	}
	q := testutil.RandUnit(42)
	e.Embed.Vectors["ml research"] = q
	a := newArchive(e)
	phd := verdict.Stated{Kind: "degree", Value: "phd", Essential: true, Quote: "You hold a PhD in machine learning."}
	for _, j := range []Job{
		{EventID: "phd", Title: "Graduate AI Engineer (PhD)", Vector: testutil.Toward(q, 0.95, 5), Stated: []verdict.Stated{phd}},
		{EventID: "open", Title: "Graduate ML Engineer", Vector: testutil.Toward(q, 0.9, 6)},
	} {
		if err := a.Put(ctx, j); err != nil {
			t.Fatal(err)
		}
	}
	s := &Service{Profiles: &Profiles{Store: e.Store, Blob: e.Blob, Concepts: testutil.Concepts()}, Archive: a, Embed: e.Embed, Concepts: testutil.Concepts()}
	band := func() (map[string]string, Response) {
		res, err := s.Search(ctx, "alice", Query{Text: "ml research", All: true})
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]string{}
		for _, r := range res.Results {
			out[r.EventID] = r.Eligibility.Band
		}
		return out, res
	}
	got, res := band()
	if got["phd"] != verdict.Eligible || got["open"] != verdict.NotChecked || res.Blocked != 0 {
		t.Fatalf("no facts: %v blocked %d", got, res.Blocked)
	}
	if _, err := e.Core.SetFacts(ctx, "alice", store.Facts{DegreeLevel: "bachelor"}); err != nil {
		t.Fatal(err)
	}
	got, res = band()
	if got["phd"] != verdict.Blocked || res.Blocked != 1 || len(res.Results) != 2 {
		t.Fatalf("with facts: %v blocked %d, %d shown", got, res.Blocked, len(res.Results))
	}
	for _, r := range res.Results {
		if r.EventID == "phd" && r.Eligibility.Blocker.Quote != phd.Quote {
			t.Fatalf("blocker sentence: %+v", r.Eligibility.Blocker)
		}
	}
}

// JR-59: sort=pay puts stated pay first, highest yearly first; the rest
// keep match order, labelled by pay_stated=false. Nothing is estimated.
func TestSearchSortsByStatedPay(t *testing.T) {
	ctx := context.Background()
	e := testutil.New()
	if _, err := e.Core.UploadCV(ctx, "alice", "\\begin{document}x\\end{document}"); err != nil {
		t.Fatal(err)
	}
	q := testutil.RandUnit(42)
	e.Embed.Vectors["engineer"] = q
	a := newArchive(e)
	f := func(x float64) *float64 { return &x }
	for _, j := range []Job{
		{EventID: "best", Title: "Graduate Engineer", Vector: testutil.Toward(q, 0.95, 5)},
		{EventID: "hourly", Title: "Graduate Engineer", Vector: testutil.Toward(q, 0.9, 6), Pay: &Pay{Min: f(20), Currency: "GBP", Period: "hour"}},
		{EventID: "yearly", Title: "Graduate Engineer", Vector: testutil.Toward(q, 0.85, 7), Pay: &Pay{Min: f(30000), Max: f(35000), Currency: "GBP", Period: "year"}},
	} {
		if err := a.Put(ctx, j); err != nil {
			t.Fatal(err)
		}
	}
	s := &Service{Profiles: &Profiles{Store: e.Store, Blob: e.Blob, Concepts: testutil.Concepts()}, Archive: a, Embed: e.Embed, Concepts: testutil.Concepts()}
	res, err := s.Search(ctx, "alice", Query{Text: "engineer", All: true, Sort: SortPay})
	if err != nil {
		t.Fatal(err)
	}
	var order []string
	for _, r := range res.Results {
		order = append(order, r.EventID)
	}
	// 20/hour is 39,000 a year, above 35,000.
	if len(order) != 3 || order[0] != "hourly" || order[1] != "yearly" || order[2] != "best" || res.Results[2].Verdict.PayStated {
		t.Fatalf("order %v", order)
	}
	if _, err := s.Search(ctx, "alice", Query{Text: "engineer", Sort: "salary"}); err == nil {
		t.Fatal("unknown sort accepted")
	}
}
