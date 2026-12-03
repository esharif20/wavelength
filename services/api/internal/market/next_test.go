package market

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/core"
	"github.com/esharif20/wavelength/services/api/internal/search"
	"github.com/esharif20/wavelength/services/api/internal/store"
	"github.com/esharif20/wavelength/services/api/internal/testutil"
	"github.com/esharif20/wavelength/services/api/internal/vec"
)

// between is normalize((1-t)a + t b) with t chosen so its score against a
// is about want: a job that far from the profile, in the direction of b.
func between(a, b []float64, want float64) []float64 {
	best, bestGap := a, 2.0
	for t := 0.0; t <= 1; t += 0.001 {
		x := make([]float64, len(a))
		for i := range x {
			x[i] = (1-t)*a[i] + t*b[i]
		}
		x, _ = vec.Normalize(x)
		if g := vec.Dot(x, a) - want; g >= 0 && g < bestGap {
			best, bestGap = x, g
		}
	}
	return best
}

// nextFixture is a fixed fictional profile and 30 days of jobs:
// near misses in the direction of a Kubernetes bullet, one far near miss
// asking COBOL, a covered skill (Go), a job the rules remove and an old
// posting. Returns the service and the profile's bar.
func nextFixture(t *testing.T) (*Service, float64) {
	t.Helper()
	ctx := context.Background()
	e := testutil.New()
	if _, err := e.Core.UploadCV(ctx, "alice", "\\begin{document}x\\end{document}"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.Core.PatchProfile(ctx, "alice", core.ProfileInput{Rules: &store.Rules{SeniorityMax: "grad"}}); err != nil {
		t.Fatal(err)
	}
	ps := &search.Profiles{Store: e.Store, Blob: e.Blob, Concepts: testutil.Concepts()}
	v, err := ps.Load(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	q0 := v.Vector
	bar := v.Sub.Threshold
	k8s := testutil.Toward(q0, 0.3, 21)
	e.Embed.Vectors["Experience with Kubernetes."] = k8s
	e.Embed.Vectors["Experience with COBOL."] = testutil.RandUnit(22)
	e.Embed.Vectors["Go"] = testutil.Toward(v.BulletVecs[0], 0.9, 11)
	e.Embed.Vectors["Kubernetes"] = testutil.RandUnit(23)
	e.Embed.Vectors["COBOL"] = testutil.RandUnit(24)

	now := e.Clock.Now()
	posted := now.Add(-48 * time.Hour).UTC().Format(time.RFC3339)
	a := &search.Archive{Blob: e.Blob, Lister: search.MemLister{Mem: e.Blob}, Now: e.Clock.Now}
	put := func(j search.Job) {
		if j.PublishedAt == "" {
			j.PublishedAt = posted
		}
		if j.Attrs == nil {
			j.Attrs = map[string]string{"seniority": "grad"}
		}
		j.Lifecycle = "opened"
		if err := a.Put(ctx, j); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 5; i++ {
		put(search.Job{EventID: fmt.Sprintf("near%d", i), Title: fmt.Sprintf("Graduate Platform Engineer %d", i),
			Company: search.Company{ID: fmt.Sprintf("co%d", i), Name: fmt.Sprintf("Co %d", i)},
			Skills:  []string{"Kubernetes", "Go"}, Vector: between(q0, k8s, bar-0.01-0.005*float64(i))})
	}
	put(search.Job{EventID: "far", Title: "Mainframe Graduate", Company: search.Company{ID: "bank", Name: "Bank"},
		Skills: []string{"COBOL"}, Vector: between(q0, testutil.RandUnit(25), bar-0.07)})
	put(search.Job{EventID: "top", Title: "Graduate SWE", Company: search.Company{ID: "top", Name: "Top"},
		Skills: []string{"Go"}, Vector: q0})
	put(search.Job{EventID: "senior", Title: "Senior Platform Engineer", Company: search.Company{ID: "s", Name: "S"},
		Skills: []string{"Kubernetes"}, Vector: between(q0, k8s, bar-0.01), Attrs: map[string]string{"seniority": "senior"}})
	put(search.Job{EventID: "old", Title: "Graduate Engineer (old)", Company: search.Company{ID: "o", Name: "O"},
		Skills: []string{"Kubernetes"}, Vector: between(q0, k8s, bar-0.01), PublishedAt: now.Add(-60 * 24 * time.Hour).UTC().Format(time.RFC3339)})
	return &Service{Profiles: ps, Archive: a, Store: e.Store, Embed: e.Embed, Now: e.Clock.Now}, bar
}

func TestNextRanksUncoveredSkillsByNearMissesLifted(t *testing.T) {
	s, bar := nextFixture(t)
	got, err := s.Next(context.Background(), "alice")
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("jobs=%d above=%d near=%d skills=%+v", got.Jobs, got.Above, got.NearMiss, got.Skills)
	// senior (rules) and old (posted 60 d ago) are out.
	if got.Jobs != 7 || got.Above != 1 || got.NearMiss != 6 || got.Threshold != bar {
		t.Fatalf("counts %+v", got)
	}
	if len(got.Skills) == 0 || got.Skills[0].Skill != "Kubernetes" || got.Skills[0].Asked != 5 || got.Skills[0].Lifted < 3 {
		t.Fatalf("top skill %+v", got.Skills)
	}
	k := got.Skills[0]
	if len(k.Examples) != 3 || len(k.Gained) != k.Lifted {
		t.Fatalf("examples %+v gained %d", k.Examples, len(k.Gained))
	}
	for _, g := range k.Gained {
		if g.Before >= bar || g.After < bar {
			t.Fatalf("gained job did not cross the bar: %+v", g)
		}
	}
	for _, sk := range got.Skills {
		if sk.Skill == "Go" {
			t.Fatal("a covered skill was suggested")
		}
		if sk.Lifted == 0 {
			t.Fatalf("a skill that lifts nothing was listed: %+v", sk)
		}
	}
}

func TestNextIsCachedWarm(t *testing.T) {
	s, _ := nextFixture(t)
	if _, err := s.Next(context.Background(), "alice"); err != nil {
		t.Fatal(err)
	}
	emb := s.Embed.(*testutil.Embedder)
	calls := emb.Calls
	start := time.Now()
	if _, err := s.Next(context.Background(), "alice"); err != nil {
		t.Fatal(err)
	}
	if emb.Calls != calls {
		t.Fatal("warm call embedded again")
	}
	if d := time.Since(start); d > time.Second {
		t.Fatalf("warm call took %v", d)
	}
}

// TestNextReplayDiff logs JR-54's replay diff on the fixed fictional profile:
// before, the market ranked every skill the recent jobs ask for by companies
// asking; after, only uncovered skills, by near misses lifted over the bar.
func TestNextReplayDiff(t *testing.T) {
	s, _ := nextFixture(t)
	ctx := context.Background()
	all, err := s.Archive.Recent(ctx, NextDays)
	if err != nil {
		t.Fatal(err)
	}
	var before []string
	for _, sk := range Count(all) {
		before = append(before, fmt.Sprintf("%s(%d companies)", sk.Skill, sk.Companies))
	}
	got, err := s.Next(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	var after []string
	for _, sk := range got.Skills {
		after = append(after, fmt.Sprintf("%s(+%d, asked %d, -%d)", sk.Skill, sk.Lifted, sk.Asked, sk.Dropped))
	}
	t.Logf("before: %v", before)
	t.Logf("after:  %v (jobs %d, above %d, near %d)", after, got.Jobs, got.Above, got.NearMiss)
}
