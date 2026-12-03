package discover

import (
	"context"
	"log/slog"
	"time"

	"github.com/esharif20/wavelength/services/ingest/internal/sources"
)

// Coverage (owner ask): a search for a company no source covers ("ai
// engineer runna") probes the public boards for it by name, follows a board
// whose identity checks out and polls it once at once, so its jobs reach
// search in seconds instead of waiting for the baselines' learner or the
// next tick. Probes are capped per call and per day; a miss is not retried
// for Retry.

// Limits on probing. A probe is one name (up to about eight requests across
// the four boards).
const (
	MaxNames    = 5
	DailyProbes = 50
)

// SeekStore is Store's per-name half plus the daily allowance.
type SeekStore interface {
	Known(ctx context.Context, id string) (hasBoard bool, probedAt time.Time, err error)
	Probed(ctx context.Context, t Target, b *Board, at time.Time) error
	Follow(ctx context.Context, t Target, b Board, at time.Time) error
	// Spend takes one probe from day's allowance of limit; false when spent.
	Spend(ctx context.Context, day string, limit int) (bool, error)
}

// Poll polls a followed board once now (radar.Ticker.PollOne) and returns its
// listed roles and the events it published.
type Poll func(ctx context.Context, id, name string, b Board) (roles, published int, err error)

// Seeker finds companies by name for a search or the owner.
type Seeker struct {
	Store  SeekStore
	Prober Prober
	Poll   Poll
	Now    func() time.Time
}

// Seek statuses.
const (
	Known    = "known"     // a board is already polled for it: nothing to add
	Missed   = "missed"    // probed within Retry and nothing was found
	Capped   = "capped"    // today's probes are spent
	Added    = "added"     // found, followed and polled now
	NotFound = "not_found" // probed now, no board under its name
)

// Seek is one name's outcome.
type Seek struct {
	Name    string `json:"name"`
	Status  string `json:"status"`
	ID      string `json:"company_id,omitempty"`
	Company string `json:"company,omitempty"`
	Board   *Board `json:"board,omitempty"`
	// Roles is the board's open jobs; Published the events this call sent
	// (0 for a Workable board, which arrives through the daily feed).
	Roles     int `json:"roles"`
	Published int `json:"published"`
}

// Seek looks for each name (at most MaxNames, duplicates dropped).
func (s *Seeker) Seek(ctx context.Context, names []string) ([]Seek, error) {
	out := []Seek{}
	seen := map[string]bool{}
	for _, name := range names {
		c := Compact(name)
		if c == "" || seen[c] {
			continue
		}
		seen[c] = true
		if len(out) == MaxNames {
			break
		}
		r, err := s.one(ctx, name)
		if err != nil {
			return out, err
		}
		out = append(out, r)
	}
	return out, nil
}

func (s *Seeker) one(ctx context.Context, name string) (Seek, error) {
	now := s.Now().UTC()
	id := sources.Slug(name)
	has, at, err := s.Store.Known(ctx, id)
	if err != nil {
		return Seek{}, err
	}
	switch {
	case has:
		return Seek{Name: name, Status: Known, ID: id}, nil
	case !at.IsZero() && now.Sub(at) < Retry:
		return Seek{Name: name, Status: Missed}, nil
	}
	ok, err := s.Store.Spend(ctx, now.Format("2006-01-02"), DailyProbes)
	if err != nil {
		return Seek{}, err
	}
	if !ok {
		return Seek{Name: name, Status: Capped}, nil
	}
	f, found, err := s.Prober.Probe(ctx, name)
	if err != nil {
		return Seek{}, err
	}
	asked := Target{ID: id, Name: name}
	if !found {
		return Seek{Name: name, Status: NotFound}, s.Store.Probed(ctx, asked, nil, now)
	}
	// The company is named, and keyed, the way its board names it.
	co := Target{ID: sources.Slug(f.Name), Name: f.Name}
	if has, _, err := s.Store.Known(ctx, co.ID); err != nil {
		return Seek{}, err
	} else if has {
		_ = s.Store.Probed(ctx, asked, &f.Board, now)
		return Seek{Name: name, Status: Known, ID: co.ID, Company: f.Name}, nil
	}
	if err := s.Store.Follow(ctx, co, f.Board, now); err != nil {
		return Seek{}, err
	}
	if err := s.Store.Probed(ctx, asked, &f.Board, now); err != nil {
		return Seek{}, err
	}
	b := f.Board
	r := Seek{Name: name, Status: Added, ID: co.ID, Company: f.Name, Board: &b, Roles: f.Roles}
	if s.Poll != nil {
		roles, published, err := s.Poll(ctx, co.ID, f.Name, f.Board)
		if err != nil {
			// The board is followed either way; the next tick polls it.
			slog.Warn("discover: poll after follow", "board", b.Type+":"+b.Slug, "err", err)
		}
		if roles > 0 {
			r.Roles = roles
		}
		r.Published = published
	}
	return r, nil
}
