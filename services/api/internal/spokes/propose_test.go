package spokes_test

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/core"
	"github.com/esharif20/wavelength/services/api/internal/search"
	"github.com/esharif20/wavelength/services/api/internal/spokes"
	"github.com/esharif20/wavelength/services/api/internal/testutil"
	"github.com/esharif20/wavelength/services/api/internal/vec"
)

func mix(a []float64, x float64, b []float64, y float64) []float64 {
	out := make([]float64, len(a))
	for i := range a {
		out[i] = x*a[i] + y*b[i]
	}
	u, _ := vec.Normalize(out)
	return u
}

// aimFixture: a phrase orthogonal to the CV, one job near it that clears
// the bar once the phrase is weighted ("hi") and one near it that cannot
// ("lo"), and a manual bar of 0.6.
func aimFixture(t *testing.T) (*fixture, []float64) {
	t.Helper()
	f := newFixture(t)
	v, err := f.ps.Load(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	ph := testutil.Toward(v.Base, 0, 61)
	f.e.Embed.Vectors["compilers"] = ph
	f.e.Embed.Vectors["forward deployed engineer"] = testutil.Toward(v.Base, 0, 62)
	now := f.e.Clock.Now().Format(time.RFC3339)
	for _, j := range []search.Job{
		{EventID: "hi", Title: "Compiler Engineer", Vector: mix(v.Base, 0.6, ph, 0.8)},
		{EventID: "lo", Title: "Compiler Toolchain Engineer", Vector: mix(v.Base, 0.05, ph, 1)},
	} {
		j.Lifecycle, j.PublishedAt = "opened", now
		if err := f.a.Put(ctx, j); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := f.e.Core.PatchProfile(ctx, "alice", core.ProfileInput{Threshold: ptr(0.6)}); err != nil {
		t.Fatal(err)
	}
	return f, ph
}

// The preview counts what the inbox would show: near the phrase (the gate)
// AND over the owner's bar with the phrase at its tier weight.
func TestPreviewUsesTheBar(t *testing.T) {
	f, _ := aimFixture(t)
	p, err := f.sp.Preview(ctx, "alice", "compilers")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(p.Top, "Compiler Engineer") || slices.Contains(p.Top, "Compiler Toolchain Engineer") {
		t.Fatalf("%+v", p)
	}
}

// A sentence becomes proposals with previews, tiers and role-type toggles;
// nothing is saved until the owner confirms.
func TestProposeSavesNothing(t *testing.T) {
	f, _ := aimFixture(t)
	before, _ := f.e.Core.GetProfile(ctx, "alice")
	pr, err := f.sp.Propose(ctx, "alice", "Mainly compilers, maybe FDE, grad roles")
	if err != nil {
		t.Fatal(err)
	}
	if len(pr.Chips) != 2 {
		t.Fatalf("chips %+v", pr.Chips)
	}
	c, fde := pr.Chips[0], pr.Chips[1]
	if c.Label != "compilers" || c.Tier != "primary" || c.Weight != 0.35 || !slices.Contains(c.Preview.Top, "Compiler Engineer") {
		t.Fatalf("compilers %+v", c)
	}
	if fde.Label != "FDE" || fde.Text != "forward deployed engineer" || fde.Tier != "maybe" || fde.Weight != 0.15 {
		t.Fatalf("FDE %+v", fde)
	}
	if len(pr.RoleTypes) != 1 || pr.RoleTypes[0].Type != "graduate" {
		t.Fatalf("role types %+v", pr.RoleTypes)
	}
	after, _ := f.e.Core.GetProfile(ctx, "alice")
	if len(after.OwnSpokes) != 0 || len(after.Weights) != len(before.Weights) || !slices.Equal(after.Rules.RoleTypes, before.Rules.RoleTypes) {
		t.Fatal("propose wrote to the profile")
	}
}

// Already-added phrases are marked, a low-count phrase with a hand-listed
// expansion gets one (label kept), and past the cap a proposal says to
// remove one first.
func TestProposeExistingExpansionAndCap(t *testing.T) {
	f, _ := aimFixture(t)
	if _, err := f.sp.Add(ctx, "alice", "compilers", ""); err != nil {
		t.Fatal(err)
	}
	pr, err := f.sp.Propose(ctx, "alice", "compilers, low-level")
	if err != nil {
		t.Fatal(err)
	}
	if !pr.Chips[0].Exists {
		t.Fatalf("existing phrase not marked: %+v", pr.Chips[0])
	}
	low := pr.Chips[1]
	if low.Preview.Count >= spokes.LowCount || low.Expansion == nil || low.Expansion.Label != "low-level" ||
		low.Expansion.Text != "systems programming, embedded, compilers" {
		t.Fatalf("low-level %+v", low)
	}
	for i := 2; i <= core.MaxSpokes; i++ {
		if _, err := f.sp.Add(ctx, "alice", fmt.Sprintf("phrase %d", i), ""); err != nil {
			t.Fatal(err)
		}
	}
	pr, err = f.sp.Propose(ctx, "alice", "robotics")
	if err != nil {
		t.Fatal(err)
	}
	if pr.Chips[0].Blocked != "Remove one to add this" {
		t.Fatalf("at the cap: %+v", pr.Chips[0])
	}
}

// The label is kept apart from what is embedded: FDE is stored as "FDE"
// with the spelled-out text's vector.
func TestAddKeepsLabelApartFromText(t *testing.T) {
	f, _ := aimFixture(t)
	got, err := f.sp.Add(ctx, "alice", "FDE", "forward deployed engineer")
	if err != nil {
		t.Fatal(err)
	}
	if got.Spoke.Label != "FDE" || got.Spoke.Text != "forward deployed engineer" || got.Spoke.ID != "own:fde" {
		t.Fatalf("%+v", got.Spoke)
	}
	if vec.Dot(got.Spoke.Phrase, f.e.Embed.Vectors["forward deployed engineer"]) < 0.9999 {
		t.Fatal("phrase is not the text's vector")
	}
}
