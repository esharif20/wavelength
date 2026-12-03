package store

import (
	"context"
	"time"
)

// Sighting is one baseline_sightings/{uid}__{event_id}__{source} doc: a job
// a baseline (a LinkedIn alert, or a job the owner captured by hand) showed
// the owner, and whether Wavelength had it first (services/api/internal/baselines
// reads them).
type Sighting struct {
	UID        string    `firestore:"uid"`
	EventID    string    `firestore:"event_id"`
	Source     string    `firestore:"source"`
	BaselineAt time.Time `firestore:"baseline_at"`
	// OursFirst is the Event's first_seen from a sweep; nil if we did not
	// have the job when the baseline showed it.
	OursFirst *time.Time `firestore:"ours_first_seen"`
	// LeadS is BaselineAt minus OursFirst in seconds; nil if missed.
	LeadS *int64 `firestore:"lead_s"`
	// OursSource and PostedAt let the reader keep only jobs posted after
	// our first sweep of that source (process power loop 1).
	OursSource string    `firestore:"ours_source,omitempty"`
	PostedAt   string    `firestore:"posted_at,omitempty"`
	CompanyID  string    `firestore:"company_id"`
	Company    string    `firestore:"company"`
	Title      string    `firestore:"title"`
	CreatedAt  time.Time `firestore:"created_at"`
}

// SightingID is {uid}__{event_id}__{source}.
func SightingID(s Sighting) string { return s.UID + "__" + s.EventID + "__" + s.Source }

// NewSighting fills OursFirst and LeadS from first, the Event's first sweep
// time (zero when we did not have it).
func NewSighting(uid, eventID, source string, baselineAt, first time.Time) Sighting {
	s := Sighting{UID: uid, EventID: eventID, Source: source, BaselineAt: baselineAt.UTC()}
	if !first.IsZero() {
		f := first.UTC()
		lead := int64(baselineAt.Sub(f) / time.Second)
		s.OursFirst, s.LeadS = &f, &lead
	}
	return s
}

// CreateSighting writes s once; a repeat (the script retried) is ErrExists.
func (f Firestore) CreateSighting(ctx context.Context, s Sighting) error {
	_, err := f.C.Collection("baseline_sightings").Doc(SightingID(s)).Create(ctx, s)
	return mapErr(err)
}

func (f Firestore) DeleteSightings(ctx context.Context, uid string) error {
	return f.deleteAll(ctx, f.byUID("baseline_sightings", uid))
}

func (m *Mem) CreateSighting(_ context.Context, s Sighting) error {
	defer m.lock()()
	if m.Fail != nil {
		return m.Fail
	}
	if m.sights == nil {
		m.sights = map[string]Sighting{}
	}
	id := SightingID(s)
	if _, ok := m.sights[id]; ok {
		return ErrExists
	}
	m.sights[id] = s
	return nil
}

func (m *Mem) DeleteSightings(_ context.Context, uid string) error {
	defer m.lock()()
	if m.Fail != nil {
		return m.Fail
	}
	for id, s := range m.sights {
		if s.UID == uid {
			delete(m.sights, id)
		}
	}
	return nil
}

// Sightings lists uid's sightings (tests).
func (m *Mem) Sightings(uid string) []Sighting {
	defer m.lock()()
	var out []Sighting
	for _, s := range m.sights {
		if s.UID == uid {
			out = append(out, s)
		}
	}
	return out
}

func (f Firestore) ListSightings(ctx context.Context, uid string) ([]Sighting, error) {
	docs, err := f.byUID("baseline_sightings", uid).Documents(ctx).GetAll()
	if err != nil {
		return nil, mapErr(err)
	}
	out := make([]Sighting, 0, len(docs))
	for _, d := range docs {
		var s Sighting
		if err := d.DataTo(&s); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, nil
}

func (m *Mem) ListSightings(_ context.Context, uid string) ([]Sighting, error) {
	defer m.lock()()
	if m.Fail != nil {
		return nil, m.Fail
	}
	out := []Sighting{}
	for _, s := range m.sights {
		if s.UID == uid {
			out = append(out, s)
		}
	}
	return out, nil
}
