package verdict

import (
	"testing"

	"github.com/esharif20/wavelength/services/api/internal/store"
)

func req(kind, value string, ess bool) Stated {
	return Stated{Kind: kind, Value: value, Essential: ess, Quote: kind + " sentence"}
}

func TestAssessBands(t *testing.T) {
	no := false
	// A synthetic graduate, not the owner.
	f := &store.Facts{DegreeLevel: "bachelor", DegreeClass: "2:1", GradYear: 2026,
		RightToWork: []string{"gb"}, NeedsSponsorship: &no, Languages: []string{"english"}}
	cases := []struct {
		name   string
		stated []Stated
		facts  *store.Facts
		band   string
	}{
		{"nothing stated", nil, f, NotChecked},
		{"no experience required", []Stated{req("years", "0", true)}, f, Eligible},
		{"one year is a chance", []Stated{req("years", "1", true)}, f, Chance},
		{"three years unknown passes", []Stated{req("years", "3", true)}, f, Eligible},
		{"phd essential blocks", []Stated{req("degree", "phd", true)}, f, Blocked},
		{"phd preferred is a chance", []Stated{req("degree", "phd", false)}, f, Chance},
		{"first class blocks a 2:1", []Stated{req("degree_class", "first", true)}, f, Blocked},
		{"window met", []Stated{req("grad_window", "2025-2026", true)}, f, Eligible},
		{"window missed", []Stated{req("grad_window", "2028", true)}, f, Blocked},
		{"nordic and dutch", []Stated{req("language", "nordic", true), req("language", "dutch", true)}, f, Blocked},
		{"languages unanswered pass", []Stated{req("language", "dutch", true)}, &store.Facts{}, Eligible},
		{"right to work in gb", []Stated{req("right_to_work", "", true)}, f, Eligible},
		{"right to work in us", []Stated{req("right_to_work", "us", true)}, f, Blocked},
		{"no sponsorship, none needed", []Stated{req("sponsorship", "none", true)}, f, Eligible},
		{"clearance never blocks", []Stated{req("clearance", "sc", true)}, f, Eligible},
		{"nil facts never block", []Stated{req("degree", "phd", true), req("nationality", "british", true)}, nil, Eligible},
	}
	for _, c := range cases {
		e := Assess(c.stated, c.facts, "GB")
		if e.Band != c.band {
			t.Errorf("%s: band %s, want %s (%+v)", c.name, e.Band, c.band, e.Checks)
		}
		if e.Band == Blocked && (e.Blocker == nil || e.Blocker.Quote == "") {
			t.Errorf("%s: blocked without the sentence", c.name)
		}
	}
}

func TestHideKindsStartEmpty(t *testing.T) {
	e := Assess([]Stated{req("degree", "phd", true)}, &store.Facts{DegreeLevel: "bachelor"}, "GB")
	if ParseHideKinds("").Hides(e) {
		t.Fatal("no kind is switched on by default")
	}
	if !ParseHideKinds("degree").Hides(e) {
		t.Fatal("a switched-on kind hides its block")
	}
}
