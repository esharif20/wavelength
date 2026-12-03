package store

import (
	"context"
	"errors"
	"slices"
	"strings"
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

// URLForms are the stored forms of one apply URL that ingest's events can
// hold: trimmed, and as Workable's feed padded it before ingest trimmed
// fields (real doc 40f8da884be4cb48: "\n      https://...\n    "). An
// equality query cannot trim the stored side, so it asks for each form.
func URLForms(url string) []string {
	t := strings.TrimSpace(url)
	if t == "" {
		return nil
	}
	return []string{t, "\n      " + t + "\n    "}
}

func (f Firestore) OpenTwinByURL(ctx context.Context, url, exceptID string) (bool, error) {
	forms := URLForms(url)
	if forms == nil {
		return false, nil
	}
	docs, err := f.C.Collection("events").Where("url", "in", forms).Limit(10).Documents(ctx).GetAll()
	if err != nil {
		return false, mapErr(err)
	}
	for _, d := range docs {
		if d.Ref.ID == exceptID {
			continue
		}
		if lc, _ := d.Data()["lifecycle"].(string); lc != "closed" {
			return true, nil
		}
	}
	return false, nil
}

// IngestEvent is a test helper: ingest's events/{id} url and lifecycle.
func (m *Mem) IngestEvent(eventID, url, lifecycle string) {
	defer m.lock()()
	if m.ingest == nil {
		m.ingest = map[string][2]string{}
	}
	m.ingest[eventID] = [2]string{url, lifecycle}
}

func (m *Mem) OpenTwinByURL(_ context.Context, url, exceptID string) (bool, error) {
	defer m.lock()()
	if m.Fail != nil {
		return false, m.Fail
	}
	// Exact matches only, as Firestore's query.
	for id, e := range m.ingest {
		if id != exceptID && slices.Contains(URLForms(url), e[0]) && e[1] != "closed" {
			return true, nil
		}
	}
	return false, nil
}
