package search

import (
	"testing"
	"time"
)

// e2e-live #16: one posting listed twice (the same apply URL, or the same
// title at the same company; one copy dated, one "date unknown") shows
// once: the dated copy, else the better score. Order is kept.
func TestDedupeResults(t *testing.T) {
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	rs := []Result{
		{EventID: "a1", Title: "Graduate Software Engineer - Bridgend", Company: Company{Name: "Grayce"}, URL: "https://x.io/a", Score: 0.9},
		{EventID: "b1", Title: "SRE Career | Site Reliability Engineer", Company: Company{Name: "_nology"}, URL: "https://Jobs.example/1/", Score: 0.85, PublishedAt: "2026-12-01"},
		{EventID: "c", Title: "Backend Engineer", Company: Company{Name: "Acme"}, URL: "https://acme.io/c", Score: 0.8},
		{EventID: "a2", Title: "graduate software engineer -  Bridgend ", Company: Company{Name: "Grayce "}, URL: "https://x.io/other", Score: 0.7, PublishedAt: "2026-12-02"},
		{EventID: "b2", Title: "Site Reliability Engineer", Company: Company{Name: "_nology"}, URL: "https://jobs.example/1#apply", Score: 0.6, PublishedAt: "2026-12-01"},
		{EventID: "d", Title: "Backend Engineer", Company: Company{Name: ""}, URL: "", Score: 0.5},
		{EventID: "e", Title: "Backend Engineer", Company: Company{Name: ""}, URL: "", Score: 0.4},
	}
	got := dedupeResults(rs, now)
	var ids []string
	for _, r := range got {
		ids = append(ids, r.EventID)
	}
	// a2 (dated) wins over a1 (undated) and stays where it ranked; b2
	// shares b1's URL. Jobs with no company and no URL are never merged.
	want := []string{"b1", "c", "a2", "d", "e"}
	if len(ids) != len(want) {
		t.Fatalf("got %v want %v", ids, want)
	}
	for i := range want {
		if ids[i] != want[i] {
			t.Fatalf("got %v want %v", ids, want)
		}
	}
}
