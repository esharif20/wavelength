// Package activity answers GET /activity and POST /check-now: what the Job
// Radar saw lately, what happened to each job for the owner, how each
// source's last sweep went, and a manual sweep.
package activity

import (
	"context"
	"errors"
	"sort"
	"sync"
	"time"

	"cloud.google.com/go/firestore"

	"github.com/esharif20/wavelength/services/api/internal/core"
	"github.com/esharif20/wavelength/services/api/internal/search"
	"github.com/esharif20/wavelength/services/api/internal/store"
)

// Source is one ingest_sources/{id} doc, written by ingest after each poll.
type Source struct {
	ID        string    `firestore:"-" json:"id"`
	PolledAt  time.Time `firestore:"polled_at" json:"last_check"`
	Outcome   string    `firestore:"outcome" json:"outcome"` // unchanged | published | error | held (ingest's close breaker)
	Published int       `firestore:"published" json:"published"`
	// The last poll's published events by lifecycle and the closes the
	// breaker held; 0 when the poll changed nothing.
	Opened    int       `firestore:"opened" json:"opened"`
	Closed    int       `firestore:"closed" json:"closed"`
	Edited    int       `firestore:"edited" json:"edited"`
	Refreshed int       `firestore:"refreshed" json:"refreshed"`
	Held      int       `firestore:"held" json:"held"`
	NextDueAt time.Time `firestore:"next_due_at" json:"next_due"`
	Error     string    `firestore:"error" json:"error,omitempty"`
}

// Sources lists the sweep state of every polled source.
type Sources interface {
	List(ctx context.Context) ([]Source, error)
}

// FirestoreSources reads ingest_sources.
type FirestoreSources struct{ C *firestore.Client }

func (f FirestoreSources) List(ctx context.Context) ([]Source, error) {
	docs, err := f.C.Collection("ingest_sources").Documents(ctx).GetAll()
	if err != nil {
		return nil, err
	}
	out := make([]Source, 0, len(docs))
	for _, d := range docs {
		var s Source
		if err := d.DataTo(&s); err != nil {
			continue
		}
		s.ID = d.Ref.ID
		out = append(out, s)
	}
	return out, nil
}

// Outcome values beyond search's: the job reached the owner.
const OutcomeDelivered = "delivered"

// Item is one recent job event and what it meant for the owner.
type Item struct {
	EventID      string         `json:"event_id"`
	Title        string         `json:"title"`
	Company      search.Company `json:"company"`
	URL          string         `json:"url"`
	Lifecycle    string         `json:"lifecycle"`
	ArrivedAt    time.Time      `json:"arrived_at"`
	Outcome      string         `json:"outcome"`
	Score        float64        `json:"score"`
	Bar          float64        `json:"bar"`
	Gap          float64        `json:"gap"`
	Rule         string         `json:"rule,omitempty"`
	IndexVersion int            `json:"index_version,omitempty"`
	// EmbedMs is the job's ingest-to-embedder hop (search.Job.EmbedMs).
	EmbedMs *int `json:"embed_ms,omitempty"`
}

// Response is GET /activity.
type Response struct {
	Events     []Item           `json:"events"`
	Sources    []Source         `json:"sources"`
	Deliveries []store.Delivery `json:"deliveries"`
}

// Sizes of the activity lists.
const (
	FeedSize       = 50
	FeedDays       = 7
	DeliveriesSize = 20
	// deliveryLookup bounds the deliveries read to mark feed jobs delivered;
	// a week of a daily-capped profile is far below it.
	deliveryLookup = 500
)

// Trigger starts an ingest sweep now (Cloud Scheduler run, or a direct
// POST /tick locally).
type Trigger func(ctx context.Context) error

// CheckEvery is the per-owner limit on manual sweeps.
const CheckEvery = 5 * time.Minute

// Service answers the activity endpoints.
type Service struct {
	Profiles *search.Profiles
	Archive  *search.Archive
	Store    store.Store
	Sources  Sources
	Trigger  Trigger
	Now      func() time.Time

	mu        sync.Mutex
	lastCheck map[string]time.Time
}

