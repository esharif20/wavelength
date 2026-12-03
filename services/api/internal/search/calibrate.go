package search

import (
	"context"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/store"

	"github.com/esharif20/wavelength/services/api/internal/verdict"
)

// Bar is a subscription's calibrated bar: the score of the k-th best job
// posted in the last RecentDays that vj lets through (removed jobs, junk
// titles and duplicate postings don't count), and how many passed. A job
// with no usable posted date counts by its arrival. The posted date, not
// the arrival, is what spreads over a month: the archive was backfilled
// on 2026-12-03, so every job then "arrived" that day, and an older open
// posting would otherwise stand in for a month of new ones. With fewer
// than k passing there is too little to rank against: it answers 0, 0 and
// the caller keeps its bar (a tiny archive would otherwise put every job,
// however unrelated, above).
//
// Raw cosines between bge vectors are compressed into a narrow band that
// differs per query, so one fixed bar either never fires or always does
// (2026-12-03: the owner's best search score was .682 against .69, and no
// push reached the owner in 7 days). A rank in the subscription's own
// distribution means the same thing for every subscription: a new job
// that beats today's k-th best is pushed, about k per RecentDays.
func (a *Archive) Bar(ctx context.Context, q []float64, k int, vj *verdict.Judge) (float64, int, error) {
	jobs, err := a.Recent(ctx, RecentDays)
	if err != nil {
		return 0, 0, err
	}
	now := time.Now()
	if a.Now != nil {
		now = a.Now()
	}
	bar, n := kthBest(dedupeResults(RankJudged(jobs, q, 0, vj), now), jobs, k, now)
	return bar, n, nil
}

// kthBest is Bar over results already ranked (score order) and deduped.
func kthBest(rs []Result, jobs []Job, k int, now time.Time) (float64, int) {
	arrived := make(map[string]time.Time, len(jobs))
	for _, j := range jobs {
		arrived[j.EventID] = j.ArrivedAt
	}
	var scores []float64
	for _, r := range rs {
		if r.Outcome == OutcomeRemoved || JunkTitle(r.Title) {
			continue
		}
		at, ok := Posted(r.PublishedAt, now)
		if !ok {
			at = arrived[r.EventID]
		}
		if now.Sub(at) > RecentDays*24*time.Hour {
			continue
		}
		scores = append(scores, r.Score)
	}
	if k < 1 || len(scores) < k {
		return 0, 0
	}
	return scores[k-1], len(scores)
}

// CalibrateSub is core.Service.Calibrate: a job subscription's bar under
// its owner's rules, gate and facts, as search judges them. On a cold
// instance it answers n 0 (the subscription keeps its bar) and warms the
// scan, rather than holding a profile save for the scan (108 s cold).
func (s *Service) CalibrateSub(ctx context.Context, sub store.Subscription, vec []float64, k int) (float64, int, error) {
	if !s.Archive.Warm(ctx, RecentDays) {
		return 0, 0, nil
	}
	vj := verdict.WithGate(sub.Rules, nil)
	if v, err := s.Profiles.Load(ctx, sub.OwnerUID); err == nil {
		mean, err := s.Archive.Mean(ctx, RecentDays)
		if err != nil {
			return 0, 0, err
		}
		vj = JudgeFor(v, mean, sub.Weights, sub.Rules, s.Hide)
	}
	return s.Archive.Bar(ctx, vec, k, vj)
}
