package market

import (
	"context"
	"testing"

	"github.com/esharif20/wavelength/services/api/internal/families"
)

// The families view uses the /market/next maths: a missing skill's lift in a
// family equals what Next reports for the same jobs, a covered skill lifts
// nothing, and jobs the rules remove or old postings do not count.
func TestMineHoldsAFamilyAgainstTheCV(t *testing.T) {
	s, bar := nextFixture(t)
	ctx := context.Background()
	set := families.Set{Families: []families.Family{{
		ID: "platform-engineer", Name: "Platform Engineer", Jobs: 9, Week: 9, Trend: make([]int, families.TrendDays),
		Must:     []families.Skill{{Skill: "Kubernetes", Jobs: 7}, {Skill: "Go", Jobs: 6}, {Skill: "COBOL", Jobs: 1}},
		Rising:   []string{"Kubernetes"},
		EventIDs: []string{"near0", "near1", "near2", "near3", "near4", "far", "top", "senior", "old"},
	}}}
	got, err := s.Mine(ctx, "alice", set)
	if err != nil {
		t.Fatal(err)
	}
	next, err := s.Next(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	lifted := map[string]int{}
	for _, n := range next.Skills {
		lifted[n.Skill] = n.Lifted
	}
	if got.Threshold != bar || len(got.Families) != 1 {
		t.Fatalf("%+v", got)
	}
	f := got.Families[0]
	t.Logf("above=%d skills=%+v", f.Above, f.Skills)
	if f.Above != 1 || len(f.Skills) != 3 {
		t.Fatalf("family %+v", f)
	}
	by := map[string]FamilySkill{}
	for _, k := range f.Skills {
		by[k.Skill] = k
	}
	if !by["Go"].Covered || by["Go"].Lift != 0 {
		t.Fatalf("Go %+v", by["Go"])
	}
	if k := by["Kubernetes"]; k.Covered || k.Lift < 3 || k.Lift != lifted["Kubernetes"] || !k.Rising || k.Jobs != 7 {
		t.Fatalf("Kubernetes %+v, next lifted %d", k, lifted["Kubernetes"])
	}
	if c := by["COBOL"]; c.Covered || c.Lift != lifted["COBOL"] {
		t.Fatalf("COBOL %+v, next lifted %d", c, lifted["COBOL"])
	}
}
