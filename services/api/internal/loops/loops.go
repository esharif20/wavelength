// Package loops answers GET /loops (JR-55): the three process-power numbers,
// each read from data Wavelength already keeps, over the last 30 days.
//
//  1. First to know: lead over LinkedIn alerts (baseline_sightings).
//  2. Right for you: kept / shown, and the share of skips that were the
//     wrong level (deliveries and applications).
//  3. Never invents: CV versions the guard refused and cover-note sentences
//     the claim check flagged (tailorings).
//
// Nothing here is stored; every number carries its n, and Enough is false
// below MinN so the UI says "not enough data" rather than a noisy number.
package loops

import (
	"context"
	"errors"
	"math"
	"sort"
	"time"

	"cloud.google.com/go/firestore"

	"github.com/esharif20/wavelength/services/api/internal/store"
)

const (
	Days = 30
	MinN = 5
	// FreshWithin decides which had-first sightings count. A lead is only
	// meaningful for a job posted after we started sweeping its source; with
	// no first-sweep time on record, a job we first saw within a day of its
	// posting date was posted while we were sweeping, and one we saw later
	// was backlog from a new source, whose "lead" would be inflated.
	FreshWithin = 24 * time.Hour
)

// Sighting is the part of a baseline_sightings doc the loops read.
type Sighting struct {
	Source     string     `firestore:"source"`
	BaselineAt time.Time  `firestore:"baseline_at"`
	OursFirst  *time.Time `firestore:"ours_first_seen"`
	LeadS      *int64     `firestore:"lead_s"`
	PostedAt   string     `firestore:"posted_at"`
}

// Sightings reads a user's sightings since a time.
type Sightings interface {
	Sightings(ctx context.Context, uid string, since time.Time) ([]Sighting, error)
}

// First is loop 1.
type First struct {
	N        int     `json:"n"` // LinkedIn alert jobs in the window
	Counted  int     `json:"counted"`
	HadFirst int     `json:"had_first"`
	Missed   int     `json:"missed"`
	Share    float64 `json:"had_first_share"` // had_first / counted
	LeadMedH float64 `json:"lead_median_h"`   // over had_first
	// Backlog are had-first jobs left out: seen more than FreshWithin after
	// their posting date, or with no posting date.
	Backlog int  `json:"backlog"`
	Enough  bool `json:"enough"`
}

// Right is loop 2.
type Right struct {
	Shown      int     `json:"shown"`
	Kept       int     `json:"kept"`
	KeptShare  float64 `json:"kept_share"`
	Skips      int     `json:"skips"`
	WrongLevel int     `json:"wrong_level"`
	WrongShare float64 `json:"wrong_level_share"`
	Enough     bool    `json:"enough"`
}

// Honest is loop 3.
type Honest struct {
	Versions  int  `json:"versions"` // CV bullet versions the ladder proposed
	Refused   int  `json:"refused"`  // of those, refused by the guard or claim check
	Sentences int  `json:"sentences"`
	Flagged   int  `json:"flagged"` // cover-note sentences the claim check marked unsupported
	Enough    bool `json:"enough"`
}

type Loops struct {
	Days   int    `json:"days"`
	MinN   int    `json:"min_n"`
	First  First  `json:"first_to_know"`
	Right  Right  `json:"right_for_you"`
	Honest Honest `json:"never_invents"`
}

type Service struct {
	Store     store.Store
	Sightings Sightings
	Now       func() time.Time
}

var keptStates = map[string]bool{"shortlist": true, "tailoring": true, "ready": true, "applied": true, "assessment": true, "interview": true}

// wrongLevel are the skip reasons that say the job was the wrong level.
var wrongLevel = map[string]bool{"too_senior": true, "wrong_level": true}

func (s *Service) Loops(ctx context.Context, uid string) (Loops, error) {
	now := s.Now().UTC()
	since := now.Add(-Days * 24 * time.Hour)
	out := Loops{Days: Days, MinN: MinN}
	sg, err := s.Sightings.Sightings(ctx, uid, since)
	if err != nil {
		return out, err
	}
	out.First = first(sg)
	p, err := s.Store.GetProfile(ctx, uid)
	if errors.Is(err, store.ErrNotFound) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	apps, err := s.Store.ListApplications(ctx, uid)
	if err != nil {
		return out, err
	}
	if p.SubID != "" {
		ds, err := s.Store.ListDeliveriesSince(ctx, p.SubID, since.Format(time.RFC3339Nano))
		if err != nil {
			return out, err
		}
		out.Right = right(ds, apps, p.Threshold, since)
	}
	out.Honest, err = s.honest(ctx, uid, apps, since)
	return out, err
}