// Activity lists the last FeedSize job events with the owner's outcome for
// each, computed against the profile vector and rules as search does (the
// matchers drop filtered jobs without a record), every source's sweep
// status, and the owner's latest deliveries.
func (s *Service) Activity(ctx context.Context, uid string) (Response, error) {
	v, err := s.Profiles.Load(ctx, uid)
	if errors.Is(err, core.ErrNoProfile) {
		// No CV yet: nothing judged or delivered (e2e-live #25).
		return Response{Events: []Item{}, Sources: []Source{}, Deliveries: []store.Delivery{}}, nil
	}
	if err != nil {
		return Response{}, err
	}
	jobs, err := s.Archive.Recent(ctx, FeedDays)
	if err != nil {
		return Response{}, err
	}
	if len(jobs) > FeedSize {
		jobs = jobs[:FeedSize]
	}
	ds, err := s.Store.ListDeliveries(ctx, v.Sub.ID, deliveryLookup)
	if err != nil {
		return Response{}, err
	}
	delivered := make(map[string]store.Delivery, len(ds))
	for _, d := range ds {
		delivered[d.EventID] = d
	}
	resp := Response{Events: make([]Item, 0, len(jobs))}
	for _, j := range jobs {
		r := search.Judge(j, v.Vector, v.Sub.Threshold, v.Sub.Rules)
		it := Item{EventID: j.EventID, Title: j.Title, Company: j.Company, URL: j.URL, Lifecycle: j.Lifecycle,
			ArrivedAt: j.ArrivedAt, Outcome: r.Outcome, Score: r.Score, Bar: r.Bar, Gap: r.Gap, Rule: r.Rule, EmbedMs: j.EmbedMs}
		if d, ok := delivered[j.EventID]; ok {
			// The Delivery's own score and index version are what the
			// owner was shown; the recomputed score may use newer weights.
			it.Outcome, it.Score, it.Bar, it.IndexVersion = OutcomeDelivered, d.Score, d.Threshold, d.IndexVersion
			it.Gap, it.Rule = d.Score-d.Threshold, ""
		}
		resp.Events = append(resp.Events, it)
	}
	if resp.Sources, err = s.Sources.List(ctx); err != nil {
		return Response{}, err
	}
	sort.Slice(resp.Sources, func(i, k int) bool { return resp.Sources[i].ID < resp.Sources[k].ID })
	resp.Deliveries = ds
	if len(resp.Deliveries) > DeliveriesSize {
		resp.Deliveries = resp.Deliveries[:DeliveriesSize]
	}
	if resp.Deliveries == nil {
		resp.Deliveries = []store.Delivery{}
	}
	return resp, nil
}

// CheckNow starts a sweep for an owner with a profile, at most once per
// CheckEvery per owner. It returns when the sweep has been started, not
// finished.
func (s *Service) CheckNow(ctx context.Context, uid string) error {
	if _, err := s.Profiles.Load(ctx, uid); err != nil {
		return err
	}
	if s.Trigger == nil {
		return errors.New("check-now: no ingest trigger configured")
	}
	now := s.Now()
	s.mu.Lock()
	if s.lastCheck == nil {
		s.lastCheck = map[string]time.Time{}
	}
	if last, ok := s.lastCheck[uid]; ok && now.Sub(last) < CheckEvery {
		s.mu.Unlock()
		wait := CheckEvery - now.Sub(last)
		return &core.Error{Code: "rate_limited", Message: "one check every 5 minutes; try again in " + wait.Round(time.Second).String()}
	}
	s.lastCheck[uid] = now
	s.mu.Unlock()
	if err := s.Trigger(ctx); err != nil {
		// A failed trigger did not sweep, so it does not use up the window.
		s.mu.Lock()
		delete(s.lastCheck, uid)
		s.mu.Unlock()
		return err
	}
	return nil
}
