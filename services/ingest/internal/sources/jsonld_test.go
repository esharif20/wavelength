package sources

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/time/rate"

	"github.com/esharif20/wavelength/services/ingest/internal/jobs"

	"github.com/esharif20/wavelength/services/ingest/internal/fetch"
)

// jsonldSite serves the recorded robots.txt, sitemap and two job pages
// (a Phenom JSON-LD page and a SuccessFactors microdata page), with
// {{base}} filled in, ETags on pages and a 404 for the closed role.
func jsonldSite(t *testing.T) (*httptest.Server, map[string]int) {
	t.Helper()
	old := jsonldRate
	jsonldRate = rate.Inf
	t.Cleanup(func() { jsonldRate = old })
	routes := map[string]string{
		"/robots.txt":  "jsonld_robots.txt",
		"/sitemap.xml": "jsonld_sitemap.xml",
		"/global/en/job/TAKEGLOBALR051960ENGLOBAL/Loyalty-Growth-Manager":                 "jsonld_phenom.html",
		"/BTGroup/job/Cheltenham-Software-Engineering-Professional-GL50-1BA/55445-en_GB/": "jsonld_sf.html",
	}
	var mu sync.Mutex
	calls := map[string]int{}
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		calls[r.URL.Path]++
		mu.Unlock()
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
		w.Write([]byte(strings.ReplaceAll(string(b), "{{base}}", srv.URL)))
	}))
	t.Cleanup(srv.Close)
	return srv, calls
}

func TestJSONLDSource(t *testing.T) {
	srv, calls := jsonldSite(t)
	s := Source{ID: "jsonld:test-a", Kind: JSONLD, Slug: "test-a", URL: srv.URL + "/robots.txt"}
	res, err := Fetch(context.Background(), client(), s, fetch.Validators{}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Postings) != 2 {
		t.Fatalf("want 2 postings, got %d", len(res.Postings))
	}
	if !res.Complete || len(res.Gone) != 0 {
		t.Errorf("a listed page that 404s and was never a job: complete=%v gone=%v", res.Complete, res.Gone)
	}
	if calls["/private/job/secret"] != 0 {
		t.Errorf("fetched a path robots.txt disallows")
	}
	if calls["/c/technology-jobs"] != 0 || calls["/"] != 0 {
		t.Errorf("fetched a non-job page: %v", calls)
	}
	byTitle := map[string]int{}
	for i, p := range res.Postings {
		byTitle[p.Title] = i
	}
	ph := res.Postings[byTitle["Loyalty & Growth Manager"]]
	if ph.SourceID != "R_051960" || deref(ph.Location.Country) != "IL" || ph.PublishedAt.Format("2006-01-02") != "2026-11-14" ||
		!strings.Contains(ph.HTML, "<li>SQL and experimentation</li>") || ph.Company.Name != "Takeaway" || ph.ATS.Type != JSONLD {
		t.Errorf("phenom: %+v loc=%v", ph, deref(ph.Location.Country))
	}
	sf := res.Postings[byTitle["Software Engineering Professional"]]
	if deref(sf.Location.Country) != "GB" || sf.PublishedAt.Format("2006-01-02") != "2026-10-23" || !strings.Contains(sf.HTML, "Career Grade") {
		t.Errorf("successfactors: country=%q city=%q published=%v html=%d", deref(sf.Location.Country), deref(sf.Location.City), sf.PublishedAt, len(sf.HTML))
	}

	// A second poll with the same sitemap lastmods fetches no page again.
	before := calls["/global/en/job/TAKEGLOBALR051960ENGLOBAL/Loyalty-Growth-Manager"]
	res2, err := Fetch(context.Background(), client(), s, fetch.Validators{}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(res2.Postings) != 2 || calls["/global/en/job/TAKEGLOBALR051960ENGLOBAL/Loyalty-Growth-Manager"] != before {
		t.Errorf("repoll refetched an unchanged page: %d postings, calls %v", len(res2.Postings), calls)
	}
}

// A page whose lastmod moved is fetched with its ETag; a 304 keeps the
// posting without parsing it again.
func TestJSONLDConditionalGet(t *testing.T) {
	srv, calls := jsonldSite(t)
	s := Source{ID: "jsonld:test-b", Kind: JSONLD, Slug: "test-b", URL: srv.URL + "/robots.txt"}
	if _, err := Fetch(context.Background(), client(), s, fetch.Validators{}, time.Now()); err != nil {
		t.Fatal(err)
	}
	page := srv.URL + "/global/en/job/TAKEGLOBALR051960ENGLOBAL/Loyalty-Growth-Manager"
	v, _ := jsonldSeen.Load(s.ID + "|" + page)
	pg := v.(jsonldPage)
	pg.lastmod = "2026-01-01"
	jsonldSeen.Store(s.ID+"|"+page, pg)
	res, err := Fetch(context.Background(), client(), s, fetch.Validators{}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if calls["/global/en/job/TAKEGLOBALR051960ENGLOBAL/Loyalty-Growth-Manager"] != 2 || len(res.Postings) != 2 {
		t.Errorf("calls %v postings %d", calls, len(res.Postings))
	}
}

func TestJSONLDEmptySitemapIsAnError(t *testing.T) {
	old := jsonldRate
	jsonldRate = rate.Inf
	defer func() { jsonldRate = old }()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/sitemap.xml" {
			w.Write([]byte(`<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9"></urlset>`))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()
	_, err := Fetch(context.Background(), client(), Source{ID: "jsonld:e", Kind: JSONLD, URL: srv.URL + "/robots.txt"}, fetch.Validators{}, time.Now())
	if err == nil {
		t.Fatal("an empty sitemap must not read as a board with every job closed")
	}
}

func TestRobots(t *testing.T) {
	rb := parseRobots(strings.NewReader("User-agent: Googlebot\nDisallow: /\n\nUser-agent: *\nDisallow: /search\nDisallow: */apply\nAllow: /search/jobs\nDisallow: /*.pdf$\nSitemap: https://x/s.xml\n"))
	cases := map[string]bool{
		"/job/1": true, "/search": false, "/search/jobs/1": true, "/job/1/apply": false,
		"/a.pdf": false, "/a.pdf?x": true,
	}
	for p, want := range cases {
		if got := rb.allowed(p); got != want {
			t.Errorf("%s: %v", p, got)
		}
	}
	if len(rb.sitemaps) != 1 {
		t.Errorf("sitemaps %v", rb.sitemaps)
	}
}

// A job page seen before that now answers 404 is reported Gone.
func TestJSONLDGonePage(t *testing.T) {
	srv, _ := jsonldSite(t)
	s := Source{ID: "jsonld:test-c", Kind: JSONLD, Slug: "test-c", URL: srv.URL + "/robots.txt"}
	gonePage := srv.URL + "/global/en/job/GONE/Closed-Role"
	jsonldSeen.Store(s.ID+"|"+gonePage, jsonldPage{lastmod: "2026-10-01", job: true, p: jobs.Posting{SourceID: "R_GONE"}})
	res, err := Fetch(context.Background(), client(), s, fetch.Validators{}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Gone) != 1 || res.Gone[0] != "R_GONE" || !res.Complete {
		t.Fatalf("gone %v complete %v", res.Gone, res.Complete)
	}
}
