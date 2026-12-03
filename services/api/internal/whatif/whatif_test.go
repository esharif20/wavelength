package whatif_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/esharif20/wavelength/services/api/internal/core"
	"github.com/esharif20/wavelength/services/api/internal/search"
	"github.com/esharif20/wavelength/services/api/internal/store"
	"github.com/esharif20/wavelength/services/api/internal/testutil"
	"github.com/esharif20/wavelength/services/api/internal/vec"
	"github.com/esharif20/wavelength/services/api/internal/whatif"
)

var ctx = context.Background()

func code(err error) string {
	var ce *core.Error
	if errors.As(err, &ce) {
		return ce.Code
	}
	return ""
}

const bar = core.DefaultProfileThreshold

type env struct {
	e   *testutil.Env
	svc *whatif.Service
	a   *search.Archive
	q0  []float64 // today's profile vector: no target, no weights
}

// setup uploads the fake CV with fixed bullet vectors, so the profile
// vector is normalize(b1 + b2).
func setup(t *testing.T) *env {
	e := testutil.New()
	b1, b2 := testutil.RandUnit(1), testutil.RandUnit(2)
	e.Embed.Vectors[testutil.CVBullets[0].Text] = b1
	e.Embed.Vectors[testutil.CVBullets[1].Text] = b2
	if _, err := e.Core.UploadCV(ctx, "alice", "\\documentclass{article}"); err != nil {
		t.Fatal(err)
	}
	a := &search.Archive{Blob: e.Blob, Lister: search.MemLister{Mem: e.Blob}, Now: e.Clock.Now}
	ps := &search.Profiles{Store: e.Store, Blob: e.Blob, Concepts: testutil.JobConcepts()}
	svc := &whatif.Service{Profiles: ps, Archive: a, Embed: e.Embed, Concepts: testutil.JobConcepts(), Store: e.Store, Blob: e.Blob}
	q0, _ := vec.Normalize(add(b1, b2))
	return &env{e: e, svc: svc, a: a, q0: q0}
}

func add(vs ...[]float64) []float64 {
	out := make([]float64, vec.Dim)
	for _, v := range vs {
		for i := range out {
			out[i] += v[i]
		}
	}
	return out
}

func lerp(a, b []float64, t float64) []float64 {
	out := make([]float64, len(a))
	for i := range a {
		out[i] = (1-t)*a[i] + t*b[i]
	}
	u, _ := vec.Normalize(out)
	return u
}

// between finds a job vector on the path from `from` towards `to` that
// scores below the bar against `now` and at or over it against `next`.
func between(t *testing.T, now, next []float64) []float64 {
	far := lerp(now, next, 1)
	for i := 0; i <= 400; i++ {
		j := lerp(far, testutil.RandUnit(999), float64(i)/400)
		if vec.Dot(j, now) < bar && vec.Dot(j, next) >= bar {
			return j
		}
	}
	t.Fatal("setup: no job vector crosses")
	return nil
}

func (v *env) put(t *testing.T, id string, vector []float64, attrs map[string]string) {
	// The default profile lists fields, so a job must name one to pass.
	if attrs == nil {
		attrs = map[string]string{}
	}
	if _, ok := attrs["field"]; !ok {
		attrs["field"] = "software"
	}
	j := search.Job{EventID: id, Title: "Job " + id, Company: search.Company{Name: "Acme"}, Lifecycle: "opened",
		ArrivedAt: v.e.Clock.Now(), Attrs: attrs, Vector: vector}
	if err := v.a.Put(ctx, j); err != nil {
		t.Fatal(err)
	}
}

func TestWhatIfCountsJobsThatCrossAndSplitsByLevel(t *testing.T) {
	v := setup(t)
	rust := testutil.RandUnit(50)
	v.e.Embed.Vectors["Experience with Rust."] = rust
	q1, _ := vec.Normalize(add(testutil.RandUnit(1), testutil.RandUnit(2), rust))
	j := between(t, v.q0, q1)
	gb := func(s string) map[string]string { return map[string]string{"seniority": s, "country": "GB"} }
	v.put(t, "level", j, gb("grad"))
	v.put(t, "stretch", j, gb("junior"))        // one above the CV's grad, still within seniority_max
	v.put(t, "unknown", j, map[string]string{}) // counted at the owner's level
	v.put(t, "removed", j, gb("senior"))        // seniority_max drops it: never counted
	v.put(t, "already", v.q0, gb("grad"))       // above the bar today: not a cross
	v.put(t, "far", testutil.RandUnit(77), gb("grad"))
	closed := search.Job{EventID: "closed", Lifecycle: "closed", ArrivedAt: v.e.Clock.Now(), Vector: j}
	if err := v.a.Put(ctx, closed); err != nil {
		t.Fatal(err)
	}

	res, err := v.svc.WhatIf(ctx, "alice", []string{" Rust ", "rust", "COBOL"})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Skills) != 2 || res.Skills[0].Skill != "Rust" || res.Skills[1].Skill != "COBOL" {
		t.Fatalf("skills %+v", res.Skills)
	}
	r := res.Skills[0]
	if r.Crosses != 3 || r.Split != (whatif.Split{Level: 2, Stretch: 1}) {
		t.Fatalf("rust %+v", r)
	}
	if res.Skills[1].Crosses != 0 {
		t.Fatalf("an unrelated skill crossed: %+v", res.Skills[1])
	}
}

