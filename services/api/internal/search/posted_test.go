package search

import (
	"testing"
	"time"
)

func TestPostedAndRecency(t *testing.T) {
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	cases := map[string]string{
		"2026-11-20T09:00:00Z": PostedRecent,
		"2026-11-20":           PostedRecent,
		"2026-10-01T00:00:00Z": PostedOld,
		"":                     PostedUnknown,
		"0001-01-01T00:00:00Z": PostedUnknown,
		"1970-01-01T00:00:00Z": PostedUnknown,
		"2027-06-01T00:00:00Z": PostedUnknown,
		"yesterday":            PostedUnknown,
	}
	for in, want := range cases {
		if got := Recency(in, now, RecentDays); got != want {
			t.Errorf("%q: %s, want %s", in, got, want)
		}
	}
}

func TestJunkTitle(t *testing.T) {
	for _, s := range []string{"Full-time", "full time", "Part-time", "Permanent", "Contract", "Internship", "Remote", "Job", "General Application", " - ", "Open Application"} {
		if !JunkTitle(s) {
			t.Errorf("%q not junk", s)
		}
	}
	for _, s := range []string{"Software Engineer", "Full-time Software Engineer", "Machine Learning Intern", "Contract Data Engineer", "SRE"} {
		if JunkTitle(s) {
			t.Errorf("%q junk", s)
		}
	}
}
