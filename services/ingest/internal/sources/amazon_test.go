package sources

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/esharif20/wavelength/services/ingest/internal/fetch"
)

func TestAmazon(t *testing.T) {
	b, err := os.ReadFile("testdata/amazon_search.json")
	if err != nil {
		t.Fatal(err)
	}
	var query string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.RawQuery
		w.Write(b)
	}))
	t.Cleanup(srv.Close)
	s := Source{ID: "amazon:GBR", Kind: Amazon, Slug: "GBR", URL: srv.URL}
	res, err := Fetch(context.Background(), client(), s, fetch.Validators{}, now)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(query, "normalized_country_code%5B%5D=GBR") {
		t.Fatalf("query %s", query)
	}
	// Two GB rows and one German row; the country guard drops the latter.
	if !res.Complete || len(res.Postings) != 2 {
		t.Fatalf("complete=%v n=%d", res.Complete, len(res.Postings))
	}
	p := res.Postings[0]
	if p.Title != "Corporate Investigations Manager - EMEA, Corporate Security" || deref(p.Location.Country) != "GB" || deref(p.Location.City) != "London" {
		t.Fatalf("posting %+v", p)
	}
	if !strings.HasPrefix(p.URL, "https://www.amazon.jobs/en-gb/jobs/") || p.ATS.JobID != p.SourceID || p.Scope != "amazon:GBR" {
		t.Fatalf("url %s ats %+v", p.URL, p.ATS)
	}
	if p.PublishedAt.Format("2006-01-02") != "2026-12-03" {
		t.Fatalf("published %v", p.PublishedAt)
	}
	if p.HTML == "" || !strings.Contains(p.HTML, "Basic qualifications") {
		t.Fatalf("html %q", p.HTML)
	}
}

func TestAmazonPagingBound(t *testing.T) {
	pages := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pages++
		var js []map[string]any
		for i := 0; i < amazonPage; i++ {
			js = append(js, map[string]any{"id_icims": fmt.Sprint(pages*1000 + i), "title": "Engineer", "city": "London", "country_code": "GBR",
				"posted_date": "December  3, 2026", "job_path": "/en-gb/jobs/1/x", "description": "d"})
		}
		json.NewEncoder(w).Encode(map[string]any{"hits": 5000, "jobs": js})
	}))
	t.Cleanup(srv.Close)
	s := Source{ID: "amazon:GBR", Kind: Amazon, Slug: "GBR", URL: srv.URL}
	res, err := Fetch(context.Background(), client(), s, fetch.Validators{}, now)
	if err != nil {
		t.Fatal(err)
	}
	if res.Complete || pages != amazonMaxPages || len(res.Postings) != amazonMaxPages*amazonPage {
		t.Fatalf("complete=%v pages=%d n=%d", res.Complete, pages, len(res.Postings))
	}
}
