package aim

import (
	"reflect"
	"testing"
)

func labels(p Parsed) []string {
	var out []string
	for _, c := range p.Chips {
		out = append(out, c.Label)
	}
	return out
}

// The owner's own phrasing (Lead, 2026-12-03; not stored anywhere): one chip
// per phrase, FDE expanded for embedding with its label kept, and "early
// career" proposing role types, never a phrase.
func TestParseOwnersSentence(t *testing.T) {
	p := Parse("AI engineering, FDE, general software engineering, data systems, early career")
	if want := []string{"AI engineering", "FDE", "general software engineering", "data systems"}; !reflect.DeepEqual(labels(p), want) {
		t.Fatalf("labels %q", labels(p))
	}
	fde := p.Chips[1]
	if fde.Text != "forward deployed engineer" || fde.Label != "FDE" {
		t.Fatalf("FDE chip %+v", fde)
	}
	if p.Chips[0].Text != "AI engineering" {
		t.Fatalf("plain phrase text %q", p.Chips[0].Text)
	}
	for _, c := range p.Chips {
		if c.Tier != Open {
			t.Fatalf("unhedged %q tier %v, want Open to", c.Label, c.Tier)
		}
	}
	if want := []string{"graduate", "junior", "internship"}; !reflect.DeepEqual(p.RoleTypes, want) {
		t.Fatalf("role types %q", p.RoleTypes)
	}
}

func TestLevelWordsGoToRoleTypes(t *testing.T) {
	p := Parse("ai engineering grad roles")
	if !reflect.DeepEqual(labels(p), []string{"ai engineering"}) || !reflect.DeepEqual(p.RoleTypes, []string{"graduate"}) {
		t.Fatalf("%q %q", labels(p), p.RoleTypes)
	}
	p = Parse("junior backend jobs, internships in robotics, entry level")
	if !reflect.DeepEqual(labels(p), []string{"backend", "robotics"}) ||
		!reflect.DeepEqual(p.RoleTypes, []string{"junior", "internship", "graduate"}) {
		t.Fatalf("%q %q", labels(p), p.RoleTypes)
	}
	// A level alone is never a phrase; senior has no role type and says so.
	p = Parse("senior")
	if len(p.Chips) != 0 || len(p.RoleTypes) != 0 || len(p.Notes) != 1 {
		t.Fatalf("%+v", p)
	}
}

// Hedge words set the tier, and it holds for the phrases after it until
// another hedge.
func TestHedgesSetTiers(t *testing.T) {
	p := Parse("Mainly AI engineering and ML infrastructure, open to FDE and data systems; maybe compilers")
	want := map[string]Tier{"AI engineering": Primary, "ML infrastructure": Primary, "FDE": Open, "data systems": Open, "compilers": Maybe}
	if len(p.Chips) != len(want) {
		t.Fatalf("labels %q", labels(p))
	}
	for _, c := range p.Chips {
		if c.Tier != want[c.Label] {
			t.Errorf("%q tier %v, want %v", c.Label, c.Tier, want[c.Label])
		}
	}
	if p.Chips[1].Text != "machine learning infrastructure" {
		t.Errorf("ML text %q", p.Chips[1].Text)
	}
}

// A tier is the very weight the Steer dial edits, and a dialled weight
// reads back as its nearest tier.
func TestTierIsTheDialWeight(t *testing.T) {
	for _, tr := range []Tier{Primary, Open, Maybe} {
		if TierOf(tr.Weight()) != tr {
			t.Errorf("%v -> %v -> %v", tr, tr.Weight(), TierOf(tr.Weight()))
		}
	}
	if Primary.Weight() != 0.35 || Open.Weight() != 0.25 || Maybe.Weight() != 0.15 {
		t.Fatal("tier weights")
	}
	for w, want := range map[float64]Tier{0.5: Primary, 0.31: Primary, 0.27: Open, 0.19: Maybe, 0.05: Maybe, 0: None, -0.2: None} {
		if got := TierOf(w); got != want {
			t.Errorf("TierOf(%v) = %v, want %v", w, got, want)
		}
	}
}

func TestParseDropsFillerDuplicatesAndJunk(t *testing.T) {
	p := Parse("I'm looking for roles in robotics software, Robotics Software, and, things like compilers / ")
	if !reflect.DeepEqual(labels(p), []string{"robotics software", "compilers"}) {
		t.Fatalf("%q", labels(p))
	}
	if p := Parse("   "); len(p.Chips) != 0 {
		t.Fatalf("%+v", p)
	}
	// A phrase longer than a label is trimmed to whole words within 40.
	p = Parse("distributed systems for very large scale machine learning training clusters")
	if len(p.Chips) != 1 || len([]rune(p.Chips[0].Label)) > 40 {
		t.Fatalf("%+v", p.Chips)
	}
}

// A low-count phrase may be widened: the label is kept, the embedded text
// is the expansion. Only a short hand list; anything else has none.
func TestExpansionKeepsTheLabel(t *testing.T) {
	x, ok := Expansion("low-level")
	if !ok || x != "systems programming, embedded, compilers" {
		t.Fatalf("%q %v", x, ok)
	}
	if _, ok := Expansion("underwater basket weaving"); ok {
		t.Fatal("expansion for an unknown phrase")
	}
}
