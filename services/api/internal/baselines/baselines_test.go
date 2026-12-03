package baselines

import (
	"context"
	"testing"
	"time"
)

func i64(v int64) *int64 { return &v }

type fake []Sighting

func (f fake) ListSightings(context.Context, string, time.Time) ([]Sighting, error) {
	return append([]Sighting(nil), f...), nil
}

func TestSummarise(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	first := t0.Add(-9 * time.Hour)
	rows := []Sighting{
		{EventID: "a", Source: SourceLinkedIn, BaselineAt: t0, OursFirst: &first, LeadS: i64(3600), CompanyID: "x", Company: "X"},
		{EventID: "b", Source: SourceLinkedIn, BaselineAt: t0.Add(-time.Hour), OursFirst: &first, LeadS: i64(7200), CompanyID: "y", Company: "Y"},
		{EventID: "c", Source: SourceLinkedIn, BaselineAt: t0.Add(-2 * time.Hour), CompanyID: "z", Company: "Z"},
		{EventID: "d", Source: SourceLinkedIn, BaselineAt: t0.Add(-3 * time.Hour), CompanyID: "z", Company: "Z"},
		{EventID: "e", Source: SourceCapture, BaselineAt: t0, CompanyID: "w", Company: "W"},
		{EventID: "f", Source: SourceLinkedIn, BaselineAt: t0, OursFirst: &first, LeadS: i64(0), CompanyID: "x"}, // same moment: not ahead
	}
	r := Summarise(rows, 30)
	if r.LinkedIn.Seen != 5 || r.LinkedIn.HadFirst != 2 || r.LinkedIn.Missed != 2 {
		t.Fatalf("linkedin %+v", r.LinkedIn)
	}
	if r.LinkedIn.LeadMedianS != 3600 || r.LinkedIn.LeadP90S != 7200 {
		t.Fatalf("lead %+v", r.LinkedIn)
	}
	if r.Capture.Seen != 1 || r.Capture.Missed != 1 || r.Capture.HadFirst != 0 {
		t.Fatalf("capture %+v", r.Capture)
	}
	if len(r.MissedCompanies) != 2 || r.MissedCompanies[0].Company != "Z" || r.MissedCompanies[0].Count != 2 {
		t.Fatalf("missed %+v", r.MissedCompanies)
	}
	if r.Recent[len(r.Recent)-1].EventID != "d" {
		t.Fatalf("recent not newest first: %+v", r.Recent)
	}
}

func TestEmptyIsArraysNotNull(t *testing.T) {
	r := Summarise(nil, 30)
	if r.Recent == nil || r.MissedCompanies == nil {
		t.Fatal("nil slices marshal as null")
	}
}

func TestDaysClamp(t *testing.T) {
	now := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	s := &Service{Source: fake{}, Now: func() time.Time { return now }}
	for in, want := range map[int]int{0: 30, -4: 30, 7: 7, 9999: MaxDays} {
		r, _ := s.Baselines(context.Background(), "u", in)
		if r.Days != want {
			t.Fatalf("days %d -> %d, want %d", in, r.Days, want)
		}
	}
}