func TestWhatIfValidatesSkills(t *testing.T) {
	v := setup(t)
	for _, in := range [][]string{nil, {" "}, {"a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k"},
		{"a very long skill name that goes past forty characters"}} {
		if _, err := v.svc.WhatIf(ctx, "alice", in); code(err) != "invalid" {
			t.Errorf("%q: %v", in, err)
		}
	}
	if _, err := v.svc.WhatIf(ctx, "bob", []string{"Go"}); code(err) != "not_found" {
		t.Errorf("no profile: %v", err)
	}
}

func decide(t *testing.T, v *env, id, state string, vector []float64) {
	v.put(t, id, vector, nil)
	if err := v.e.Store.PutApplication(ctx, store.Application{ID: store.UserDocID("alice", id), UID: "alice", EventID: id, State: state}); err != nil {
		t.Fatal(err)
	}
}

func TestTasteProposesTheDialKeepsAlignWithAndPreviewsChanges(t *testing.T) {
	v := setup(t)
	practical := testutil.JobConcepts().List()[0]
	if practical.ID != "startup" {
		t.Fatal("setup: concept order")
	}
	for i := 0; i < 4; i++ {
		decide(t, v, fmt.Sprintf("k%d", i), []string{"shortlist", "applied", "interview", "ready"}[i],
			testutil.Toward(practical.Dir, 0.5, uint64(200+i)))
		decide(t, v, fmt.Sprintf("s%d", i), "skipped", testutil.Toward(practical.Dir, -0.3, uint64(300+i)))
	}
	decide(t, v, "new", "new", testutil.Toward(practical.Dir, -0.9, 400)) // neither kept nor skipped
	// Current jobs: one the +0.15 move lifts over the bar, one it drops.
	q15, _ := testutil.JobConcepts().Steer(v.q0, map[string]float64{"startup": 0.15})
	v.put(t, "lifted", between(t, v.q0, q15), nil)
	v.put(t, "dropped", between(t, q15, v.q0), nil)

	res, err := v.svc.Taste(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	if res.Kept != 4 || res.Skipped != 4 {
		t.Fatalf("counts %+v", res)
	}
	var p *whatif.Proposal
	for i := range res.Proposals {
		if res.Proposals[i].Concept == "startup" {
			p = &res.Proposals[i]
		}
	}
	if p == nil {
		t.Fatalf("no practical proposal: %+v", res.Proposals)
	}
	if p.KeptMean < 0.45 || p.SkippedMean > -0.25 || p.From != 0 || p.To != 0.15 {
		t.Fatalf("proposal %+v", p)
	}
	if len(p.Add) != 1 || p.Add[0].EventID != "lifted" || p.Add[0].Company != "Acme" ||
		len(p.Drop) != 1 || p.Drop[0].EventID != "dropped" {
		t.Fatalf("preview add=%+v drop=%+v", p.Add, p.Drop)
	}
}

func TestTasteNeedsEnoughDecisions(t *testing.T) {
	v := setup(t)
	practical := testutil.JobConcepts().List()[0]
	for i := 0; i < 2; i++ {
		decide(t, v, fmt.Sprintf("k%d", i), "shortlist", testutil.Toward(practical.Dir, 0.5, uint64(200+i)))
		decide(t, v, fmt.Sprintf("s%d", i), "skipped", testutil.Toward(practical.Dir, -0.3, uint64(300+i)))
	}
	res, err := v.svc.Taste(ctx, "alice")
	if err != nil || res.Kept != 2 || res.Skipped != 2 || len(res.Proposals) != 0 || res.Proposals == nil {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestTasteStopsAtTheDialLimit(t *testing.T) {
	v := setup(t)
	practical := testutil.JobConcepts().List()[0]
	if _, _, err := v.e.Core.PatchProfile(ctx, "alice", core.ProfileInput{Weights: map[string]float64{"startup": 0.6}}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		decide(t, v, fmt.Sprintf("k%d", i), "shortlist", testutil.Toward(practical.Dir, 0.5, uint64(200+i)))
		decide(t, v, fmt.Sprintf("s%d", i), "skipped", testutil.Toward(practical.Dir, -0.3, uint64(300+i)))
	}
	res, err := v.svc.Taste(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range res.Proposals {
		if p.Concept == "startup" {
			t.Fatalf("proposed past the maximum: %+v", p)
		}
	}
}
