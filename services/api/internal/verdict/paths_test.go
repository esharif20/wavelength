package verdict_test

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/core"
	"github.com/esharif20/wavelength/services/api/internal/fill"
	"github.com/esharif20/wavelength/services/api/internal/market"
	"github.com/esharif20/wavelength/services/api/internal/search"
	"github.com/esharif20/wavelength/services/api/internal/store"
	"github.com/esharif20/wavelength/services/api/internal/testutil"
	"github.com/esharif20/wavelength/services/api/internal/verdict"
)

// JR-59: one job gets the same verdict on all four paths the owner meets
// it by: push (a routed match becoming a delivery), the inbox fill,
// search and Market. A fictional profile, not the owner's.
func TestOneVerdictOnAllFourPaths(t *testing.T) {
	ctx := context.Background()
	e := testutil.New()
	if _, err := e.Core.UploadCV(ctx, "alice", "\\begin{document}x\\end{document}"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.Core.PatchProfile(ctx, "alice", core.ProfileInput{Rules: &store.Rules{SeniorityMax: "junior"}}); err != nil {
		t.Fatal(err)
	}
	avoidVec := testutil.RandUnit(31)
	if _, err := e.Core.AddAvoid(ctx, "alice", "betting firms", avoidVec); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Core.SetLearn(ctx, "alice", []string{"Rust"}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Core.SetFacts(ctx, "alice", store.Facts{DegreeLevel: "bachelor"}); err != nil {
		t.Fatal(err)
	}
	hide := verdict.ParseHideKinds("degree")
	ps := &search.Profiles{Store: e.Store, Blob: e.Blob, Concepts: testutil.Concepts()}
	v, err := ps.Load(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	q0, bar := v.Vector, v.Sub.Threshold
	a := &search.Archive{Blob: e.Blob, Lister: search.MemLister{Mem: e.Blob}, Now: e.Clock.Now}
	posted := e.Clock.Now().Add(-48 * time.Hour).UTC().Format(time.RFC3339)
	min := 30000.0
	bachelor := verdict.Stated{Kind: "degree", Value: "bachelor", Essential: true, Quote: "A degree in computing."}
	phd := verdict.Stated{Kind: "degree", Value: "phd", Essential: true, Quote: "You hold a PhD."}
	jobs := []search.Job{
		{EventID: "show", Title: "Graduate Software Engineer", Vector: testutil.Toward(q0, 0.95, 2),
			Skills: []string{"Go", "Rust"}, Stated: []verdict.Stated{bachelor}, Pay: &search.Pay{Min: &min, Currency: "GBP", Period: "year"}},
		{EventID: "avoid", Title: "Graduate Software Engineer", Vector: testutil.Toward(avoidVec, 0.97, 3)},
		{EventID: "senior", Title: "Senior Software Engineer", Vector: testutil.Toward(q0, 0.95, 4)},
		{EventID: "phd", Title: "Graduate Research Engineer", Vector: testutil.Toward(q0, 0.93, 5), Stated: []verdict.Stated{phd}},
	}
	// Unrelated jobs keep the archive mean near the origin, as on a real
	// archive of thousands.
	for i := 0; i < 40; i++ {
		jobs = append(jobs, search.Job{EventID: fmt.Sprintf("other%02d", i), Title: "Graduate Analyst", Vector: testutil.RandUnit(uint64(100 + i))})
	}
	for i := range jobs {
		jobs[i].Lifecycle, jobs[i].PublishedAt, jobs[i].URL = "opened", posted, "https://boards.example/"+jobs[i].EventID
		jobs[i].Attrs = map[string]string{"seniority": "grad", "country": "GB"}
		if jobs[i].EventID == "senior" {
			jobs[i].Attrs["seniority"] = "senior"
		}
		if err := a.Put(ctx, jobs[i]); err != nil {
			t.Fatal(err)
		}
	}

	// Search.
	s := &search.Service{Profiles: ps, Archive: a, Embed: e.Embed, Concepts: testutil.Concepts(), Hide: hide}
	e.Embed.Vectors["anything"] = q0
	res, err := s.Search(ctx, "alice", search.Query{Text: "anything", All: true})
	if err != nil {
		t.Fatal(err)
	}
	bySearch := map[string]store.Verdict{}
	for _, r := range append(res.Results, res.Older...) {
		bySearch[r.EventID] = *r.Verdict
	}
	want := map[string]string{"show": "", "avoid": verdict.RuleAvoid, "senior": verdict.RuleSeniority, "phd": verdict.RuleEligible}
	for id, reason := range want {
		got := bySearch[id]
		if got.Show != (reason == "") || got.Reason != reason {
			t.Fatalf("search %s: %+v, want reason %q", id, got, reason)
		}
	}
	if l := bySearch["show"].Learn; len(l) != 1 || l[0] != "Rust" || !bySearch["show"].PayStated {
		t.Fatalf("labels: %+v", bySearch["show"])
	}

	// Push: the same jobs as routed matches.
	e.Core.Hide = hide
	e.Core.Mean = func(ctx context.Context) ([]float64, error) { return a.Mean(ctx, search.RecentDays) }
	for _, j := range jobs {
		country := j.Attrs["country"]
		ev := core.EventInfo{Source: "greenhouse", URL: j.URL, Title: j.Title, Text: j.Title, PublishedAt: j.PublishedAt,
			JobInfo: core.JobInfo{Kind: "job", Lifecycle: "opened", Seniority: j.Attrs["seniority"], Skills: j.Skills, Stated: j.Stated}}
		ev.Location = &struct {
			Raw     string  `json:"raw"`
			Country *string `json:"country"`
			City    *string `json:"city"`
		}{Country: &country}
		if j.Pay != nil {
			ev.Salary, _ = json.Marshal(j.Pay)
		}
		m := core.Matches{EventID: j.EventID, Event: ev, Vector: j.Vector,
			Matches: []core.Match{{SubID: v.Sub.ID, Score: 0.99, Threshold: bar}}}
		if err := e.Core.HandleMatches(ctx, m); err != nil {
			t.Fatal(err)
		}
		d, err := e.Store.GetDelivery(ctx, store.DeliveryID(v.Sub.ID, j.EventID))
		if err != nil || d.Verdict == nil {
			t.Fatalf("push %s: %v %+v", j.EventID, err, d.Verdict)
		}
		if !reflect.DeepEqual(*d.Verdict, bySearch[j.EventID]) {
			t.Errorf("push %s: %+v\nsearch: %+v", j.EventID, *d.Verdict, bySearch[j.EventID])
		}
	}

	// Fill: it picks exactly the shown jobs at or over the bar, and counts
	// the avoided one in its fold.
	f := &fill.Filler{Profiles: ps, Archive: a, Core: e.Core, Now: e.Clock.Now, Hide: hide}
	fr, err := f.Run(ctx, "alice", false)
	if err != nil {
		t.Fatal(err)
	}
	picked := map[string]bool{}
	for _, p := range fr.Picks {
		picked[p.EventID] = true
	}
	for id := range picked {
		if !bySearch[id].Show {
			t.Errorf("fill picked %s, which the verdict hides (%s)", id, bySearch[id].Reason)
		}
	}
	if !picked["show"] || fr.Stats.Avoided != countReason(bySearch, verdict.RuleAvoid) {
		t.Errorf("fill picks %v, avoided %d", picked, fr.Stats.Avoided)
	}

	// Market counts the jobs the verdict shows.
	mk := &market.Service{Profiles: ps, Archive: a, Store: e.Store, Embed: e.Embed, Hide: hide, Now: e.Clock.Now}
	next, err := mk.Next(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	shown := 0
	for _, vd := range bySearch {
		if vd.Show {
			shown++
		}
	}
	if next.Jobs != shown {
		t.Errorf("market counts %d jobs, the verdict shows %d", next.Jobs, shown)
	}
}

func countReason(m map[string]store.Verdict, reason string) int {
	n := 0
	for _, v := range m {
		if v.Reason == reason {
			n++
		}
	}
	return n
}
