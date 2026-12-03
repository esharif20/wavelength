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
	"github.com/esharif20/wavelength/services/api/internal/store"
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
	e.Core.Verdicts = f.sp.Verdicts // as main wires it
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
	// The stored direction is the phrase orthogonal to the CV base and the
	// archive mean (steer.OwnDir; e2e-live P0 #4), not a contrast with the
	// current inbox.
	v, _ := f.ps.Load(ctx, "alice")
	dir := v.Sub.Spokes[0].Dir
	if math.Abs(vec.Dot(dir, dir)-1) > 1e-9 || math.Abs(vec.Dot(dir, v.Base)) > 1e-9 || vec.Dot(dir, phrase) <= 0 {
		t.Fatalf("direction: |d|=%v d·base=%v d·phrase=%v", vec.Dot(dir, dir), vec.Dot(dir, v.Base), vec.Dot(dir, phrase))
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
	// Same label twice gets its own id; then the limit of 8 (JR-58).
	if a, err := f.sp.Add(ctx, "alice", "Robotics"); err != nil || a.Spoke.ID != "own:robotics-2" {
		t.Fatalf("dup %+v %v", a.Spoke, err)
	}
	for i := range 6 {
		if _, err := f.sp.Add(ctx, "alice", fmt.Sprintf("spoke %d", i)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.sp.Add(ctx, "alice", "ninth"); codeOf(err) != "too_many_spokes" {
		t.Fatalf("ninth: %v", err)
	}
	// Delete takes the spoke and its weight away.
	if _, _, err := f.e.Core.PatchProfile(ctx, "alice", core.ProfileInput{Weights: map[string]float64{"own:robotics": 0.5}}); err != nil {
		t.Fatal(err)
	}
	if err := f.sp.Delete(ctx, "alice", "own:robotics"); err != nil {
		t.Fatal(err)
	}
	p, _ = f.e.Core.GetProfile(ctx, "alice")
	if len(p.OwnSpokes) != 7 || p.Weights["own:robotics"] != 0 {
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
		m.Event.Title = j.Title // a tech title: the relevance gate lets it through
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

// JR-58: with a positively weighted own spoke, search and the inbox show a
// job only if it is near the phrase (centred cosine >= core.GateTau) or
// has a strong tech title; the field rule no longer applies, so an AI
// consultancy role near the phrase passes. A spoke weighted below zero
// never lets a job in. The spoke adding most is matched_spoke.
func TestRelevanceGate(t *testing.T) {
	f := newFixture(t)
	// Real phrases and postings share a common direction (raw cosines of
	// 0.35 and up); the fixture's base plays that part.
	v, err := f.ps.Load(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	ai := testutil.Toward(v.Base, 0.6, 31)
	f.e.Embed.Vectors["ai consulting"] = ai
	sales := testutil.Toward(v.Base, 0.6, 32)
	f.e.Embed.Vectors["sales"] = sales
	for _, l := range []string{"ai consulting", "sales"} {
		if _, err := f.sp.Add(ctx, "alice", l); err != nil {
			t.Fatal(err)
		}
	}
	w := map[string]float64{"own:ai-consulting": 0.25, "own:sales": -0.5}
	if _, _, err := f.e.Core.PatchProfile(ctx, "alice", core.ProfileInput{Weights: w}); err != nil {
		t.Fatal(err)
	}
	now := f.e.Clock.Now().Format(time.RFC3339)
	extra := []search.Job{
		// non_tech by title, but near the phrase.
		{EventID: "near", Title: "AI Consultant, Strategy Practice", Vector: testutil.Toward(ai, 0.9, 41), Attrs: map[string]string{"field": "non_tech"}},
		{EventID: "far", Title: "Client Services Associate", Vector: testutil.Toward(v.Base, 0.6, 42)},
		// Near only the negatively weighted phrase.
		{EventID: "neg", Title: "Account Executive", Vector: testutil.Toward(sales, 0.95, 43)},
		{EventID: "tech", Title: "Platform Engineer", Vector: testutil.Toward(v.Base, 0.6, 44)},
	}
	for _, j := range extra {
		j.Lifecycle, j.PublishedAt = "opened", now
		if err := f.a.Put(ctx, j); err != nil {
			t.Fatal(err)
		}
	}
	f.e.Embed.Vectors["anything"] = ai
	res, err := f.srch.Search(ctx, "alice", search.Query{Text: "anything", Weights: w, All: true})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]search.Result{}
	for _, r := range append(res.Results, res.Older...) {
		got[r.EventID] = r
	}
	if r := got["near"]; r.Outcome == search.OutcomeRemoved || r.MatchedSpoke != "own:ai-consulting" {
		t.Errorf("near: %+v", r)
	}
	for _, id := range []string{"far", "neg"} {
		if r := got[id]; r.Outcome != search.OutcomeRemoved || r.Rule != search.RuleInterest {
			t.Errorf("%s: %s %s", id, r.Outcome, r.Rule)
		}
	}
	if r := got["tech"]; r.Rule == search.RuleInterest {
		t.Errorf("tech title gated: %+v", r)
	}

	// Inbox: deliveries the live matcher made (it has no gate) are hidden
	// there too.
	for _, j := range extra {
		d := store.Delivery{ID: store.DeliveryID(v.Profile.SubID, j.EventID), SubID: v.Profile.SubID, OwnerUID: "alice", EventID: j.EventID,
			Score: 0.9, Threshold: 0.5, Hops: store.Hops{Delivered: f.e.Clock.Now().UTC().Format(time.RFC3339Nano)}, Event: store.DeliveryEvent{Title: j.Title, PublishedAt: now}}
		if err := f.e.Store.CreateDelivery(ctx, d); err != nil {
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
	shown := map[string]core.InboxItem{}
	for _, it := range append(append([]core.InboxItem{}, in.Top...), in.Below.Items...) {
		shown[it.EventID] = it
	}
	if it, ok := shown["near"]; !ok || it.MatchedSpoke != "own:ai-consulting" {
		t.Errorf("inbox near: %v %+v", ok, it.MatchedSpoke)
	}
	if _, ok := shown["far"]; ok {
		t.Error("inbox shows far")
	}
	if _, ok := shown["neg"]; ok {
		t.Error("inbox shows a job near only a negative spoke")
	}
}

// The preview counts the open jobs a phrase would let through the gate
// under the owner's rules, lists the closest three, and writes nothing.
func TestPreview(t *testing.T) {
	f := newFixture(t)
	v, err := f.ps.Load(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	ph := testutil.Toward(v.Base, 0.6, 51)
	f.e.Embed.Vectors["compilers"] = ph
	now := f.e.Clock.Now().Format(time.RFC3339)
	for _, j := range []search.Job{
		{EventID: "c1", Title: "Compiler Engineer", Vector: testutil.Toward(ph, 0.95, 52)},
		{EventID: "c2", Title: "LLVM Toolchain Developer", Vector: testutil.Toward(ph, 0.9, 53)},
		{EventID: "c3", Title: "Senior Compiler Engineer", Vector: testutil.Toward(ph, 0.97, 54), Attrs: map[string]string{"seniority": "senior"}},
	} {
		j.Lifecycle, j.PublishedAt = "opened", now
		if err := f.a.Put(ctx, j); err != nil {
			t.Fatal(err)
		}
	}
	sub := v.Sub
	sub.Rules = &store.Rules{SeniorityMax: "mid"}
	if err := f.e.Store.UpdateSubscription(ctx, sub); err != nil {
		t.Fatal(err)
	}
	p, err := f.sp.Preview(ctx, "alice", " compilers ")
	if err != nil {
		t.Fatal(err)
	}
	if p.Label != "compilers" || p.Count < 2 || len(p.Top) == 0 || p.Top[0] != "Compiler Engineer" || slices.Contains(p.Top, "Senior Compiler Engineer") {
		t.Fatalf("%+v", p)
	}
	prof, _ := f.e.Core.GetProfile(ctx, "alice")
	if len(prof.OwnSpokes) != 0 {
		t.Fatal("preview wrote a spoke")
	}
	if _, err := f.sp.Preview(ctx, "alice", " "); codeOf(err) != "bad_label" {
		t.Fatalf("empty label: %v", err)
	}
}

// e2e-live #6: the verdict cache no longer drops on every archive Put. A
// job that arrives after the cache was built is judged on the next read,
// into a new map (callers hold the old one).
func TestVerdictsJudgeNewArrivals(t *testing.T) {
	f := newFixture(t)
	f.sp.Now = f.e.Clock.Now
	var ids []string
	for _, j := range f.jobs {
		ids = append(ids, j.EventID)
	}
	first, err := f.sp.Verdicts(ctx, "alice", ids)
	if err != nil || len(first) != len(f.jobs) {
		t.Fatalf("first: %d verdicts, %v", len(first), err)
	}
	v, _ := f.ps.Load(ctx, "alice")
	late := search.Job{EventID: "late", Title: "Graduate Software Engineer", Lifecycle: "opened",
		PublishedAt: f.e.Clock.Now().Format(time.RFC3339), Vector: testutil.Toward(v.Base, 0.8, 77)}
	if err := f.a.Put(ctx, late); err != nil {
		t.Fatal(err)
	}
	second, err := f.sp.Verdicts(ctx, "alice", append(ids, "late"))
	if _, ok := second["late"]; err != nil || !ok || len(second) != len(f.jobs)+1 {
		t.Fatalf("after a put: %d verdicts, late judged %v, %v", len(second), ok, err)
	}
	if _, ok := first["late"]; ok {
		t.Fatal("the map a caller already holds was changed")
	}
}

// A weights save changes the verdict cache key. The next inbox then
// judges only its own jobs, not the whole archive (lag.md R1: 22k jobs,
// 1.2 s, on every save).
func TestSaveRejudgesOnlyListedJobs(t *testing.T) {
	f := newFixture(t)
	f.sp.Now = f.e.Clock.Now
	ids := []string{f.jobs[0].EventID, f.jobs[1].EventID}
	got, err := f.sp.Verdicts(ctx, "alice", ids)
	if err != nil || len(got) != 2 || f.sp.Judged() != 2 {
		t.Fatalf("%d verdicts, judged %d, %v", len(got), f.sp.Judged(), err)
	}
	if _, err := f.sp.Verdicts(ctx, "alice", ids); err != nil || f.sp.Judged() != 2 {
		t.Fatalf("cached call judged again: %d", f.sp.Judged())
	}
	w := map[string]float64{}
	for _, id := range f.ps.Concepts.IDs()[:1] {
		w[id] = 0.4
	}
	if _, _, err := f.e.Core.PatchProfile(ctx, "alice", core.ProfileInput{Weights: w}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.sp.Verdicts(ctx, "alice", ids); err != nil || f.sp.Judged() != 4 {
		t.Fatalf("after a save judged %d, want 4 (only the 2 listed), %v", f.sp.Judged(), err)
	}
}

// R2 (lag.md): the inbox carries the CV and target parts of the profile
// (in.Mix, each item's dots.mix) so the client previews a Stretch drag
// exactly: rebasing the dots to a new stretch and rescoring gives the
// score the server computes once that stretch is saved.
func TestMixDotsPreviewStretch(t *testing.T) {
	f := newFixture(t)
	w := map[string]float64{f.ps.Concepts.IDs()[0]: 0.4}
	role := "Robotics Software Engineer"
	if _, _, err := f.e.Core.PatchProfile(ctx, "alice", core.ProfileInput{TargetRole: &role, Stretch: ptr(0.3), Weights: w}); err != nil {
		t.Fatal(err)
	}
	in := core.Inbox{}
	for _, j := range f.jobs[:5] {
		in.Top = append(in.Top, core.InboxItem{Delivery: store.Delivery{EventID: j.EventID}})
	}
	if err := f.sp.Dots(ctx, "alice", &in); err != nil {
		t.Fatal(err)
	}
	if in.Mix == nil || in.Mix.Stretch != 0.3 || len(in.Mix.BDCV) != len(in.SpokeIDs) {
		t.Fatalf("mix %+v", in.Mix)
	}
	// At the saved stretch the rebased dots are the served ones.
	for _, it := range in.Top {
		sub, ev := steer.Rebase(*in.Dots, *in.Mix, *it.Dots, 0.3)
		if d := steer.Rescore(in.SpokeIDs, sub, ev, w) - steer.Rescore(in.SpokeIDs, *in.Dots, *it.Dots, w); d > 1e-6 || d < -1e-6 { // vectors are stored as float32
			t.Fatalf("%s: rebase at the same stretch moved the score by %v", it.EventID, d)
		}
	}
	if _, _, err := f.e.Core.PatchProfile(ctx, "alice", core.ProfileInput{Stretch: ptr(0.8)}); err != nil {
		t.Fatal(err)
	}
	live, err := f.sp.Scorer(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range in.Top {
		sub, ev := steer.Rebase(*in.Dots, *in.Mix, *it.Dots, 0.8)
		want, _ := live(it.EventID)
		if got := steer.Rescore(in.SpokeIDs, sub, ev, w); got-want > 1e-6 || want-got > 1e-6 {
			t.Fatalf("%s: preview %v, server %v", it.EventID, got, want)
		}
	}
	// No target role: nothing to blend, no mix.
	empty := ""
	if _, _, err := f.e.Core.PatchProfile(ctx, "alice", core.ProfileInput{TargetRole: &empty}); err != nil {
		t.Fatal(err)
	}
	in2 := core.Inbox{Top: in.Top[:1]}
	if err := f.sp.Dots(ctx, "alice", &in2); err != nil || in2.Mix != nil || in2.Top[0].Dots.Mix != nil {
		t.Fatalf("no target: mix %+v, %v", in2.Mix, err)
	}
}

func ptr[T any](v T) *T { return &v }
