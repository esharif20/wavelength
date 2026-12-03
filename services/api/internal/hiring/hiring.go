// Package hiring delivers ingest's hiring_soon Events (JR-22): a company
// someone watches showed two or more distinct signals in 30 days. They
// are not matched against subscriptions; each watcher gets one Delivery
// on their profile subscription, with no score, listing the signals.
package hiring

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"cloud.google.com/go/firestore"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/esharif20/wavelength/services/api/internal/store"
)

// Kind is the Delivery kind of a hiring_soon Delivery.
const Kind = "hiring_soon"

// Watchers lists the uids watching a company.
type Watchers interface {
	Watchers(ctx context.Context, companyID string) ([]string, error)
}

// FirestoreWatchers reads companies/{id}.watched_by.
type FirestoreWatchers struct{ C *firestore.Client }

func (f FirestoreWatchers) Watchers(ctx context.Context, id string) ([]string, error) {
	snap, err := f.C.Collection("companies").Doc(id).Get(ctx)
	if status.Code(err) == codes.NotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var c struct {
		WatchedBy []string `firestore:"watched_by"`
	}
	if err := snap.DataTo(&c); err != nil {
		return nil, err
	}
	return c.WatchedBy, nil
}

// Event is the part of a signals-topic Event the api reads.
type Event struct {
	EventID     string `json:"event_id"`
	Kind        string `json:"kind"`
	Title       string `json:"title"`
	URL         string `json:"url"`
	Source      string `json:"source"`
	PublishedAt string `json:"published_at"`
	Company     struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"company"`
	Signals []store.DeliverySignal `json:"signals"`
	Trace   struct {
		PublishedAt string `json:"published_at"`
	} `json:"trace"`
}

// Service writes hiring_soon Deliveries.
type Service struct {
	Store    store.Store
	Watchers Watchers
	Now      func() time.Time
}

// ErrMalformed marks a message no retry can fix.
var ErrMalformed = errors.New("malformed signals message")

// Handle takes one signals-topic Event. kind signal needs nothing from the
// api (ingest keeps the window); kind hiring_soon becomes one Delivery per
// watcher with a profile. Delivery ids are {sub}__{event}, so a redelivery
// writes nothing new.
func (s *Service) Handle(ctx context.Context, raw []byte) (int, error) {
	var e Event
	if err := json.Unmarshal(raw, &e); err != nil {
		return 0, ErrMalformed
	}
	if e.Kind != Kind {
		return 0, nil
	}
	if e.EventID == "" || e.Company.ID == "" || len(e.Signals) == 0 {
		return 0, ErrMalformed
	}
	uids, err := s.Watchers.Watchers(ctx, e.Company.ID)
	if err != nil {
		return 0, err
	}
	n := 0
	delivered := s.Now().UTC().Format(time.RFC3339Nano)
	for _, uid := range uids {
		p, err := s.Store.GetProfile(ctx, uid)
		if errors.Is(err, store.ErrNotFound) || err == nil && p.SubID == "" {
			continue // watching without a profile: nothing to deliver to
		}
		if err != nil {
			return n, err
		}
		d := store.Delivery{
			ID: store.DeliveryID(p.SubID, e.EventID), SubID: p.SubID, OwnerUID: uid, EventID: e.EventID,
			Event: store.DeliveryEvent{Title: e.Title, URL: e.URL, Source: e.Source, PublishedAt: e.PublishedAt,
				Company: e.Company.Name},
			Kind: Kind, Signals: e.Signals, Contributions: map[string]float64{},
			Hops: store.Hops{Published: e.Trace.PublishedAt, Delivered: delivered},
		}
		switch err := s.Store.CreateDelivery(ctx, d); {
		case errors.Is(err, store.ErrExists):
		case err != nil:
			return n, err
		default:
			n++
		}
	}
	return n, nil
}
