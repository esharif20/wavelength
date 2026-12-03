package companysig

import (
	"context"
	"sync"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/search"
)

// memoFor is how long Signals reuses an answer: hiring counts move by the
// day, and the page asks once per load.
const memoFor = 10 * time.Minute

// Service serves the signals (GET /companies/signals) and, in the packer,
// fills the Wikidata cache.
type Service struct {
	Archive *search.Archive
	Cache   Cache
	Wiki    Looker
	Now     func() time.Time

	mu   sync.Mutex
	at   time.Time
	sigs map[string]Signal
}

// Postings reads the archive's jobs for Build.
func Postings(jobs []search.Job) []Posting {
	out := make([]Posting, 0, len(jobs))
	for _, j := range jobs {
		out = append(out, Posting{CompanyID: j.Company.ID, CompanyName: j.Company.Name, Title: j.Title, URL: j.URL,
			PublishedAt: j.PublishedAt, Closed: j.Lifecycle == "closed"})
	}
	return out
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// Signals is every archived company's signal, by company id.
func (s *Service) Signals(ctx context.Context) (map[string]Signal, error) {
	now := s.now()
	s.mu.Lock()
	if s.sigs != nil && now.Sub(s.at) < memoFor {
		defer s.mu.Unlock()
		return s.sigs, nil
	}
	s.mu.Unlock()
	sigs, err := s.build(ctx, now)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.sigs, s.at = sigs, now
	s.mu.Unlock()
	return sigs, nil
}

func (s *Service) build(ctx context.Context, now time.Time) (map[string]Signal, error) {
	jobs, err := s.Archive.Recent(ctx, search.RecentDays)
	if err != nil {
		return nil, err
	}
	facts, err := s.Cache.Load(ctx)
	if err != nil {
		return nil, err
	}
	return Build(now, Postings(jobs), facts), nil
}

// Refresh asks Wikidata about one batch of uncached companies (packer).
func (s *Service) Refresh(ctx context.Context) (int, error) {
	now := s.now()
	sigs, err := s.build(ctx, now)
	if err != nil {
		return 0, err
	}
	return Refresh(ctx, s.Cache, s.Wiki, now, sigs)
}

// Coverage is the share of the archive's open jobs, and of its companies,
// whose company has a size band.
type Coverage struct {
	Companies, Banded       int
	Jobs, BandedJobs        int
	ByBand                  map[string]int
	CompanyShare, JobsShare float64
}

func CoverageOf(sigs map[string]Signal) Coverage {
	c := Coverage{ByBand: map[string]int{}}
	for _, s := range sigs {
		c.Companies++
		c.Jobs += s.Open
		c.ByBand[s.Band]++
		if s.Band != BandUnknown {
			c.Banded++
			c.BandedJobs += s.Open
		}
	}
	if c.Companies > 0 {
		c.CompanyShare = float64(c.Banded) / float64(c.Companies)
	}
	if c.Jobs > 0 {
		c.JobsShare = float64(c.BandedJobs) / float64(c.Jobs)
	}
	return c
}
