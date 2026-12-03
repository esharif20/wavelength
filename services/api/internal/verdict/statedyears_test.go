package verdict

import (
	"testing"

	"github.com/esharif20/wavelength/services/api/internal/store"
)

// The owner's report: a JUNIOR-tagged job whose ad asks "2-4 years of
// experience in backend engineering" is not junior, so a search limited
// to Junior and Graduate roles drops it. A preferred years ask, or none,
// keeps it junior.
func TestStatedYearsOverruleAJuniorTag(t *testing.T) {
	entry := &store.Rules{RoleTypes: []string{"junior", "graduate"}}
	asks := []Stated{{Kind: "years", Value: "2", Essential: true, Quote: "2-4 years of experience in backend engineering"}}
	nice := []Stated{{Kind: "years", Value: "2", Essential: false, Quote: "2 years of experience is a plus"}}
	tags := map[string]string{"seniority": "junior"}
	for _, c := range []struct {
		title  string
		stated []Stated
		rt     string
		gone   bool
	}{
		{"Backend Engineer (Go)", asks, "experienced", true},
		{"Junior Backend Engineer", asks, "experienced", true},
		{"Junior Backend Engineer", nice, "junior", false},
		{"Junior Backend Engineer", nil, "junior", false},
	} {
		a := RetagStated(c.title, tags, c.stated)
		if a["role_type"] != c.rt || (Removed(entry, a) == RuleRoleType) != c.gone {
			t.Errorf("%s %v: role type %s, removed %q", c.title, c.stated, a["role_type"], Removed(entry, a))
		}
	}
	if MinYears(append(asks, Stated{Kind: "years", Value: "0", Essential: true})) != 0 || MinYears(nice) != -1 {
		t.Fatal("MinYears")
	}
}
