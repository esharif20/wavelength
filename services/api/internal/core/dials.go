package core

import (
	"context"
	"log/slog"
	"strconv"

	"github.com/esharif20/wavelength/services/api/internal/steer"
	"github.com/esharif20/wavelength/services/api/internal/store"
	"github.com/esharif20/wavelength/services/api/internal/vec"
)

// Radar v2: a profile's dials add to the CV match and never take from it
// (steer.Score). The bar is the CV match's own k-th best of the month
// (calibrate on the base), so moving a dial never moves the bar; a job is
// above it when its full score clears the bar and its CV match alone is
// within DialDelta of it (Above).

// DialDelta is how far under the bar the CV match alone may be for the
// dials to lift a job over it. 0.05 is one full dial (steer.Kappa) on a
// job 1σ along it, so a dial can rescue a near miss, not a stranger.
const DialDelta = 0.05

// Above reports whether a job with this full score and CV match (base
// cosine) clears bar. Both tests only loosen as a dial rises, so raising
// one dial never drops a job another dial kept.
func Above(score, base, bar float64) bool {
	return score >= bar && base >= bar-DialDelta
}

// additive reports whether sub scores with the additive dials: job
// profiles, once the archive sample is wired (DialSample). Watched
// searches and the Research radar keep the steered vector.
func (s *Service) additive(sub store.Subscription) bool {
	return s.DialSample != nil && sub.Kind == store.KindProfile && sub.JobRadar()
}

// dialCache holds each dial's archive stats for one sample, keyed by the
// dial and its direction (an own spoke's direction moves with the CV).
type dialCache struct {
	sample [][]float64
	by     map[string]steer.Stat
}

func statKey(c steer.Concept) string {
	g := c.Gain
	if g == 0 {
		g = 1
	}
	k := c.ID
	for i := 0; i < 3 && i < len(c.Dir); i++ {
		k += "|" + strconv.FormatFloat(c.Dir[i]/g, 'g', 8, 64)
	}
	return k
}

// JobSet is the Set sub is scored with: ConceptsFor(sub), and for a job
// profile with the dials' archive stats, so it scores additively. Without
// DialSample it is the steered Set; a failing sample scores the CV match
// alone.
func (s *Service) JobSet(ctx context.Context, sub store.Subscription) *steer.Set {
	set := s.ConceptsFor(sub)
	if set == nil || !s.additive(sub) {
		return set
	}
	sample, err := s.DialSample(ctx)
	if err != nil || len(sample) == 0 {
		// The index row and bar are the CV match's (entry), so score by it
		// alone rather than fall back to the steered vector.
		slog.WarnContext(ctx, "dial stats sample", "err", err, "n", len(sample))
		return set.WithStats(map[string]steer.Stat{})
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.dialStats == nil || len(s.dialStats.sample) != len(sample) || &s.dialStats.sample[0] != &sample[0] {
		s.dialStats = &dialCache{sample: sample, by: map[string]steer.Stat{}}
	}
	var missing []steer.Concept
	for _, c := range set.List() {
		if _, ok := s.dialStats.by[statKey(c)]; !ok {
			missing = append(missing, c)
		}
	}
	if len(missing) > 0 {
		got := steer.NewSet(missing).Stats(sample)
		for _, c := range missing {
			s.dialStats.by[statKey(c)] = got[c.ID]
		}
	}
	stats := make(map[string]steer.Stat, len(set.List()))
	for _, c := range set.List() {
		if st := s.dialStats.by[statKey(c)]; st.Sigma > 0 {
			stats[c.ID] = st
		}
	}
	return set.WithStats(stats)
}

// Live is a job's score for a profile as it is now (Service.LiveScore):
// the full score, the CV match alone, and whether the two differ by the
// additive dials (else Above compares the score alone).
type Live struct {
	Score, CV float64
	Additive  bool
	// Parts are the dial terms by dial id (SelectPicks' reserved slots).
	Parts map[string]float64
}

// Above reports whether l clears bar.
func (l Live) Above(bar float64) bool {
	if !l.Additive {
		return l.Score >= bar
	}
	return Above(l.Score, l.CV, bar)
}

// JobScore is event's score for sub (JobSet), its CV match alone and the
// parts that add to the score ("base" is the CV match).
func JobScore(set *steer.Set, event, base []float64, w map[string]float64) (score, cos float64, parts map[string]float64) {
	if set == nil {
		u, _ := vec.Normalize(base)
		c := vec.Dot(event, u)
		return c, c, map[string]float64{"base": c}
	}
	score, parts = set.Score(event, base, w)
	if set.Additive() {
		return score, parts["base"], parts
	}
	// The steered maths has no separate CV match: the score stands for it.
	return score, score, parts
}

// jobAbove is Above for a score from set: the steered maths compares the
// score alone, as before.
func jobAbove(set *steer.Set, score, cos, bar float64) bool {
	if set == nil || !set.Additive() {
		return score >= bar
	}
	return Above(score, cos, bar)
}
