package search

import (
	"maps"
	"slices"
	"strings"
	"testing"
)

// Each title's families, by the rules a plain run list cannot say: React Native is mobile, support replaces the
// rest, a data word takes its family from the head noun, and a title naming no family has none.
func TestTitleFamilies(t *testing.T) {
	for _, c := range []struct{ title, want string }{
		{"React Native Developer", "mobile"},
		{"Frontend Engineer (React)", "frontend"},
		{"Cloud Support Associate", "support"},
		{"Data Engineer", "data-eng"},
		{"Data Analyst", "data-analyst"},
		{"Graduate Data Scientist", "data-science"},
		{"Data Platform Engineer", "data-eng devops"},
		{"AI Engineer - Cybersecurity", "ml security"},
		{"ServiceNow Developer", "platform-dev"},
		{"Software Engineer, New Grad", ""},
		{"Forward Deployed Engineer", ""},
	} {
		got := slices.Collect(maps.Keys(titleFamilies(tokens(c.title))))
		slices.Sort(got)
		if strings.Join(got, " ") != c.want {
			t.Errorf("%q: families %v, want %q", c.title, got, c.want)
		}
	}
	if !sameFamily(titleFamilies(tokens("ios developer")), titleFamilies(tokens("Mobile Engineer"))) {
		t.Error("a mobile engineer is not an ios developer")
	}
	if sameFamily(titleFamilies(tokens("ios developer")), titleFamilies(tokens("Android Developer"))) {
		t.Error("an android developer is an ios developer")
	}
}
