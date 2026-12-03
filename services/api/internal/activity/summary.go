package activity

import (
	"context"
	"errors"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/core"
	"github.com/esharif20/wavelength/services/api/internal/search"
)

// Summary is GET /activity/summary: today's (UTC) funnel for the owner,
// uncapped, where GET /activity lists only the last FeedSize events.
// Scanned counts open jobs that arrived today, plus any job delivered to
// the owner today that arrived earlier (an inbox fill); Passed those no
// hard rule, junk-title rule or relevance gate removed; Above those also
// over the bar; Picked those of the Above that were delivered today. All
// four judge by the profile as it is now, as the inbox does, so
// Picked <= Above <= Passed <= Scanned (e2e-live P0 #4 showed "0 above,
// 9 picked": picks were counted from fills and old scores).
type Summary struct {
	Day             string         `json:"day"`
	Scanned         int            `json:"scanned"`
	Passed          int            `json:"passed"`
	Above           int            `json:"above"`
	Picked          int            `json:"picked"`
	RemovedByReason map[string]int `json:"removed_by_reason"`
	// Yesterday is the same funnel for the day before, from the same scan
	// and judged by the profile as it is now, so the dock can show a
	// day-on-day change. Nil when there is no profile.
	Yesterday *Funnel `json:"yesterday,omitempty"`
}

// Funnel is one day's four counts.
type Funnel struct {
	Scanned int `json:"scanned"`
	Passed  int `json:"passed"`
	Above   int `json:"above"`
	Picked  int `json:"picked"`
}

// RuleJunkTitle is the summary's reason for a title that names no role.
const RuleJunkTitle = "junk_title"

// Summary computes today's funnel against the profile as search judges it.
func (s *Service) Summary(ctx context.Context, uid string) (Summary, error) {
	v, err := s.Profiles.Load(ctx, uid)
	now := s.Now().UTC()
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	out := Summary{Day: day.Format("2006-01-02"), RemovedByReason: map[string]int{}}
	if errors.Is(err, core.ErrNoProfile) {
		return out, nil // no CV yet: an empty funnel (e2e-live #25)
	}
	if err != nil {
		return out, err
	}
	// The shared RecentDays scan (search, the inbox dots): it holds the
	// fill jobs delivered today, and a 1-day scan would be a second scan.
	jobs, err := s.Archive.Recent(ctx, search.RecentDays)
	if err != nil {
		return out, err
	}
	yday := day.AddDate(0, 0, -1)
	ds, err := s.Store.ListDeliveriesSince(ctx, v.Sub.ID, yday.Format(time.RFC3339Nano))
	if err != nil {
		return out, err
	}
	// Which day each shown job was delivered on: 0 today, 1 yesterday.
	delivered := [2]map[string]bool{{}, {}}
	for _, d := range ds {
		if d.Kind != "job" || d.BelowBar || d.ClosedAt != nil {
			continue
		}
		t, err := time.Parse(time.RFC3339Nano, d.Hops.Delivered)
		if err != nil {
			continue
		}
		if !t.Before(day) {
			delivered[0][d.EventID] = true
		} else {
			delivered[1][d.EventID] = true
		}
	}
	mean, err := s.Archive.Mean(ctx, search.RecentDays)
	if err != nil {
		return out, err
	}
	gate := core.NewGate(mean, v.Sub.Spokes, v.Sub.Weights)
	// A day holds the open jobs that arrived on it, plus any delivered on it
	// that arrived earlier (an inbox fill). A job delivered today counts
	// today only.
	var days [2][]search.Job
	removed := [2]map[string]int{out.RemovedByReason, {}}
	var f [2]Funnel
	for _, j := range jobs {
		if j.Lifecycle == "closed" {
			continue
		}
		i := -1
		switch {
		case !j.ArrivedAt.Before(day) || delivered[0][j.EventID]:
			i = 0
		case !j.ArrivedAt.Before(yday) || delivered[1][j.EventID]:
			i = 1
		}
		if i < 0 {
			continue
		}
		f[i].Scanned++
		if search.JunkTitle(j.Title) {
			removed[i][RuleJunkTitle]++
			continue
		}
		days[i] = append(days[i], j)
	}
	for i := range days {
		for _, r := range search.RankGated(days[i], v.Vector, v.Sub.Threshold, v.Sub.Rules, gate) {
			switch r.Outcome {
			case search.OutcomeRemoved:
				removed[i][r.Rule]++
			case search.OutcomeAbove:
				f[i].Passed++
				f[i].Above++
				if delivered[i][r.EventID] {
					f[i].Picked++
				}
			default:
				f[i].Passed++
			}
		}
	}
	out.Scanned, out.Passed, out.Above, out.Picked = f[0].Scanned, f[0].Passed, f[0].Above, f[0].Picked
	out.Yesterday = &f[1]
	return out, nil
}
