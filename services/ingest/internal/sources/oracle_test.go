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

// oracleServer answers the three Oracle calls by what the finder asks for.
// list is the body of the UK page; details counts ad fetches and failID, when
// set, answers 500 for that requisition.
func oracleServer(t *testing.T, list []byte, failID string) (*httptest.Server, *int, *[]string) {
	t.Helper()
	detail, err := os.ReadFile("testdata/oracle_detail.json")
	if err != nil {
		t.Fatal(err)
	}
	facets, err := os.ReadFile("testdata/oracle_facets.json")
	if err != nil {
		t.Fatal(err)
	}
	details := 0
	var queries []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f := r.URL.Query().Get("finder")
		queries = append(queries, f)
		switch {
		case strings.HasSuffix(r.URL.Path, "/recruitingCEJobRequisitionDetails"):
			details++
			if failID != "" && strings.Contains(f, `"`+failID+`"`) {
				http.Error(w, "boom", 500)
				return
			}
			w.Write(detail)
		case strings.Contains(f, "locationId=300000000289276"):
			w.Write(list)
		case strings.HasSuffix(r.URL.Path, "/recruitingCEJobRequisitions"):
			w.Write(facets)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, &details, &queries
}

func oracleFixture(t *testing.T) []byte {
	b, err := os.ReadFile("testdata/oracle_list.json")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// manyOracle is a one-page UK list of n GB rows.
func manyOracle(n int) []byte {
	var rows []map[string]any
	for i := 0; i < n; i++ {
		rows = append(rows, map[string]any{"Id": fmt.Sprint(1000 + i), "Title": fmt.Sprint("Analyst ", i), "PostedDate": "2026-12-04",
			"PrimaryLocation": "LONDON, United Kingdom", "PrimaryLocationCountry": "GB"})
	}
	b, _ := json.Marshal(map[string]any{"items": []any{map[string]any{"TotalJobsCount": n, "requisitionList": rows}}})
	return b
}

func TestOracle(t *testing.T) {
	srv, details, queries := oracleServer(t, oracleFixture(t), "")
	s := Source{ID: "oracle:test-a", Kind: Oracle, Slug: "jpmc.fa.oraclecloud.com:CX_1001", URL: srv.URL}
	res, err := Fetch(context.Background(), client(), s, fetch.Validators{}, now)
	if err != nil {
		t.Fatal(err)
	}
	// The fixture holds two GB rows and one Irish row; the guard drops the latter.
	if !res.Complete || len(res.Postings) != 2 || *details != 2 {
		t.Fatalf("complete=%v n=%d details=%d", res.Complete, len(res.Postings), *details)
	}
	p := res.Postings[0]
	if p.Title != "Asset Servicing - Corporate Action Analyst" || p.SourceID != "210794875" {
		t.Fatalf("posting %+v", p)
	}
	if deref(p.Location.Country) != "GB" {
		t.Fatalf("location %+v", p.Location)
	}
	if want := "https://jpmc.fa.oraclecloud.com/hcmUI/CandidateExperience/en/sites/CX_1001/job/210794875"; p.URL != want {
		t.Fatalf("url %s", p.URL)
	}
	if p.PublishedAt.Format("2006-01-02") != "2026-12-04" {
		t.Fatalf("published %v", p.PublishedAt)
	}
	if !strings.Contains(p.HTML, "corporate action") || !strings.Contains(p.HTML, "Strong attention to detail") || !strings.Contains(p.HTML, "Process corporate action") {
		t.Fatalf("html %q", p.HTML)
	}
	if p.ATS.Type != "oracle" || p.ATS.Slug != s.Slug || p.Scope != s.ID || p.Source != "oracle" {
		t.Fatalf("ats %+v", p.ATS)
	}
	for _, q := range *queries {
		if strings.Contains(q, "limit=25") && !strings.Contains(q, "locationId=300000000289276") {
			t.Fatalf("list not filtered to the UK facet: %s", q)
		}
	}
	for _, q := range *queries {
		if strings.Contains(q, "siteNumber=CX_1001") {
			return
		}
	}
	t.Fatal("site number never sent")
}

func TestOracleCapAndCache(t *testing.T) {
	old := oracleDetailCap
	oracleDetailCap = 3
	t.Cleanup(func() { oracleDetailCap = old })
	srv, details, _ := oracleServer(t, manyOracle(5), "")
	s := Source{ID: "oracle:test-cap", Kind: Oracle, Slug: "h.example.com:CX_1", URL: srv.URL}
	res, err := Fetch(context.Background(), client(), s, fetch.Validators{}, now)
	if err != nil {
		t.Fatal(err)
	}
	// The listing was read in full: the two ads left over are named, not a reason to call the poll incomplete.
	if !res.Complete || len(res.Postings) != 3 || *details != 3 || len(res.Unread) != 2 {
		t.Fatalf("poll 1: complete=%v n=%d details=%d", res.Complete, len(res.Postings), *details)
	}
	// The board lists 5 even though only 3 ads were read: the health count is the listing, not the ads read.
	if res.Listed != 5 {
		t.Fatalf("listed %d, want 5", res.Listed)
	}
	// The second poll serves three from the cache and fetches the other two.
	res, err = Fetch(context.Background(), client(), s, fetch.Validators{}, now)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Complete || len(res.Postings) != 5 || *details != 5 || len(res.Unread) != 0 {
		t.Fatalf("poll 2: complete=%v n=%d details=%d", res.Complete, len(res.Postings), *details)
	}
}

func TestOracleDetailFailure(t *testing.T) {
	srv, _, _ := oracleServer(t, manyOracle(3), "1001")
	s := Source{ID: "oracle:test-fail", Kind: Oracle, Slug: "h.example.com:CX_1", URL: srv.URL}
	res, err := Fetch(context.Background(), client(), s, fetch.Validators{}, now)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Complete || len(res.Postings) != 2 || len(res.Unread) != 1 {
		t.Fatalf("complete=%v n=%d unread=%v", res.Complete, len(res.Postings), res.Unread)
	}
}

func TestOracleNoUKFacet(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"items":[{"TotalJobsCount":0,"requisitionList":[],"locationsFacet":[{"Id":1,"Name":"France","TotalCount":2}]}]}`))
	}))
	t.Cleanup(srv.Close)
	s := Source{ID: "oracle:test-nouk", Kind: Oracle, Slug: "h.example.com:CX_1", URL: srv.URL}
	if _, err := Fetch(context.Background(), client(), s, fetch.Validators{}, now); err == nil {
		t.Fatal("want an error when the site has no UK facet")
	}
}

func TestOracleBadSlug(t *testing.T) {
	s := Source{ID: "oracle:bad", Kind: Oracle, Slug: "nocolon"}
	if _, err := Fetch(context.Background(), client(), s, fetch.Validators{}, now); err == nil {
		t.Fatal("want a slug error")
	}
}
