package sources

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/esharif20/wavelength/services/ingest/internal/fetch"
	"github.com/esharif20/wavelength/services/ingest/internal/jobs"
)

// fixtureServer serves testdata files by path and answers 304 when the
// client sends the ETag it handed out.
func fixtureServer(t *testing.T, routes map[string]string) (*httptest.Server, *int) {
	t.Helper()
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		f, ok := routes[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		etag := `"` + f + `"`
		if r.Header.Get("If-None-Match") == etag {
			w.WriteHeader(304)
			return
		}
		b, err := os.ReadFile("testdata/" + f)
		if err != nil {
			t.Fatal(err)
		}
		w.Header().Set("ETag", etag)
		w.Write(b)
	}))
	t.Cleanup(srv.Close)
	return srv, &calls
}

func client() *fetch.Client {
	c := fetch.New("wavelength-test")
	c.Interval = 0
	return c
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

var now = time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)

func TestGreenhouse(t *testing.T) {
	srv, _ := fixtureServer(t, map[string]string{"/gh": "greenhouse.json"})
	s := Board(Greenhouse, "gocardless", jobs.Company{ID: "gocardless", Name: "GoCardless"})
	s.URL = srv.URL + "/gh"
	res, err := Fetch(context.Background(), client(), s, fetch.Validators{}, now)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Complete || len(res.Postings) != 2 {
		t.Fatalf("complete=%v n=%d", res.Complete, len(res.Postings))
	}
	p := res.Postings[0]
	if p.ATS.Type != "greenhouse" || p.ATS.Slug != "gocardless" || p.ATS.JobID == "" || p.Scope != "greenhouse:gocardless" {
		t.Fatalf("ats %+v scope %s", p.ATS, p.Scope)
	}
	if deref(p.Location.Country) != "GB" || deref(p.Location.City) != "London" {
		t.Fatalf("location %+v", p.Location)
	}
	if !strings.Contains(p.HTML, "<div") || strings.Contains(p.HTML, "&lt;div") {
		t.Fatal("content not unescaped")
	}
	if p.PublishedAt.IsZero() || p.URL == "" {
		t.Fatalf("published %v url %q", p.PublishedAt, p.URL)
	}
	// Second poll with the stored ETag writes nothing.
	if _, err := Fetch(context.Background(), client(), s, res.Validators, now); !errors.Is(err, fetch.ErrNotModified) {
		t.Fatalf("want 304, got %v", err)
	}
}

func TestLever(t *testing.T) {
	srv, _ := fixtureServer(t, map[string]string{"/lever": "lever.json"})
	s := Board(Lever, "palantir", jobs.Company{ID: "palantir", Name: "Palantir"})
	s.URL = srv.URL + "/lever"
	res, err := Fetch(context.Background(), client(), s, fetch.Validators{}, now)
	if err != nil {
		t.Fatal(err)
	}
	p := res.Postings[0]
	if p.Title != "Administrative Business Partner" || deref(p.Location.Country) != "SG" || p.Remote != "hybrid" {
		t.Fatalf("%q %v %s", p.Title, deref(p.Location.Country), p.Remote)
	}
	if len(p.Sections) != 3 || p.Sections[2].Heading != "What We Require" || len(p.Sections[2].Items) != 4 {
		t.Fatalf("sections %+v", p.Sections)
	}
	if !strings.Contains(p.Category, "Administrative") {
		t.Fatalf("category %q", p.Category)
	}
	if !strings.Contains(p.HTML, "right to work in Singapore") {
		t.Fatal("additional dropped")
	}
	if p.PublishedAt.Year() != 2026 {
		t.Fatalf("createdAt %v", p.PublishedAt)
	}
}

func TestAshby(t *testing.T) {
	srv, _ := fixtureServer(t, map[string]string{"/ashby": "ashby.json"})
	s := Board(Ashby, "synthesia", jobs.Company{ID: "synthesia", Name: "Synthesia"})
	s.URL = srv.URL + "/ashby"
	res, err := Fetch(context.Background(), client(), s, fetch.Validators{}, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Postings) != 2 {
		t.Fatalf("n=%d", len(res.Postings))
	}
	p := res.Postings[0]
	if deref(p.Location.Country) != "GB" || deref(p.Location.City) != "London" || p.Remote != "hybrid" {
		t.Fatalf("%+v %s", p.Location, p.Remote)
	}
	if deref(res.Postings[1].Location.Country) != "US" {
		t.Fatalf("second %+v", res.Postings[1].Location)
	}
}

