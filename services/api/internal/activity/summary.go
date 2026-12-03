package activity

import (
	"context"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/core"
	"github.com/esharif20/wavelength/services/api/internal/search"
)

// Summary is GET /activity/summary: today's (UTC) funnel for the owner,
// uncapped, where GET /activity lists only the last FeedSize events.
// Scanned counts open jobs that arrived today; Passed those no hard rule,
// junk-title rule or relevance gate removed; Above those also over the
// bar; Picked the jobs delivered to the owner today.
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
	if err != nil {
		return Summary{}, err
	}
	now := s.Now().UTC()
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	out := Summary{Day: day.Format("2006-01-02"), RemovedByReason: map[string]int{}}
	jobs, err := s.Archive.Recent(ctx, 1)
	if err != nil {
		return out, err
	}
	mean, err := s.Archive.Mean(ctx, search.RecentDays)
	if err != nil {
		return out, err
	}
	gate := core.NewGate(mean, v.Sub.Spokes, v.Sub.Weights)
	var today []search.Job
	for _, j := range jobs {
		if j.Lifecycle == "closed" || j.ArrivedAt.Before(day) {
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
		default:
			out.Passed++
		}
	}
	ds, err := s.Store.ListDeliveriesSince(ctx, v.Sub.ID, day.Format(time.RFC3339Nano))
	if err != nil {
		return out, err
	}
	for _, d := range ds {
		if d.Kind == "job" && !d.BelowBar {
			out.Picked++
		}
	}
	return out, nil
}
