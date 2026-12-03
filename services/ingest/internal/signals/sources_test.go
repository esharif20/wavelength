package signals

import (
	"os"
	"testing"
	"time"

	"github.com/esharif20/wavelength/services/ingest/internal/jobs"
)

func open(t *testing.T, name string) *os.File {
	t.Helper()
	f, err := os.Open("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	return f
}

func TestClassifyHeadlines(t *testing.T) {
	cases := map[string]string{
		"Riverlane hits $1.2bn valuation with $140m Series D backed by NVIDIA and AMD": Funding,
		"Initiativ raises €4m to give commodity trading its 'Revolut moment'":          Funding,
		"Monzo secures £50m from new investors":                                        Funding,
		"Acme closes seed round led by Index":                                          Funding,
		"Acme raises £5m to launch its app in Europe":                                  Funding,
		"Wise launches a business account in Japan":                                    Launch,
		"Revolut unveils mortgages for UK customers":                                   Launch,
		"UK's AI ambitions collide with mounting safety fears":                         "",
		"11 early-stage Belgian startups to watch, according to VCs":                   "",
		"Monzo lands in hot water with the regulator":                                  "",
	}
	for h, want := range cases {
		if got := Classify(h); got != want {
			t.Errorf("%q: %q, want %q", h, got, want)
		}
	}
}

func TestMatcherUsesCapitalsAndBoundaries(t *testing.T) {
	m := NewMatcher([]Watched{{Company: jobs.Company{ID: "wise", Name: "Wise"}},
		{Company: jobs.Company{ID: "riverlane", Name: "Riverlane Ltd"}}})
	if got := m.Companies("Wise raises a round"); len(got) != 1 || got[0].ID != "wise" {
		t.Errorf("%v", got)
	}
	for _, h := range []string{"a wise move by VCs", "Otherwise launches", "Wiseman raises"} {
		if got := m.Companies(h); len(got) != 0 {
			t.Errorf("%q matched %v", h, got)
		}
	}
	// Legal suffixes are dropped, as in job ads.
	if got := m.Companies("Riverlane hits $1.2bn valuation"); len(got) != 1 {
		t.Errorf("riverlane: %v", got)
	}
}

func TestRSSFixtures(t *testing.T) {
	m := NewMatcher([]Watched{{Company: jobs.Company{ID: "riverlane", Name: "Riverlane"}},
		{Company: jobs.Company{ID: "initiativ", Name: "Initiativ"}}, {Company: jobs.Company{ID: "nvidia", Name: "Acme"}}})
	uk, err := ParseRSS(open(t, "uktn.xml"))
	if err != nil || len(uk) != 6 {
		t.Fatalf("uktn: %d items %v", len(uk), err)
	}
	got := RSSSignals(SrcUKTN, uk, m)
	if len(got) != 1 || got[0].Company.ID != "riverlane" || got[0].Type != Funding || got[0].At.IsZero() || got[0].EvidenceURL == "" {
		t.Fatalf("uktn signals %+v", got)
	}
	si, err := ParseRSS(open(t, "sifted.xml"))
	if err != nil || len(si) != 24 {
		t.Fatalf("sifted: %d items %v", len(si), err)
	}
	got = RSSSignals(SrcSifted, si, m)
	// Sifted also ran the Riverlane round, as its own evidence.
	if len(got) != 2 || got[0].Company.ID != "initiativ" || got[1].Company.ID != "riverlane" || got[1].Type != Funding {
		t.Fatalf("sifted signals %+v", got)
	}
	// The same item gives the same Event.
	if again := RSSSignals(SrcSifted, si, m); again[0].EventID() != got[0].EventID() {
		t.Error("event id not stable")
	}
}

func TestYCFixture(t *testing.T) {
	cs, err := ParseYC(open(t, "yc.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(cs) != 4 {
		t.Fatalf("%d UK companies, want 4 (the US one dropped)", len(cs))
	}
	ws := []Watched{
		{Company: jobs.Company{ID: "canos", Name: "Canos Ltd"}, Website: "canos.ai"},              // by domain
		{Company: jobs.Company{ID: "acyclic", Name: "Acyclic Labs Limited"}},                      // by name
		{Company: jobs.Company{ID: "other", Name: "Other"}, Website: "https://www.other.example"}, // absent
	}
	got := YCSignals(cs, ws)
	if len(got) != 2 {
		t.Fatalf("%+v", got)
	}
	for _, s := range got {
		if s.Type != Launch || s.Source != SrcYC || s.At.Year() < 2026 || s.Key == "" {
			t.Errorf("%+v", s)
		}
	}
}

func TestCompaniesHouseFixture(t *testing.T) {
	fs, err := ParseFilings(open(t, "ch_filing_history.json"))
	if err != nil || len(fs) != 3 {
		t.Fatalf("%d filings %v", len(fs), err)
	}
	w := Watched{Company: jobs.Company{ID: "acme", Name: "Acme"}, CHNumber: "12345678"}
	got := CHSignals(w, fs)
	if len(got) != 2 || got[0].Type != Funding || got[0].At != time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC) {
		t.Fatalf("%+v", got)
	}
}

func TestGitHubSpike(t *testing.T) {
	ts, err := ParseGitHubEvents(open(t, "github_events.json"))
	if err != nil || len(ts) != 3 {
		t.Fatalf("%v %v", ts, err)
	}
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	gen := func(lastWeek, perWeekBefore int) []time.Time {
		var out []time.Time
		for i := 0; i < lastWeek; i++ {
			out = append(out, now.Add(-time.Duration(i+1)*time.Hour))
		}
		for w := 1; w <= 3; w++ {
			for i := 0; i < perWeekBefore; i++ {
				out = append(out, now.Add(-time.Duration(w)*7*24*time.Hour-time.Duration(i+1)*time.Hour))
			}
		}
		// Something older shows the events reach back past 4 weeks.
		return append(out, now.Add(-40*24*time.Hour))
	}
	cases := []struct {
		name      string
		last, per int
		want      bool
	}{
		{"quiet org", 5, 2, false},
		{"jump from 5 to 30", 30, 5, true},
		{"busy as usual", 60, 50, false},
		{"under the minimum", 15, 0, false},
		{"from nothing to the minimum", 20, 0, true},
	}
	for _, c := range cases {
		if got, _, _ := Spike(gen(c.last, c.per), now); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
	// 300 events all within the last two weeks: no baseline, no claim.
	var busy []time.Time
	for i := 0; i < 300; i++ {
		busy = append(busy, now.Add(-time.Duration(i)*time.Hour))
	}
	if got, _, _ := Spike(busy, now); got {
		t.Error("spike claimed without a baseline")
	}
	w := Watched{Company: jobs.Company{ID: "acme", Name: "Acme"}, GitHubOrg: "acme"}
	if a, b := GitHubSignal(w, 30, 5, now), GitHubSignal(w, 31, 5, now.Add(time.Hour)); a.EventID() != b.EventID() {
		t.Error("one spike signal per org per week")
	}
}

func TestEventsMatchSchemaShape(t *testing.T) {
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	s := Signal{Type: Funding, Source: SrcUKTN, EvidenceURL: "https://u/1", At: now, Title: "Acme raises £5m",
		Company: jobs.Company{ID: "acme", Name: "Acme"}, Key: "g1"}
	e := s.Event(now)
	if e.Kind != "signal" || e.Source != "rss" || e.Signal == nil || e.Signal.Type != Funding || e.Signal.Source != SrcUKTN || len(e.EventID) != 16 {
		t.Fatalf("%+v", e)
	}
	h := HiringSoon(s.Company, []Entry{s.Entry(), {Type: Launch, Source: SrcYC, At: now.Add(-time.Hour), Title: "Launched"}}, now)
	if h.Kind != "hiring_soon" || h.Source != "radar" || len(h.Signals) != 2 || h.Signal != nil {
		t.Fatalf("%+v", h)
	}
	if h2 := HiringSoon(s.Company, []Entry{s.Entry(), {Type: Launch, Source: SrcYC, At: now.Add(-time.Hour)}}, now.Add(time.Hour)); h2.EventID != h.EventID {
		t.Error("hiring_soon id must not depend on when it was built")
	}
}
