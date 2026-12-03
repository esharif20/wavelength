package spokes_test

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"testing"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/core"
	"github.com/esharif20/wavelength/services/api/internal/search"
	"github.com/esharif20/wavelength/services/api/internal/spokes"
	"github.com/esharif20/wavelength/services/api/internal/steer"
	"github.com/esharif20/wavelength/services/api/internal/testutil"
	"github.com/esharif20/wavelength/services/api/internal/vec"
)

var ctx = context.Background()

type fixture struct {
	e    *testutil.Env
	a    *search.Archive
	ps   *search.Profiles
	sp   *spokes.Service
	srch *search.Service
	jobs []search.Job
}

// newFixture is the fixed fictional profile: alice's CV and 60 archived
// jobs scattered around her base vector, all posted this week.
func newFixture(t *testing.T) *fixture {
	t.Helper()
	e := testutil.New()
	if _, err := e.Core.UploadCV(ctx, "alice", "\\begin{document}x\\end{document}"); err != nil {
		t.Fatal(err)
	}
	f := &fixture{e: e, a: &search.Archive{Blob: e.Blob, Lister: search.MemLister{Mem: e.Blob}, Now: e.Clock.Now}}
	f.ps = &search.Profiles{Store: e.Store, Blob: e.Blob, Concepts: testutil.JobConcepts()}
	f.sp = &spokes.Service{Core: e.Core, Profiles: f.ps, Archive: f.a, Embed: e.Embed}
	f.srch = &search.Service{Profiles: f.ps, Archive: f.a, Embed: e.Embed, Concepts: testutil.JobConcepts()}
	v, err := f.ps.Load(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	for i := range 60 {
		j := search.Job{EventID: fmt.Sprintf("j%02d", i), Title: fmt.Sprintf("Graduate Software Engineer %d", i), Lifecycle: "opened",
			PublishedAt: e.Clock.Now().Add(-time.Duration(i) * time.Hour).Format(time.RFC3339),
			Vector:      testutil.Toward(v.Base, 0.5+float64(i%40)/100, uint64(1000+i))}
		if err := f.a.Put(ctx, j); err != nil {
			t.Fatal(err)
		}
		f.jobs = append(f.jobs, j)
	}
	return f
}

func codeOf(err error) string {
	var ce *core.Error
	if errors.As(err, &ce) {
		return ce.Code
	}
	return ""
}

func TestAddSpokeContrastAndLimits(t *testing.T) {
	f := newFixture(t)
	phrase := testutil.RandUnit(7)
	f.e.Embed.Vectors["robotics"] = phrase
	got, err := f.sp.Add(ctx, "alice", "  robotics ")
	if err != nil {
		t.Fatal(err)
	}
	if got.Spoke.ID != "own:robotics" || got.Spoke.Label != "robotics" {
		t.Fatalf("spoke %+v", got.Spoke)
	}
	if ids := got.SpokeIDs; ids[len(ids)-1] != "own:robotics" || len(got.Dots.BD) != len(ids) || len(got.Dots.DD) != len(ids) {
		t.Fatalf("ids %v dots %d", ids, len(got.Dots.BD))
	}
	// The stored direction is normalise(phrase − mean of the top 50).
	v, _ := f.ps.Load(ctx, "alice")
	want := spokes.Contrast(phrase, spokes.TopVectors(f.jobs, v, spokes.ContrastTop))
	dir := v.Sub.Spokes[0].Dir
	if math.Abs(vec.Dot(dir, want)-1) > 1e-9 || math.Abs(vec.Dot(dir, dir)-1) > 1e-9 {
		t.Fatalf("direction is not the contrast: dot %v", vec.Dot(dir, want))
	}
	if len(spokes.TopVectors(f.jobs, v, spokes.ContrastTop)) != 50 {
		t.Fatal("contrast not over the top 50")
	}
	p, _ := f.e.Core.GetProfile(ctx, "alice")
	if len(p.OwnSpokes) != 1 || p.OwnSpokes[0].ID != "own:robotics" {
		t.Fatalf("profile own_spokes %+v", p.OwnSpokes)
	}
	for _, bad := range []string{"x", "   ", "--", "this label is far too long to be a spoke name ok"} {
		if _, err := f.sp.Add(ctx, "alice", bad); codeOf(err) != "bad_label" {
			t.Fatalf("%q: %v", bad, err)
		}
	}
	// Same label twice gets its own id; then the limit of 6.
	if a, err := f.sp.Add(ctx, "alice", "Robotics"); err != nil || a.Spoke.ID != "own:robotics-2" {
		t.Fatalf("dup %+v %v", a.Spoke, err)
	}
	for i := range 4 {
		if _, err := f.sp.Add(ctx, "alice", fmt.Sprintf("spoke %d", i)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.sp.Add(ctx, "alice", "seventh"); codeOf(err) != "too_many_spokes" {
		t.Fatalf("seventh: %v", err)
	}
	// Delete takes the spoke and its weight away.
	if _, _, err := f.e.Core.PatchProfile(ctx, "alice", core.ProfileInput{Weights: map[string]float64{"own:robotics": 0.5}}); err != nil {
		t.Fatal(err)
	}
	if err := f.sp.Delete(ctx, "alice", "own:robotics"); err != nil {
		t.Fatal(err)
	}
	p, _ = f.e.Core.GetProfile(ctx, "alice")
	if len(p.OwnSpokes) != 5 || p.Weights["own:robotics"] != 0 {
		t.Fatalf("after delete %+v %v", p.OwnSpokes, p.Weights)
	}
	if err := f.sp.Delete(ctx, "alice", "own:robotics"); codeOf(err) != "not_found" {
		t.Fatalf("second delete: %v", err)
	}
	// An own spoke's weight is bounded by ±1; an unknown id (a spoke since
	// removed) is dropped, not refused.
	if _, _, err := f.e.Core.PatchProfile(ctx, "alice", core.ProfileInput{Weights: map[string]float64{"own:robotics-2": 1.5}}); codeOf(err) != "invalid" {
		t.Fatalf("weight 1.5: %v", err)
	}
	if p, _, err := f.e.Core.PatchProfile(ctx, "alice", core.ProfileInput{Weights: map[string]float64{"own:nope": 0.2}}); err != nil || len(p.Weights) != 0 {
		t.Fatalf("unknown own id: %v %v", p.Weights, err)
	}
}

// The JR-49 contract test: the client's rescore of the api's dots equals
// the server's score to 1e-6, for search, the inbox and the index row the
// matcher scores with.
func TestRescoreOfDotsEqualsServerScore(t *testing.T) {
	f := newFixture(t)
	f.e.Embed.Vectors["robotics"] = testutil.RandUnit(7)
	if _, err := f.sp.Add(ctx, "alice", "robotics"); err != nil {
		t.Fatal(err)
	}
	// A Job radar dial (radars/tech.json) and an own spoke together: the
	// dial must be kept, steer the server score and be in spoke_ids.
	w := map[string]float64{"own:robotics": 0.5, "startup": 0.3}
	p, _, err := f.e.Core.PatchProfile(ctx, "alice", core.ProfileInput{Weights: w})
	if err != nil {
		t.Fatal(err)
	}
	if p.Weights["startup"] != 0.3 {
		t.Fatalf("job dial dropped: %v", p.Weights)
	}
	v, err := f.ps.Load(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}

	// Search, with the same weights on the query.
	f.e.Embed.Vectors["robot arms"] = testutil.RandUnit(8)
	res, err := f.srch.Search(ctx, "alice", search.Query{Text: "robot arms", Weights: w, All: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.Dots == nil || len(res.Results) == 0 {
		t.Fatalf("no dots: %+v", res)
	}
	if !slices.Contains(res.SpokeIDs, "startup") || !slices.Contains(res.SpokeIDs, "own:robotics") {
		t.Fatalf("search spoke_ids %v", res.SpokeIDs)
	}
	qs, _ := v.Set.Steer(testutil.RandUnit(8), w)
	for _, r := range res.Results {
		if r.Dots == nil {
			t.Fatalf("%s has no dots", r.EventID)
		}
		got := steer.Rescore(res.SpokeIDs, *res.Dots, *r.Dots, w)
		if want := vec.Dot(jobVec(f, r.EventID), qs); math.Abs(got-want) > 1e-6 || math.Abs(got-r.Score) > 1e-4 {
			t.Fatalf("search %s: rescore %v server %v (rounded %v)", r.EventID, got, want, r.Score)
		}
	}

	// Inbox: deliver a few of the jobs as the router would, then rescore.
	for _, j := range f.jobs {
		m := f.e.Matches(j.EventID, j.Vector, f.e.Clock.Now(), nil)
		m.Event.JobInfo = core.JobInfo{Kind: "job", Lifecycle: "opened", Seniority: "grad"}
		if err := f.e.Core.HandleMatches(ctx, m); err != nil {
			t.Fatal(err)
		}
	}
	in, err := f.e.Core.Inbox(ctx, "alice", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.sp.Dots(ctx, "alice", &in); err != nil {
		t.Fatal(err)
	}
	items := append(append([]core.InboxItem{}, in.Top...), in.Below.Items...)
	if len(items) == 0 || in.Dots == nil {
		t.Fatalf("inbox %d items, dots %v", len(items), in.Dots)
	}
	if !slices.Contains(in.SpokeIDs, "startup") {
		t.Fatalf("inbox spoke_ids %v", in.SpokeIDs)
	}
	for _, it := range items {
		got := steer.Rescore(in.SpokeIDs, *in.Dots, *it.Dots, w)
		if want := vec.Dot(jobVec(f, it.EventID), v.Vector); math.Abs(got-want) > 1e-6 {
			t.Fatalf("inbox %s: rescore %v server %v", it.EventID, got, want)
		}
		// The delivery's score came from the index row (float32), so the
		// own spoke is in the push path.
		if math.Abs(got-it.Score) > 1e-5 {
			t.Fatalf("inbox %s: rescore %v delivered %v", it.EventID, got, it.Score)
		}
	}
}

func jobVec(f *fixture, id string) []float64 {
	for _, j := range f.jobs {
		if j.EventID == id {
			return j.Vector
		}
	}
	return nil
}

// TestReplayDiffJR49 prints, for three phrases, the fictional profile's
// top 20 with no own spoke and with the phrase's spoke at +0.5 (run with
// -v for the ready line). The fake embedder hashes each phrase to a fixed
// random vector, so this checks the mechanics, not the meaning.
func TestReplayDiffJR49(t *testing.T) {
	for _, phrase := range []string{"robotics", "inference", "fintech"} {
		f := newFixture(t)
		top := func() []string {
			v, err := f.ps.Load(ctx, "alice")
			if err != nil {
				t.Fatal(err)
			}
			type s struct {
				id    string
				score float64
			}
			var xs []s
			for _, j := range f.jobs {
				xs = append(xs, s{j.EventID, vec.Dot(j.Vector, v.Vector)})
			}
			for i := range xs {
				for k := i + 1; k < len(xs); k++ {
					if xs[k].score > xs[i].score {
						xs[i], xs[k] = xs[k], xs[i]
					}
				}
			}
			out := []string{}
			for _, x := range xs[:20] {
				out = append(out, x.id)
			}
			return out
		}
		before := top()
		a, err := f.sp.Add(ctx, "alice", phrase)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := f.e.Core.PatchProfile(ctx, "alice", core.ProfileInput{Weights: map[string]float64{a.Spoke.ID: 0.5}}); err != nil {
			t.Fatal(err)
		}
		after := top()
		in := map[string]bool{}
		for _, id := range before {
			in[id] = true
		}
		kept := 0
		for _, id := range after {
			if in[id] {
				kept++
			}
		}
		t.Logf("%s: before %v", phrase, before)
		t.Logf("%s: after  %v (kept %d of 20, %d new)", phrase, after, kept, 20-kept)
		if kept == 20 && fmt.Sprint(before) == fmt.Sprint(after) {
			t.Fatalf("%s: a +0.5 spoke changed nothing", phrase)
		}
	}
}

// A weight id the api does not know (a Job radar dial like "startup", or a
// stale saved weight) is dropped with a warning: search and PATCH /profile
// still answer, for a profile with own spokes.
func TestUnknownWeightIsDroppedNotRejected(t *testing.T) {
	f := newFixture(t)
	a, err := f.sp.Add(ctx, "alice", "robotics")
	if err != nil {
		t.Fatal(err)
	}
	f.e.Embed.Vectors["graduate engineer"] = testutil.RandUnit(77)
	// "practical" is a Research concept: on a profile it is a stale id.
	w := map[string]float64{"practical": 0.2, "startup": 0.2, a.Spoke.ID: 0.25}
	res, err := f.srch.Search(ctx, "alice", search.Query{Text: "graduate engineer", Weights: w})
	if err != nil {
		t.Fatalf("search with an unknown weight: %v", err)
	}
	if len(res.Results) == 0 {
		t.Fatal("no results")
	}
	p, _, err := f.e.Core.PatchProfile(ctx, "alice", core.ProfileInput{Weights: w})
	if err != nil {
		t.Fatalf("patch with an unknown weight: %v", err)
	}
	if _, ok := p.Weights["practical"]; ok || p.Weights["startup"] != 0.2 || p.Weights[a.Spoke.ID] != 0.25 {
		t.Fatalf("weights %v", p.Weights)
	}
	// A known weight out of range is still an error.
	if _, err := f.srch.Search(ctx, "alice", search.Query{Text: "graduate engineer", Weights: map[string]float64{a.Spoke.ID: 9}}); codeOf(err) != "invalid" {
		t.Fatalf("out of range: %v", err)
	}
}
