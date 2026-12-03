package search

import (
	"reflect"
	"testing"
)

func TestCandidatesAreTheWordsNoJobKnows(t *testing.T) {
	// Fictional archive.
	lx := NewLexicon([]Job{
		{Title: "AI Engineer", Company: Company{ID: "kestrel", Name: "Kestrel Compute"}},
		{Title: "Machine Learning Engineer", Company: Company{ID: "ferrous", Name: "Ferrous Labs"}},
		{Title: "Backend Engineer", Company: Company{ID: "brindle", Name: "Brindle Cloud"}},
		{Title: "Platform Engineer", Company: Company{ID: "kestrel", Name: "Kestrel Compute"}, Location: &Location{City: "Manchester"}},
	})
	for _, c := range []struct {
		q    string
		want []string
	}{
		{"ai engineer brindlewood", []string{"brindlewood"}},
		{"backend engineer at quill mere remote", []string{"quill mere", "quill", "mere"}},
		{"ferrous labs engineer", []string{"Ferrous Labs"}},
		{"platform engineer manchester", nil},
		{"enginer", nil},
		{"ai engineer 2026", nil},
		{"machne learning brindlewood", []string{"brindlewood"}},
	} {
		if got := lx.candidates(c.q); !reflect.DeepEqual(got, c.want) {
			t.Errorf("candidates(%q) = %q, want %q", c.q, got, c.want)
		}
	}
}
