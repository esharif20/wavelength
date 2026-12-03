package companysig

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/blob"
)

var now = time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)

func day(n int) string { return now.AddDate(0, 0, -n).Format(time.RFC3339) }

func TestBandAndGrowth(t *testing.T) {
	for _, c := range []struct {
		n    int
		band string
	}{{0, BandUnknown}, {12, BandStartup}, {49, BandStartup}, {50, BandScaleUp}, {999, BandScaleUp}, {1000, BandLarge}} {
		if got := BandOf(c.n); got != c.band {
			t.Errorf("BandOf(%d) = %s", c.n, got)
		}
	}
	for _, c := range []struct {
		r, p int
		want string
	}{{10, 4, GrowthUp}, {10, 6, ""}, {4, 0, ""}, {5, 0, GrowthUp}, {3, 10, GrowthDown}, {6, 10, ""}, {0, 4, ""}} {
		if got := GrowthOf(c.r, c.p); got != c.want {
			t.Errorf("GrowthOf(%d, %d) = %q, want %q", c.r, c.p, got, c.want)
		}
	}
}

// Fictional companies: counts, windows, boards and facts.
func TestBuild(t *testing.T) {
	var jobs []Posting
	for i := 0; i < 6; i++ {
		jobs = append(jobs, Posting{CompanyID: "acme", CompanyName: " Acme\n", Title: "Engineer " + string(rune('A'+i)), URL: "https://boards.greenhouse.io/acme/1", PublishedAt: day(3 + i)})
	}
	jobs = append(jobs,
		Posting{CompanyID: "acme", CompanyName: "Acme", Title: "Engineer A", URL: "https://jobs.lever.co/acme/1", PublishedAt: day(3)}, // same role, second board
		Posting{CompanyID: "acme", CompanyName: "Acme", Title: "Old Role", URL: "https://acme.example/careers/1", PublishedAt: day(45)},
		Posting{CompanyID: "acme", CompanyName: "Acme", Title: "Gone", Closed: true, PublishedAt: day(2)},
		Posting{CompanyID: "acme", CompanyName: "Acme", Title: "Undated", PublishedAt: "0001-01-01T00:00:00Z"},
		Posting{CompanyID: "tiny", CompanyName: "Tiny Labs", Title: "Founding Engineer", URL: "https://jobs.ashbyhq.com/tiny/1", PublishedAt: day(1)},
		Posting{CompanyID: "twin", CompanyName: "Twin", Title: "Analyst", PublishedAt: day(1)},
	)
	facts := map[string]Facts{"acme": {QID: "Q1", Employees: 300, Founded: 2015}, "tiny labs": {QID: "Q2", Employees: 12}, "twin": {QID: "Q3", Employees: 20, Ambiguous: true}}
	s := Build(now, jobs, facts)
	a := s["acme"]
	if a.Name != "Acme" || a.Open != 8 || a.Recent != 6 || a.Prior != 1 || a.Band != BandScaleUp || a.Growth != GrowthUp ||
		a.Founded != 2015 || strings.Join(a.Boards, ",") != "careers,greenhouse,lever" {
		t.Fatalf("acme %+v", a)
	}
	if s["tiny"].Band != BandStartup || s["tiny"].Growth != "" {
		t.Fatalf("tiny %+v", s["tiny"])
	}
	// Ambiguous names show no band.
	if s["twin"].Band != BandUnknown || s["twin"].Wikidata != "" {
		t.Fatalf("twin %+v", s["twin"])
	}
	c := CoverageOf(s)
	if c.Companies != 3 || c.Banded != 2 || c.Jobs != 10 || c.BandedJobs != 9 {
		t.Fatalf("coverage %+v", c)
	}
}

// The query service's answer becomes facts: the item with a count wins,
// two items in different bands are ambiguous, an unmatched name is cached
// empty, and a 429 asks again next run.
func TestWikidataLookupAndRefresh(t *testing.T) {
	status := 200
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		asked = append(asked, string(b))
		if r.Header.Get("User-Agent") != "job-radar-company-signal/1.0" {
			t.Errorf("user agent %q", r.Header.Get("User-Agent"))
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, `{"results":{"bindings":[
 {"name":{"value":"Acme"},"item":{"value":"http://www.wikidata.org/entity/Q1"},"emp":{"value":"250"},"inc":{"value":"2015-01-01T00:00:00Z"}},
 {"name":{"value":"Acme"},"item":{"value":"http://www.wikidata.org/entity/Q1"},"emp":{"value":"300"}},
 {"name":{"value":"Acme"},"item":{"value":"http://www.wikidata.org/entity/Q9"}},
 {"name":{"value":"Twin"},"item":{"value":"http://www.wikidata.org/entity/Q3"},"emp":{"value":"20"}},
 {"name":{"value":"Twin"},"item":{"value":"http://www.wikidata.org/entity/Q4"},"emp":{"value":"5000"}}]}}`)
	}))
	defer srv.Close()
	w := Wikidata{Endpoint: srv.URL}
	c := Cache{Blob: blob.NewMem()}
	sigs := map[string]Signal{"a": {Name: "Acme", Open: 9}, "t": {Name: "Twin", Open: 3}, "n": {Name: "Nobody Ltd", Open: 1}}
	status = 429
	if n, err := Refresh(context.Background(), c, w, now, sigs); n != 0 || err != nil {
		t.Fatalf("rate limited: %d %v", n, err)
	}
	status = 200
	if n, err := Refresh(context.Background(), c, w, now, sigs); n != 3 || err != nil {
		t.Fatalf("refresh %d %v", n, err)
	}
	f, _ := c.Load(context.Background())
	if a := f["acme"]; a.QID != "Q1" || a.Employees != 300 || a.Founded != 2015 || a.Ambiguous {
		t.Fatalf("acme %+v", a)
	}
	if !f["twin"].Ambiguous || f["nobody ltd"].QID != "" || f["nobody ltd"].Checked.IsZero() {
		t.Fatalf("facts %+v", f)
	}
	// Cached for 30 days: nothing asked again until then.
	if n, _ := Refresh(context.Background(), c, w, now.Add(FactsTTL-time.Hour), sigs); n != 0 {
		t.Fatalf("asked again within the TTL: %d", n)
	}
	if n, _ := Refresh(context.Background(), c, w, now.Add(FactsTTL+time.Hour), sigs); n != 3 {
		t.Fatalf("not asked after the TTL: %d", n)
	}
	if !strings.Contains(asked[1], "wd%3AQ4830453") {
		t.Fatal("query does not require a business")
	}
}
