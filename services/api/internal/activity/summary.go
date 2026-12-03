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
	ds, err := s.Store.ListDeliveriesSince(ctx, v.Sub.ID, day.Format(time.RFC3339Nano))
	if err != nil {
		return out, err
	}
	delivered := map[string]bool{}
	for _, d := range ds {
		if d.Kind == "job" && !d.BelowBar && d.ClosedAt == nil {
			delivered[d.EventID] = true
		}
	}
	mean, err := s.Archive.Mean(ctx, search.RecentDays)
	if err != nil {
		return out, err
	}
	gate := core.NewGate(mean, v.Sub.Spokes, v.Sub.Weights)
	var today []search.Job
	for _, j := range jobs {
		if j.Lifecycle == "closed" || j.ArrivedAt.Before(day) && !delivered[j.EventID] {
			continue
		}
		out.Scanned++
		if search.JunkTitle(j.Title) {
			out.RemovedByReason[RuleJunkTitle]++
			continue
		}
		today = append(today, j)
	}
	for _, r := range search.RankGated(today, v.Vector, v.Sub.Threshold, v.Sub.Rules, gate) {
		switch r.Outcome {
		case search.OutcomeRemoved:
			out.RemovedByReason[r.Rule]++
		case search.OutcomeAbove:
			out.Passed++
			out.Above++
			if delivered[r.EventID] {
				out.Picked++
			}
		default:
			out.Passed++
		}
	}
	return out, nil
}
