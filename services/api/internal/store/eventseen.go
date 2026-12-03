package store

import (
	"context"
	"errors"
	"time"
)

// EventSeen is when a sweep first had an Event (events/{id}, written by
// ingest), for a capture's baseline sighting.
type EventSeen struct {
	// First is first_seen, or ingest_at for a board doc from before
	// first_seen existed; zero when only an alert or a capture wrote it.
	First       time.Time
	Source      string
	PublishedAt string
}

func eventSeen(source, published string, first, ingest time.Time) EventSeen {
	e := EventSeen{Source: source, PublishedAt: published, First: first}
	if e.First.IsZero() && source != "" && source != "linkedin_alert" && source != "capture" {
		e.First = ingest
	}
	return e
}

// EventFirstSeen reads events/{id}; a missing doc is a zero EventSeen.
func (f Firestore) EventFirstSeen(ctx context.Context, eventID string) (EventSeen, error) {
	doc, err := f.C.Collection("events").Doc(eventID).Get(ctx)
	if err = mapErr(err); errors.Is(err, ErrNotFound) {
		return EventSeen{}, nil
	} else if err != nil {
		return EventSeen{}, err
	}
	var d struct {
		Source      string    `firestore:"source"`
		PublishedAt string    `firestore:"published_at"`
		IngestAt    time.Time `firestore:"ingest_at"`
		FirstSeen   time.Time `firestore:"first_seen"`
	}
	if err := doc.DataTo(&d); err != nil {
		return EventSeen{}, err
	}
	return eventSeen(d.Source, d.PublishedAt, d.FirstSeen, d.IngestAt), nil
}

// SeenEvent is a test helper: a swept Event with first_seen.
func (m *Mem) SeenEvent(eventID, source string, first time.Time) {
	defer m.lock()()
	if m.seen == nil {
		m.seen = map[string]EventSeen{}
	}
	m.seen[eventID] = eventSeen(source, "", first, time.Time{})
}

func (m *Mem) EventFirstSeen(_ context.Context, eventID string) (EventSeen, error) {
	defer m.lock()()
	if m.Fail != nil {
		return EventSeen{}, m.Fail
	}
	return m.seen[eventID], nil
}