func TestWorkableKeepsUKRowsOncePerURL(t *testing.T) {
	srv, _ := fixtureServer(t, map[string]string{"/boards/workable.xml": "workable.xml"})
	s := WorkableFeed()
	s.URL = srv.URL + "/boards/workable.xml"
	res, err := Fetch(context.Background(), client(), s, fetch.Validators{}, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Postings) != 2 {
		t.Fatalf("n=%d, want 2 (Berlin dropped, Manchester row collapsed)", len(res.Postings))
	}
	p := res.Postings[0]
	if p.ATS.Slug != "northwind-robotics" || p.ATS.JobID != "7F3A21B9C0" || deref(p.Location.City) != "London" || p.Seniority != "Entry level" || p.Remote != "onsite" {
		t.Fatalf("%+v %+v %q %s", p.ATS, p.Location, p.Seniority, p.Remote)
	}
	if !strings.Contains(p.HTML, "<h3>Requirements</h3>") {
		t.Fatal("description lost")
	}
	if res.Postings[1].Remote != "remote" || p.PublishedAt.Day() != 1 {
		t.Fatal("second row")
	}
}

func TestHNCurrentMonthTopLevelOnly(t *testing.T) {
	srv, calls := fixtureServer(t, map[string]string{"/search_by_date": "hn_stories.json", "/search": "hn_comments.json"})
	s := HNThread()
	s.URL = srv.URL
	res, err := Fetch(context.Background(), client(), s, fetch.Validators{}, now)
	if err != nil {
		t.Fatal(err)
	}
	if *calls != 2 || res.Complete {
		t.Fatalf("calls=%d complete=%v", *calls, res.Complete)
	}
	// 4 comments: 2 job posts, a "Location:" self-post and a reply.
	if len(res.Postings) != 2 {
		for _, p := range res.Postings {
			t.Log(p.Company.Name, "|", p.Title)
		}
		t.Fatalf("n=%d", len(res.Postings))
	}
	p := res.Postings[0]
	if p.Company.Name != "FutureSearch" || p.Title != "Research Scientist" || p.Remote != "remote" || deref(p.Location.Country) != "GB" {
		t.Fatalf("%q %q %s %+v", p.Company.Name, p.Title, p.Remote, p.Location)
	}
	if p.ATS != nil || !strings.HasPrefix(p.URL, "https://news.ycombinator.com/item?id=") {
		t.Fatal("hn ids")
	}
	if deref(res.Postings[1].Location.Country) != "GB" {
		t.Fatalf("second %+v", res.Postings[1].Location)
	}
}

func TestHNFallsBackToLatestThread(t *testing.T) {
	b, _ := os.ReadFile("testdata/hn_comments.json")
	ps, err := ParseHN(strings.NewReader(string(b)), "50716606", HNThread())
	if err != nil || len(ps) != 2 {
		t.Fatal(err, len(ps))
	}
	var r io.Reader = strings.NewReader(`{"hits":[]}`)
	if ps, _ := ParseHN(r, "1", HNThread()); len(ps) != 0 {
		t.Fatal("empty")
	}
}

func TestSlug(t *testing.T) {
	for in, want := range map[string]string{"Northwind Robotics Ltd": "northwind-robotics", "GoCardless": "gocardless", "Monzo Bank Limited": "monzo-bank"} {
		if got := Slug(in); got != want {
			t.Errorf("%q: %q want %q", in, got, want)
		}
	}
}

// e2e F9: every live Workable job had a whitespace-padded company name and
// no posted date; the feed pads its CDATA fields. Fields are trimmed, so
// the company is clean and the date parses.
func TestWorkableTrimsPaddedFields(t *testing.T) {
	feed := `<?xml version="1.0"?><source><job>
<title><![CDATA[
    Graduate Software Engineer
  ]]></title>
<date><![CDATA[
    Tue, 01 Dec 2026 09:12:00 UTC
  ]]></date>
<referencenumber><![CDATA[ AB12 ]]></referencenumber>
<url><![CDATA[ https://apply.workable.com/acme/j/AB12/ ]]></url>
<company><![CDATA[
    Acme Robotics Ltd
  ]]></company>
<city><![CDATA[ London ]]></city>
<country><![CDATA[ United Kingdom ]]></country>
<remote><![CDATA[ false ]]></remote>
<description><![CDATA[<p>Build things.</p>]]></description>
</job></source>`
	ps, err := ParseWorkable(strings.NewReader(feed), WorkableFeed())
	if err != nil || len(ps) != 1 {
		t.Fatalf("%d %v", len(ps), err)
	}
	p := ps[0]
	if p.Company.Name != "Acme Robotics Ltd" || p.Title != "Graduate Software Engineer" || p.URL != "https://apply.workable.com/acme/j/AB12/" || deref(p.Location.City) != "London" {
		t.Fatalf("%q %q %q %q", p.Company.Name, p.Title, p.URL, deref(p.Location.City))
	}
	if p.PublishedAt.IsZero() || p.PublishedAt.Day() != 1 {
		t.Fatalf("date %v", p.PublishedAt)
	}
}

