package discover

import (
	"context"
	"sort"
	"time"

	"cloud.google.com/go/firestore"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// Target is a company to look for: the baseline_sightings' company_id and name.
type Target struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Store is what learning reads and writes besides the ATS APIs.
type Store interface {
	// Targets are the companies of missed LinkedIn sightings and of every
	// capture, one row per company id.
	Targets(ctx context.Context) ([]Target, error)
	// Known reports whether the company already has an ATS board on file,
	// and when it was last probed (zero if never).
	Known(ctx context.Context, id string) (hasBoard bool, probedAt time.Time, err error)
	// Probed records a probe so a miss is not retried every run.
	Probed(ctx context.Context, t Target, b *Board, at time.Time) error
	// Follow puts the board on companies/{id}, tagged learned, so the next
	// sweep polls it on the fast interval.
	Follow(ctx context.Context, t Target, b Board, at time.Time) error
}

// Retry is how long a company whose probe found nothing waits before the
// next probe (a company may open a public board later).
const Retry = 7 * 24 * time.Hour

// Learner runs the probes.
type Learner struct {
	Store  Store
	Prober Prober
	Now    func() time.Time
}

// Report counts one run; Learned names the boards followed.
type Report struct {
	Targets  int               `json:"targets"`
	Skipped  int               `json:"skipped"`
	Probed   int               `json:"probed"`
	Learned  map[string]Board  `json:"learned"`
	NotFound []string          `json:"not_found"`
	Errors   map[string]string `json:"errors,omitempty"`
}

// Run probes every target without a board that was not probed within Retry.
func (l *Learner) Run(ctx context.Context, only []Target) (Report, error) {
	ts := only
	if ts == nil {
		var err error
		if ts, err = l.Store.Targets(ctx); err != nil {
			return Report{}, err
		}
	}
	rep := Report{Targets: len(ts), Learned: map[string]Board{}, NotFound: []string{}}
	for _, t := range ts {
		if t.ID == "" || t.Name == "" {
			rep.Skipped++
			continue
		}
		has, at, err := l.Store.Known(ctx, t.ID)
		if err != nil {
			return rep, err
		}
		now := l.Now().UTC()
		if has || (only == nil && !at.IsZero() && now.Sub(at) < Retry) {
			rep.Skipped++
			continue
		}
		rep.Probed++
		b, ok, err := l.Prober.Find(ctx, t.Name)
		if err != nil {
			return rep, err
		}
		if ok {
			if err := l.Store.Follow(ctx, t, b, now); err != nil {
				return rep, err
			}
			rep.Learned[t.ID] = b
		} else {
			rep.NotFound = append(rep.NotFound, t.ID)
		}
		var found *Board
		if ok {
			found = &b
		}
		if err := l.Store.Probed(ctx, t, found, now); err != nil {
			return rep, err
		}
	}
	return rep, nil
}

// Firestore implements Store.
type Firestore struct{ C *firestore.Client }

type sighting struct {
	Source    string `firestore:"source"`
	OursFirst any    `firestore:"ours_first_seen"`
	CompanyID string `firestore:"company_id"`
	Company   string `firestore:"company"`
}

// Targets reads baseline_sightings whole: it is the owner's own list, a few
// hundred rows, and the run is occasional.
func (f Firestore) Targets(ctx context.Context) ([]Target, error) {
	docs, err := f.C.Collection("baseline_sightings").Documents(ctx).GetAll()
	if err != nil {
		return nil, err
	}
	seen := map[string]Target{}
	for _, d := range docs {
		var s sighting
		if d.DataTo(&s) != nil || s.CompanyID == "" {
			continue
		}
		if s.Source == "capture" || s.OursFirst == nil {
			seen[s.CompanyID] = Target{ID: s.CompanyID, Name: s.Company}
		}
	}
	out := make([]Target, 0, len(seen))
	for _, t := range seen {
		out = append(out, t)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func (f Firestore) Known(ctx context.Context, id string) (bool, time.Time, error) {
	snap, err := f.C.Collection("companies").Doc(id).Get(ctx)
	if err == nil {
		if t, _ := snap.DataAt("ats.slug"); t != nil && t != "" {
			return true, time.Time{}, nil
		}
	} else if !notFound(err) {
		return false, time.Time{}, err
	}
	p, err := f.C.Collection("discover_probes").Doc(id).Get(ctx)
	if notFound(err) {
		return false, time.Time{}, nil
	}
	if err != nil {
		return false, time.Time{}, err
	}
	// A search's probe stores its board under the name searched, which can
	// differ from the company's own id ("palantir", "palantir-technologies").
	if b, _ := p.DataAt("board"); b != nil {
		return true, time.Time{}, nil
	}
	at, _ := p.DataAt("probed_at")
	t, _ := at.(time.Time)
	return false, t, nil
}

func (f Firestore) Probed(ctx context.Context, t Target, b *Board, at time.Time) error {
	_, err := f.C.Collection("discover_probes").Doc(t.ID).Set(ctx, map[string]any{"name": t.Name, "probed_at": at, "board": b})
	return err
}

// Follow merges the board into companies/{id}. watched_at moves so ingest's
// incremental company read picks the board up on the next tick.
func (f Firestore) Follow(ctx context.Context, t Target, b Board, at time.Time) error {
	_, err := f.C.Collection("companies").Doc(t.ID).Set(ctx, map[string]any{
		"name": t.Name, "ats": map[string]any{"type": b.Type, "slug": b.Slug},
		"tags": firestore.ArrayUnion(LearnedTag), "learned_at": at, "watched_at": at,
	}, firestore.MergeAll)
	return err
}

// LearnedTag marks a company whose board came from the baselines; the tick
// polls it on the fast interval.
const LearnedTag = "learned"

func notFound(err error) bool { return status.Code(err) == codes.NotFound }

// Spend takes one probe from day's allowance, in a transaction so two
// searches at once cannot both take the last one.
func (f Firestore) Spend(ctx context.Context, day string, limit int) (bool, error) {
	ref := f.C.Collection("discover_quota").Doc(day)
	ok := false
	err := f.C.RunTransaction(ctx, func(ctx context.Context, tx *firestore.Transaction) error {
		n := int64(0)
		snap, err := tx.Get(ref)
		if err != nil && !notFound(err) {
			return err
		}
		if err == nil {
			if v, _ := snap.DataAt("n"); v != nil {
				n, _ = v.(int64)
			}
		}
		if ok = n < int64(limit); !ok {
			return nil
		}
		return tx.Set(ref, map[string]any{"n": n + 1, "day": day})
	})
	return ok, err
}
