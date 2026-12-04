package search

import (
	"context"
	"strings"
	"testing"

	"github.com/esharif20/wavelength/services/api/internal/testutil"
)

func suggestJobs() []Job {
	var jobs []Job
	add := func(n int, title, company, city string) {
		for i := 0; i < n; i++ {
			jobs = append(jobs, Job{EventID: title + company + string(rune('a'+i)), Title: title, Company: Company{Name: company}, Location: &Location{City: city}})
		}
	}
	add(5, "AI Engineer", "Halden Systems", "London")
	add(4, "AI Engineer Intern", "Nordwind", "Leeds")
	add(3, "AI Research Scientist", "Halden Systems", "London")
	add(1, "AI Ethicist", "Solo", "Paris") // one employer's wording: not offered
	return jobs
}

// Completions come from the archive: phrases many titles share, company
// names and cities; a misspelt word is corrected first.
func TestSuggestCompletesFromTheArchive(t *testing.T) {
	lx := NewLexicon(suggestJobs())
	for _, c := range []struct{ q, want string }{
		{"ai eng", "ai engineer|ai engineer intern"},
		{"ai engineer ", "ai engineer intern"},
		{"ai engeineer", "ai engineer intern"},
		{"ai engineer lon", "ai engineer London"},
		{"hald", "Halden Systems"},
		{"ai eth", ""},
		{"", ""},
	} {
		if got := strings.Join(lx.Suggest(c.q), "|"); got != c.want {
			t.Errorf("%q: %q, want %q", c.q, got, c.want)
		}
	}
}

// GET /search/read answers the text alone until the archive is in memory,
// then the reading and completions.
func TestReadQuery(t *testing.T) {
	ctx := context.Background()
	e := testutil.New()
	a := newArchive(e)
	for _, j := range suggestJobs() {
		if err := a.Put(ctx, j); err != nil {
			t.Fatal(err)
		}
	}
	s := &Service{Archive: a}
	got, err := s.ReadQuery(ctx, "ai engineer intern lon")
	if err != nil || got.Read.Text != "ai engineer intern lon" || len(got.Suggestions) != 0 {
		t.Fatalf("cold: %+v %v", got, err)
	}
	a.waitFlights()
	if _, err := a.Recent(ctx, RecentDays); err != nil { // the warm-up may not have started yet
		t.Fatal(err)
	}
	got, err = s.ReadQuery(ctx, "ai engineer intern lon")
	if err != nil {
		t.Fatal(err)
	}
	if got.Read.RoleType != "internship" || strings.Join(got.Suggestions, "|") != "ai engineer intern London" {
		t.Fatalf("warm: read %+v suggestions %v", got.Read, got.Suggestions)
	}
	if got, _ = s.ReadQuery(ctx, "ai engineer in leeds"); got.Read.City != "Leeds" || got.Read.Chips[0].Source != SourceExplicit {
		t.Fatalf("pattern: %+v", got.Read)
	}
}
