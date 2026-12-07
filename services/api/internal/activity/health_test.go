package activity

import (
	"context"
	"testing"
	"time"
)

func TestHealth(t *testing.T) {
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	ago := func(d time.Duration) time.Time { return now.Add(-d) }
	today, yday := "2026-12-04", "2026-12-03"
	cases := []struct {
		name string
		in   []Source
		chk  func(t *testing.T, r HealthReport)
	}{
		{"empty", nil, func(t *testing.T, r HealthReport) {
			if r.Sources != 0 || r.Fresh != 0 || r.OldestGood != nil || r.OKRate != 0 || r.Stale == nil || r.OpenBreakers == nil || r.PerSource == nil {
				t.Fatalf("%+v", r)
			}
		}},
		{"fresh and stale", []Source{
			{ID: "b", LastGoodAt: ago(25 * time.Hour)},
			{ID: "a", LastGoodAt: ago(time.Hour)},
			{ID: "c"}, // never good
			{ID: "d", LastGoodAt: ago(24 * time.Hour)},
		}, func(t *testing.T, r HealthReport) {
			if r.Sources != 4 || r.Fresh != 2 || len(r.Stale) != 2 || r.Stale[0] != "b" || r.Stale[1] != "c" {
				t.Fatalf("%+v", r)
			}
			if r.OldestGood == nil || !r.OldestGood.Equal(ago(25*time.Hour)) {
				t.Fatalf("oldest %v", r.OldestGood)
			}
			if r.PerSource[2].LastGoodAt != nil {
				t.Fatal("never-good source should have null last_good_at")
			}
		}},
		{"open vs half_open", []Source{
			{ID: "open", Breaker: "open", BreakerUntil: now.Add(time.Minute), Fails: 5, Error: "http 500"},
			{ID: "half", Breaker: "open", BreakerUntil: ago(time.Minute), Fails: 5},
			{ID: "closed", BreakerUntil: ago(time.Hour)},
		}, func(t *testing.T, r HealthReport) {
			if len(r.OpenBreakers) != 2 {
				t.Fatalf("%+v", r.OpenBreakers)
			}
			h, o := r.OpenBreakers[0], r.OpenBreakers[1]
			if h.ID != "half" || h.State != "half_open" || o.ID != "open" || o.State != "open" || o.Fails != 5 || o.Error != "http 500" {
				t.Fatalf("%+v", r.OpenBreakers)
			}
			if r.PerSource[0].BreakerState != "" || r.PerSource[1].BreakerState != "half_open" || r.PerSource[2].BreakerState != "open" {
				t.Fatalf("%+v", r.PerSource)
			}
		}},
		{"day counts only today, ok_rate mean", []Source{
			{ID: "a", Day: today, DayOpened: 3, DayClosed: 1, OKRate: 1},
			{ID: "b", Day: yday, DayOpened: 40, DayClosed: 20, OKRate: 0.5},
			{ID: "c", Day: today, DayOpened: 2, DayClosed: 4, OKRate: 0},
			{ID: "d", OKRate: 0.5, DayOpened: 9},
		}, func(t *testing.T, r HealthReport) {
			if r.NewToday != 5 || r.ClosedToday != 5 {
				t.Fatalf("%d %d", r.NewToday, r.ClosedToday)
			}
			if r.OKRate != 0.5 {
				t.Fatalf("ok_rate %v", r.OKRate)
			}
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) { c.chk(t, Health(c.in, now)) })
	}
}

type fixedSources []Source

func (f fixedSources) List(context.Context) ([]Source, error) { return f, nil }

func TestSourcesHealthUsesServiceClock(t *testing.T) {
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	s := &Service{Sources: fixedSources{{ID: "a", LastGoodAt: now.Add(-time.Hour)}}, Now: func() time.Time { return now }}
	r, err := s.SourcesHealth(context.Background())
	if err != nil || r.Fresh != 1 {
		t.Fatalf("%+v %v", r, err)
	}
}

// A signal source (news feed, YC directory) lists no jobs: its row says so, so 0 jobs is not read as broken.
func TestHealthMarksSignalSources(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	r := Health([]Source{{ID: "rss:sifted", Signal: true, LastGoodAt: now.Add(-time.Hour)}, {ID: "workday:lbg"}}, now)
	if len(r.PerSource) != 2 || r.PerSource[0].ID != "rss:sifted" || !r.PerSource[0].Signal || r.PerSource[1].Signal {
		t.Fatalf("%+v", r.PerSource)
	}
	if r.Fresh != 1 || len(r.Stale) != 1 || r.Stale[0] != "workday:lbg" {
		t.Fatalf("%+v", r)
	}
}
