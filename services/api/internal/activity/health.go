package activity

import (
	"context"
	"sort"
	"time"
)

// StaleAfter is how long a source may go without a good poll before it
// counts as stale.
const StaleAfter = 24 * time.Hour

// Breaker states as reported. Ingest stores only "" or "open"; half_open is
// derived here once breaker_until has passed and a trial poll is allowed.
const (
	BreakerOpen     = "open"
	BreakerHalfOpen = "half_open"
)

// BreakerState reports "" (closed), "open" or "half_open" at now.
func BreakerState(s Source, now time.Time) string {
	if s.Breaker != BreakerOpen {
		return ""
	}
	if !s.BreakerUntil.IsZero() && !now.Before(s.BreakerUntil) {
		return BreakerHalfOpen
	}
	return BreakerOpen
}

// OpenBreaker is one source whose breaker is not closed.
type OpenBreaker struct {
	ID    string    `json:"id"`
	State string    `json:"state"`
	Until time.Time `json:"until,omitzero"`
	Fails int       `json:"fails"`
	Error string    `json:"error,omitempty"`
}

// SourceHealth is one row of HealthReport.PerSource.
type SourceHealth struct {
	ID           string     `json:"id"`
	OKRate       float64    `json:"ok_rate"`
	LatencyMs    int        `json:"latency_ms"`
	LastGoodAt   *time.Time `json:"last_good_at"`
	Jobs         int        `json:"jobs"`
	JobsDelta    int        `json:"jobs_delta"`
	BreakerState string     `json:"breaker_state"`
	Signal       bool       `json:"signal,omitempty"`
}

// HealthReport is GET /sources/health.
type HealthReport struct {
	Sources      int            `json:"sources"`
	Fresh        int            `json:"fresh"`
	Stale        []string       `json:"stale"`
	OldestGood   *time.Time     `json:"oldest_good"`
	OpenBreakers []OpenBreaker  `json:"open_breakers"`
	NewToday     int            `json:"new_today"`
	ClosedToday  int            `json:"closed_today"`
	OKRate       float64        `json:"ok_rate"`
	PerSource    []SourceHealth `json:"per_source"`
}

// Today is the UTC date string ingest stamps on its per-day counts.
func Today(now time.Time) string { return now.UTC().Format("2006-01-02") }

// Health summarises sources at now. It is pure so the clock is the caller's.
// Day counts are summed only for docs stamped with today's UTC date: ingest
// does not reset them until the source is next polled, so yesterday's
// numbers must not read as today's. A source never polled well is stale and
// is left out of oldest_good.
func Health(sources []Source, now time.Time) HealthReport {
	r := HealthReport{Sources: len(sources), Stale: []string{}, OpenBreakers: []OpenBreaker{}, PerSource: []SourceHealth{}}
	today := Today(now)
	var sum float64
	for _, s := range sources {
		var good *time.Time
		if !s.LastGoodAt.IsZero() {
			t := s.LastGoodAt
			good = &t
		}
		if good != nil && now.Sub(*good) <= StaleAfter {
			r.Fresh++
		} else {
			r.Stale = append(r.Stale, s.ID)
		}
		if good != nil && (r.OldestGood == nil || good.Before(*r.OldestGood)) {
			r.OldestGood = good
		}
		st := BreakerState(s, now)
		if st != "" {
			r.OpenBreakers = append(r.OpenBreakers, OpenBreaker{ID: s.ID, State: st, Until: s.BreakerUntil, Fails: s.Fails, Error: s.Error})
		}
		if s.Day == today {
			r.NewToday += s.DayOpened
			r.ClosedToday += s.DayClosed
		}
		sum += s.OKRate
		r.PerSource = append(r.PerSource, SourceHealth{ID: s.ID, OKRate: s.OKRate, LatencyMs: s.LatencyMs,
			LastGoodAt: good, Jobs: s.Jobs, JobsDelta: s.JobsDelta, BreakerState: st, Signal: s.Signal})
	}
	if len(sources) > 0 {
		r.OKRate = sum / float64(len(sources))
	}
	sort.Strings(r.Stale)
	sort.Slice(r.OpenBreakers, func(i, k int) bool { return r.OpenBreakers[i].ID < r.OpenBreakers[k].ID })
	sort.Slice(r.PerSource, func(i, k int) bool { return r.PerSource[i].ID < r.PerSource[k].ID })
	return r
}

// SourcesHealth lists the sources and summarises them at the service clock.
func (s *Service) SourcesHealth(ctx context.Context) (HealthReport, error) {
	srcs, err := s.Sources.List(ctx)
	if err != nil {
		return HealthReport{}, err
	}
	return Health(srcs, s.Now()), nil
}