func first(sg []Sighting) First {
	var f First
	var leads []float64
	for _, x := range sg {
		if x.Source != "linkedin_alert" {
			continue
		}
		f.N++
		if x.OursFirst == nil || x.LeadS == nil || *x.LeadS <= 0 {
			f.Missed++
			f.Counted++
			continue
		}
		posted, err := time.Parse(time.RFC3339, x.PostedAt)
		if err != nil || posted.Year() < 2000 || x.OursFirst.Sub(posted) > FreshWithin {
			f.Backlog++
			continue
		}
		f.HadFirst++
		f.Counted++
		leads = append(leads, float64(*x.LeadS)/3600)
	}
	if f.Counted > 0 {
		f.Share = round(float64(f.HadFirst) / float64(f.Counted))
	}
	if len(leads) > 0 {
		sort.Float64s(leads)
		m := leads[len(leads)/2]
		if len(leads)%2 == 0 {
			m = (leads[len(leads)/2-1] + m) / 2
		}
		f.LeadMedH = round(m)
	}
	f.Enough = f.Counted >= MinN
	return f
}

func right(ds []store.Delivery, apps []store.Application, bar float64, since time.Time) Right {
	var r Right
	shown := map[string]bool{}
	for _, d := range ds {
		if d.Kind == "job" && !d.BelowBar && d.Score >= bar && !d.Sandbox {
			shown[d.EventID] = true
		}
	}
	r.Shown = len(shown)
	for _, a := range apps {
		if shown[a.EventID] && keptStates[a.State] {
			r.Kept++
		}
		if a.State == "skipped" && !a.UpdatedAt.Before(since) {
			r.Skips++
			if a.SkipReason != nil && wrongLevel[*a.SkipReason] {
				r.WrongLevel++
			}
		}
	}
	if r.Shown > 0 {
		r.KeptShare = round(float64(r.Kept) / float64(r.Shown))
	}
	if r.Skips > 0 {
		r.WrongShare = round(float64(r.WrongLevel) / float64(r.Skips))
	}
	r.Enough = r.Shown >= MinN
	return r
}

// honest reads the tailoring of every application that reached tailoring
// (one read each: the owner's own queue, tens of docs).
func (s *Service) honest(ctx context.Context, uid string, apps []store.Application, since time.Time) (Honest, error) {
	var h Honest
	for _, a := range apps {
		if a.State == "new" || a.State == "skipped" {
			continue
		}
		t, err := s.Store.GetTailoring(ctx, store.UserDocID(uid, a.EventID))
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return h, err
		}
		if t.CreatedAt.Before(since) {
			continue
		}
		for _, b := range t.Bullets {
			for _, r := range b.Ladder {
				h.Versions++
				if !r.Guard.OK || len(r.Guard.Reasons) > 0 {
					h.Refused++
				}
			}
		}
		if t.Cover != nil {
			for _, c := range t.Cover.Checks {
				h.Sentences++
				if !c.Supported {
					h.Flagged++
				}
			}
		}
	}
	h.Enough = h.Versions+h.Sentences >= MinN
	return h, nil
}

func round(x float64) float64 { return math.Round(x*100) / 100 }

// FirestoreSightings reads baseline_sightings by uid and applies the window
// in memory (no composite index), as the baselines package does.
type FirestoreSightings struct{ C *firestore.Client }

func (f FirestoreSightings) Sightings(ctx context.Context, uid string, since time.Time) ([]Sighting, error) {
	docs, err := f.C.Collection("baseline_sightings").Where("uid", "==", uid).Documents(ctx).GetAll()
	if err != nil {
		return nil, err
	}
	var out []Sighting
	for _, d := range docs {
		var s Sighting
		if d.DataTo(&s) != nil || s.BaselineAt.Before(since) {
			continue
		}
		out = append(out, s)
	}
	return out, nil
}
