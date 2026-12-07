// Package activity answers GET /activity and POST /check-now: what the Job
// Radar saw lately, what happened to each job for the owner, how each
// source's last sweep went, and a manual sweep.
package activity

import (
	"context"
	"errors"
	"log/slog"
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

	// Health, written by ingest. Zero means unknown (an older ingest or a
	// source not yet polled), so these are omitted rather than sent as 0.
	LatencyMs    int       `firestore:"latency_ms" json:"latency_ms,omitempty"`
	OKRate       float64   `firestore:"ok_rate" json:"ok_rate,omitempty"` // EWMA of poll success, 0..1
	LastGoodAt   time.Time `firestore:"last_good_at" json:"last_good_at,omitzero"`
	Jobs         int       `firestore:"jobs" json:"jobs,omitempty"` // listing size at the last good poll
	JobsDelta    int       `firestore:"jobs_delta" json:"jobs_delta,omitempty"`
	Fails        int       `firestore:"fails" json:"fails,omitempty"`     // consecutive failed polls
	Breaker      string    `firestore:"breaker" json:"breaker,omitempty"` // "" closed | "open"
	BreakerUntil time.Time `firestore:"breaker_until" json:"breaker_until,omitzero"`
	Day          string    `firestore:"day" json:"day,omitempty"` // UTC date the two counts below belong to
	DayOpened    int       `firestore:"day_opened" json:"day_opened,omitempty"`
	DayClosed    int       `firestore:"day_closed" json:"day_closed,omitempty"`
	// Signal marks a news feed or other signal source: it lists no jobs, so 0 jobs is normal for it.
	Signal bool `firestore:"signal" json:"signal,omitempty"`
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
	// The pipeline's hops for this job in ms, nil when unknown: ingest to
	// embedder, embedder to router, the router's scatter to the matchers
	// and back, and (delivered jobs only) the api's delivery. From the
	// router's stamps on events/{id}, so every routed job has the first
	// three, not only the owner's deliveries (Live dock pipeline).
	EmbedMs   *int `json:"embed_ms,omitempty"`
	RouteMs   *int `json:"route_ms,omitempty"`
	MatchMs   *int `json:"match_ms,omitempty"`
	DeliverMs *int `json:"deliver_ms,omitempty"`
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
	s.addHops(ctx, resp.Events, delivered)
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

// addHops fills each item's hop times from the events' stamps (one batch
// read) and, for a delivered job, the delivery's own time. A failed read
// leaves the archive's embed hop: the times are extra, the feed is not.
func (s *Service) addHops(ctx context.Context, items []Item, delivered map[string]store.Delivery) {
	ids := make([]string, len(items))
	for i, it := range items {
		ids[i] = it.EventID
	}
	hops, err := s.Store.EventHops(ctx, ids)
	if err != nil {
		slog.Warn("activity: event hops unavailable", "err", err)
		return
	}
	for i := range items {
		it := &items[i]
		h, ok := hops[it.EventID]
		if !ok {
			continue
		}
		if ms := hopMs(h.Published, h.Embedded); ms != nil {
			it.EmbedMs = ms
		}
		it.RouteMs, it.MatchMs = hopMs(h.Embedded, h.Routed), hopMs(h.Routed, h.Matched)
		// A fill delivers an archived job later (hours, days): only a routed
		// delivery's time is a pipeline hop.
		if d, ok := delivered[it.EventID]; ok && it.Outcome == OutcomeDelivered && d.Route.Mode != "fill" {
			it.DeliverMs = hopMs(h.Matched, d.Hops.Delivered)
		}
	}
}

// hopMs is to minus from in whole ms; nil when either is missing or
// unreadable or the hop runs backwards (clock skew between services).
func hopMs(from, to string) *int {
	a, err1 := time.Parse(time.RFC3339Nano, from)
	b, err2 := time.Parse(time.RFC3339Nano, to)
	if err1 != nil || err2 != nil || b.Before(a) {
		return nil
	}
	ms := int(b.Sub(a).Milliseconds())
	return &ms
}