// 2026-12-03: trimming the ref re-keyed every Workable job (new event_id,
// old one closed). The canonical key keeps the feed's raw ref and company,
// so it is the key archived jobs already have; display fields are trimmed.
func TestWorkableKeyKeepsRawRef(t *testing.T) {
	feed := `<?xml version="1.0"?><source><job>
<title><![CDATA[ Graduate Software Engineer ]]></title>
<referencenumber><![CDATA[
      85A14A8F39
    ]]></referencenumber>
<url><![CDATA[
      https://apply.workable.com/j/85A14A8F39
    ]]></url>
<company><![CDATA[
      Treatwell
    ]]></company>
<city><![CDATA[ London ]]></city>
<country><![CDATA[ United Kingdom ]]></country>
<description><![CDATA[<p>Build things.</p>]]></description>
</job></source>`
	ps, err := ParseWorkable(strings.NewReader(feed), WorkableFeed())
	if err != nil || len(ps) != 1 {
		t.Fatalf("%d %v", len(ps), err)
	}
	p := ps[0]
	// The key live events already carry: workable:treatwell:<padded ref>.
	if got, want := jobs.CanonicalKey(p), "workable:treatwell:\n      85A14A8F39\n    "; got != want {
		t.Fatalf("key %q, want %q", got, want)
	}
	if p.Company.Name != "Treatwell" || p.URL != "https://apply.workable.com/j/85A14A8F39" {
		t.Fatalf("display %q %q", p.Company.Name, p.URL)
	}
}

// e2e-live #17: "Full Stack Engineer | Ajax | London" (role first) showed
// "Full Stack Engineer" as the company and "Ajax" as the title. When the
// first field reads as a role and the second neither does nor is a place,
// they are swapped; the usual "Company | Role" order is untouched.
func TestHNRoleFirstLine(t *testing.T) {
	body := `{"hits":[
{"objectID":"1","parent_id":99,"created_at":"2026-12-01T10:00:00Z","comment_text":"Full Stack Engineer | Ajax | London | Full-time<p>more"},
{"objectID":"2","parent_id":99,"created_at":"2026-12-01T10:00:00Z","comment_text":"Lead Bank | Software Engineer | Remote (US)"},
{"objectID":"3","parent_id":99,"created_at":"2026-12-01T10:00:00Z","comment_text":"Senior Developer | London, UK | Onsite"},
{"objectID":"4","parent_id":99,"created_at":"2026-12-01T10:00:00Z","comment_text":"Acme Robotics | Founding Engineer | Berlin"},
{"objectID":"5","parent_id":99,"created_at":"2026-12-01T10:00:00Z","comment_text":"Backend Engineer | Remote | Full-time"},
{"objectID":"6","parent_id":99,"created_at":"2026-12-01T10:00:00Z","comment_text":"Data Scientist | Full-time | $150k"}]}`
	ps, err := ParseHN(strings.NewReader(body), "99", Source{ID: "hn"})
	if err != nil || len(ps) != 6 {
		t.Fatalf("%d postings, %v", len(ps), err)
	}
	want := [][2]string{{"Ajax", "Full Stack Engineer"}, {"Lead Bank", "Software Engineer"}, {"Senior Developer", "Senior Developer"}, {"Acme Robotics", "Founding Engineer"},
		// No employer named: never swapped to make a work mode or the terms
		// the company.
		{"Backend Engineer", "Backend Engineer"}, {"Data Scientist", "Data Scientist"}}
	for i, p := range ps {
		if i == 2 {
			// No company field at all: left as the poster wrote it.
			continue
		}
		if p.Company.Name != want[i][0] || p.Title != want[i][1] {
			t.Errorf("post %d: company %q title %q, want %q / %q", i+1, p.Company.Name, p.Title, want[i][0], want[i][1])
		}
	}
	if ps[0].Location.Country == nil {
		t.Errorf("post 1 location lost: %+v", ps[0].Location)
	}
}

func TestParseWorkableBoard(t *testing.T) {
	f, err := os.Open("testdata/workable_board.json")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	src := Board(WorkableBoard, "starling-bank", jobs.Company{ID: "starling", Name: "Starling Bank"})
	if !strings.Contains(src.URL, "/widget/accounts/starling-bank?details=true") {
		t.Fatalf("url %q", src.URL)
	}
	ps, err := parseWorkableBoard(f, src)
	if err != nil || len(ps) != 3 {
		t.Fatalf("%d postings, %v", len(ps), err)
	}
	p := ps[1]
	if p.ATS.Type != Workable || p.ATS.Slug != "starling-bank" || p.ATS.JobID == "" || p.Company.Name != "Starling Bank" {
		t.Errorf("ats %+v company %+v", p.ATS, p.Company)
	}
	if jobs.Seniority(p.Seniority, p.Title) != "grad" {
		t.Errorf("seniority from %q / %q", p.Seniority, p.Title)
	}
	if p.Location.City == nil || *p.Location.City != "Manchester" || p.Location.Country == nil || *p.Location.Country != "GB" {
		t.Errorf("location %+v", p.Location)
	}
	if p.PublishedAt.IsZero() || p.HTML == "" || p.Scope != "workable_board:starling-bank" {
		t.Errorf("posting %+v", p)
	}
}
