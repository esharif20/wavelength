package core

import (
	"context"
	"errors"
	"log/slog"
	"sort"
	"sync"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/steer"
	"github.com/esharif20/wavelength/services/api/internal/store"
	"github.com/esharif20/wavelength/services/api/internal/vec"
)

// Matches is the matches topic payload (schemas/matches.json).
type Matches struct {
	EventID       string      `json:"event_id"`
	Event         EventInfo   `json:"event"`
	Vector        []float64   `json:"vector"`
	Run           *RunInfo    `json:"run"`
	IndexVersion  int         `json:"index_version"`
	Route         store.Route `json:"route"`
	Matches       []Match     `json:"matches"`
	ExactCount    *int        `json:"exact_count"`
	RecallVsExact *float64    `json:"recall_vs_exact"`
	Trace         Trace       `json:"trace"`
}

type EventInfo struct {
	Source      string `json:"source"`
	SourceID    string `json:"source_id"`
	URL         string `json:"url"`
	Title       string `json:"title"`
	Text        string `json:"text"`
	PublishedAt string `json:"published_at"`
	ContentHash string `json:"content_hash"`
	EmbedModel  string `json:"embed_model"`
	JobInfo
}

type RunInfo struct {
	RunID string `json:"run_id"`
	Mode  string `json:"mode"`
	K     int    `json:"k"`
}

type Match struct {
	SubID     string  `json:"sub_id"`
	Score     float64 `json:"score"`
	Threshold float64 `json:"threshold"`
}

type Trace struct {
	PublishedAt string `json:"published_at"`
	EmbeddedAt  string `json:"embedded_at"`
	RoutedAt    string `json:"routed_at"`
	MatchedAt   string `json:"matched_at"`
	DeliveredAt string `json:"delivered_at"`
}

// PermanentError marks a message that will never succeed; the push handler
// acks it instead of letting Pub/Sub retry it into the DLQ.
type PermanentError struct{ Err error }

func (e PermanentError) Error() string { return "permanent: " + e.Err.Error() }

// HandleMatches writes one Delivery per matched subscription. Each write is
// create-if-absent on {sub_id}__{event_id}, so a redelivered message is a
// no-op. Any transient error is returned so Pub/Sub retries the whole
// message; the deliveries already written are skipped on the retry.
func (s *Service) HandleMatches(ctx context.Context, m Matches) error {
	if m.EventID == "" {
		return PermanentError{errors.New("matches message without event_id")}
	}
	if m.Run != nil && m.Run.RunID != "" {
		if s.Lab == nil {
			return nil
		}
		return s.Lab.Record(ctx, m)
	}
	if m.Event.Kind == "job" {
		id, life, drop, err := s.Rekey(ctx, m.EventID, m.Event.Lifecycle, m.Event.URL)
		if err != nil {
			return err
		}
		if drop {
			return nil
		}
		m.EventID, m.Event.Lifecycle = id, life
		if life == "opened" {
			// Closes are reversible: ingest sends 'opened' for a job it had
			// closed (or a wrong close is undone).
			if err := s.Store.ReopenEvent(ctx, m.EventID); err != nil {
				return err
			}
		}
	}
	if m.Event.Kind == "job" && m.Event.Lifecycle == "closed" {
		// The router publishes closed jobs with no matches: retire what the
		// owner already has, never create anything new.
		return s.Store.CloseEvent(ctx, m.EventID, s.now().UTC())
	}
	if len(m.Vector) != vec.Dim {
		return PermanentError{errors.New("matches message without a 384-d vector")}
	}
	if err := s.archive(ctx, m); err != nil {
		return err
	}
	if m.Event.Kind == "job" {
		company := ""
		if m.Event.Company != nil {
			company = m.Event.Company.Name
		}
		// Overwritten each time: an edited job republishes with new text.
		if err := s.putJobText(ctx, m.EventID, m.Event.Title, company, m.Event.Text, m.Event.Requirements); err != nil {
			return err
		}
		if m.Event.Lifecycle == LifecycleRefreshed {
			// Same ad, card fixed (e2e F9): fix the cards the owner has and
			// deliver nothing, so it is never new to a search, push or alert.
			return s.Store.RefreshEvent(ctx, m.EventID, m.Event.PublishedAt, company)
		}
	}
	delivered := s.now().UTC().Format(time.RFC3339Nano)
	for _, mt := range m.Matches {
		if err := s.deliver(ctx, m, mt, delivered); err != nil {
			return err
		}
	}
	if m.Event.Kind == "job" {
		return s.alertPath(ctx, m, delivered)
	}
	return nil
}

// sameRadar reports whether an Event of kind belongs on sub's radar: job
// Events on profile and watched-search subscriptions, everything else on
// research ones.
func sameRadar(kind string, sub store.Subscription) bool {
	return (kind == "job") == sub.JobRadar()
}

// deliver writes one Delivery under the subscription's lock, so it runs
// wholly before or after a PATCH or DELETE of that subscription: a DELETE
// removes it or it is never written, and its contributions use the weights
// of the version the subscription had when it was written.
func (s *Service) deliver(ctx context.Context, m Matches, mt Match, delivered string) error {
	defer s.lockSub(mt.SubID)()
	c, ok, err := s.lookup(ctx, mt.SubID)
	if err != nil || !ok {
		return err
	}
	if !sameRadar(m.Event.Kind, c.sub) {
		// The matcher drops cross-radar matches; this backs it up for a
		// router or snapshot that predates the check. A job never reaches a
		// research or sandbox subscription, nor a paper a profile.
		return nil
	}
	set := s.JobSet(ctx, c.sub)
	if s.additive(c.sub) && m.Event.Kind == "job" {
		// The matcher passed the CV match at the bar less DialDelta
		// (entry); the dials decide the rest.
		score, cos, _ := JobScore(set, m.Vector, c.base, c.sub.Weights)
		if !Above(score, cos, c.sub.Threshold) {
			return nil
		}
		mt.Score, mt.Threshold = score, c.sub.Threshold
	}
	d := s.newDelivery(m, mt, c, set, delivered)
	if m.Event.Kind == "job" && c.sub.Kind == store.KindProfile {
		// Skip the embedder calls when a redelivered message would
		// change nothing. A below-bar alert delivery is the exception: a
		// board posting of the same job now clears the bar, so it moves
		// into the normal picks.
		if old, err := s.Store.GetDelivery(ctx, d.ID); err == nil {
			if !old.BelowBar {
				return nil
			}
			return s.refresh(ctx, old, d)
		}
		v, err := s.judge(ctx, c.sub, m)
		if err != nil {
			return err
		}
		d.Verdict = &v
		if v.Show {
			if d.RequirementFit, err = s.requirementFit(ctx, c.sub.OwnerUID, m.Event.Requirements); err != nil {
				return err
			}
		}
	}
	err = s.Store.CreateDelivery(ctx, d)
	if errors.Is(err, store.ErrExists) {
		return nil
	}
	return err
}

// newDelivery is the Delivery doc for one (event, subscription) pair.
func (s *Service) newDelivery(m Matches, mt Match, c cached, set *steer.Set, delivered string) store.Delivery {
	// Contributions use the subscription's current weights. If the router
	// matched this event against an older index_version (it was in flight
	// during a PATCH), they describe the new vector and may not add up to the
	// recorded score; index_version records which vector matched.
	contrib := s.explain(m.Vector, c, set)
	d := store.Delivery{
		ID:            store.DeliveryID(mt.SubID, m.EventID),
		SubID:         mt.SubID,
		OwnerUID:      c.sub.OwnerUID,
		EventID:       m.EventID,
		Event:         store.DeliveryEvent{Title: m.Event.Title, URL: m.Event.URL, Source: m.Event.Source, PublishedAt: m.Event.PublishedAt},
		Score:         mt.Score,
		Threshold:     mt.Threshold,
		Contributions: contrib,
		Route:         m.Route,
		Hops: store.Hops{Published: m.Trace.PublishedAt, Embedded: m.Trace.EmbeddedAt, Routed: m.Trace.RoutedAt,
			Matched: m.Trace.MatchedAt, Delivered: delivered},
		IndexVersion: m.IndexVersion,
	}
	if m.Event.Kind == "job" {
		d.Kind = "job"
		d.Event = m.Event.cardFields(d.Event)
		if m.Event.Source == AlertSource {
			d.Event.LinkedInURL = m.Event.URL
		}
	}
	if IsSandbox(mt.SubID) {
		d.Sandbox = true
		e := s.now().Add(SandboxTTL).UTC()
		d.ExpiresAt = &e
	}
	return d
}

// LifecycleRefreshed is a job republished with the same ad and a fixed
// card (posted date, company name); see ingest's cardFixed.
const LifecycleRefreshed = "refreshed"

// AlertSource is the Event source of a job read from a LinkedIn alert email.
const AlertSource = "linkedin_alert"

// alertOwnersTTL bounds how stale the cached alert owners may be; minting
// or dropping an email-ingest token takes effect within it.
const alertOwnersTTL = 5 * time.Minute

func (s *Service) alertOwners(ctx context.Context) ([]store.Profile, error) {
	s.mu.Lock()
	if s.now().Before(s.alertUntil) {
		o := s.alertCache
		s.mu.Unlock()
		return o, nil
	}
	s.mu.Unlock()
	o, err := s.Store.AlertOwners(ctx)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.alertCache, s.alertUntil = o, s.now().Add(alertOwnersTTL)
	s.mu.Unlock()
	return o, nil
}

// alertPath is JR-37 option A: a LinkedIn alert job that passes the hard
// rules reaches the alert owner's profile subscription even below the bar
// (and nobody else's: watched searches and other users only get what the
// matcher matched). A later Event for the same event_id (a board posting
// that collapsed into the alert's id) refreshes that below-bar delivery's
// score, which the matcher alone would not do while it stays below.
func (s *Service) alertPath(ctx context.Context, m Matches, delivered string) error {
	owners, err := s.alertOwners(ctx)
	if err != nil || len(owners) == 0 {
		return err
	}
	matched := map[string]bool{}
	for _, mt := range m.Matches {
		matched[mt.SubID] = true
	}
	for _, p := range owners {
		if p.SubID == "" || matched[p.SubID] || p.Status == store.ProfileDeleting {
			continue
		}
		if err := s.alertDeliver(ctx, m, p.SubID, delivered); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) alertDeliver(ctx context.Context, m Matches, subID, delivered string) error {
	defer s.lockSub(subID)()
	c, ok, err := s.lookup(ctx, subID)
	if err != nil || !ok || c.sub.Kind != store.KindProfile {
		return err
	}
	old, err := s.Store.GetDelivery(ctx, store.DeliveryID(subID, m.EventID))
	exists := err == nil
	switch {
	case err != nil && !errors.Is(err, store.ErrNotFound):
		return err
	case exists && !old.BelowBar:
		return nil
	case !exists && m.Event.Source != AlertSource:
		return nil
	}
	set := s.JobSet(ctx, c.sub)
	score, cos, _ := JobScore(set, m.Vector, c.base, c.sub.Weights)
	d := s.newDelivery(m, Match{SubID: subID, Score: score, Threshold: c.sub.Threshold}, c, set, delivered)
	d.BelowBar = !jobAbove(set, score, cos, c.sub.Threshold)
	if exists {
		return s.refresh(ctx, old, d)
	}
	v, err := s.judge(ctx, c.sub, m)
	if err != nil {
		return err
	}
	if !v.Show {
		return nil
	}
	d.Verdict = &v
	if d.RequirementFit, err = s.requirementFit(ctx, c.sub.OwnerUID, m.Event.Requirements); err != nil {
		return err
	}
	err = s.Store.CreateDelivery(ctx, d)
	if errors.Is(err, store.ErrExists) {
		return nil
	}
	return err
}

// refresh updates a below-bar alert delivery with a later Event's score
// (update, not create-if-absent). The alert's LinkedIn link stays on the
// card. Hops restart only when it clears the bar, so it lands in today's
// picks rather than in the day the alert arrived.
func (s *Service) refresh(ctx context.Context, old, d store.Delivery) error {
	if d.Event.LinkedInURL == "" {
		d.Event.LinkedInURL = old.Event.LinkedInURL
	}
	if d.BelowBar {
		d.Hops, d.Route = old.Hops, old.Route
	}
	return s.Store.RefreshDelivery(ctx, d)
}

// archive keeps the event and its vector for replay: the vector goes to the
// blob store, the metadata to events/{id} (TTL 30 d).
func (s *Service) archive(ctx context.Context, m Matches) error {
	pub, err := time.Parse(time.RFC3339Nano, m.Event.PublishedAt)
	if err != nil {
		pub = s.now()
	}
	summary := m.Event.Text
	if r := []rune(summary); len(r) > 500 {
		summary = string(r[:500])
	}
	e := store.Event{ID: m.EventID, Source: m.Event.Source, SourceID: m.Event.SourceID, URL: m.Event.URL,
		Title: m.Event.Title, Summary: summary, PublishedAt: pub.UTC(), ContentHash: m.Event.ContentHash,
		EmbedModel: m.Event.EmbedModel, VectorURI: s.Blob.URI(eventKey(m.EventID)),
		ExpiresAt: s.now().Add(30 * 24 * time.Hour).UTC(), Kind: m.Event.Kind,
		Hops: store.Hops{Published: m.Trace.PublishedAt, Embedded: m.Trace.EmbeddedAt, Routed: m.Trace.RoutedAt, Matched: m.Trace.MatchedAt}}
	s.archMu.Lock()
	_, have := s.arch[m.EventID]
	s.archMu.Unlock()
	if !have {
		if err := s.Blob.Put(ctx, eventKey(m.EventID), vec.EncodeF32(m.Vector)); err != nil {
			return err
		}
		if err := s.Store.PutEvent(ctx, e); err != nil {
			return err
		}
	}
	s.archMu.Lock()
	if s.arch == nil {
		s.arch = map[string]archived{}
	}
	s.arch[m.EventID] = archived{ev: e, vec: m.Vector}
	s.archMu.Unlock()
	return nil
}

// loadArchive fills the in-memory archive from Firestore once per process,
// so replay works after a cold start.
func (s *Service) loadArchive(ctx context.Context) error {
	s.archMu.Lock()
	loaded := s.archLoaded
	s.archMu.Unlock()
	if loaded {
		return nil
	}
	evs, err := s.Store.ListEvents(ctx, s.now().Add(-30*24*time.Hour))
	if err != nil {
		return err
	}
	type res struct {
		e store.Event
		v []float64
	}
	out := make(chan res, len(evs))
	sem := make(chan struct{}, 16)
	var wg sync.WaitGroup
	for _, e := range evs {
		s.archMu.Lock()
		_, have := s.arch[e.ID]
		s.archMu.Unlock()
		if have {
			continue
		}
		wg.Add(1)
		go func(e store.Event) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			b, _, err := s.Blob.Get(ctx, eventKey(e.ID))
			if err != nil {
				slog.Warn("archive vector missing", "event_id", e.ID, "err", err)
				return
			}
			rows, err := vec.DecodeF32(b, vec.Dim)
			if err != nil || len(rows) != 1 {
				return
			}
			out <- res{e, rows[0]}
		}(e)
	}
	wg.Wait()
	close(out)
	s.archMu.Lock()
	defer s.archMu.Unlock()
	if s.arch == nil {
		s.arch = map[string]archived{}
	}
	for r := range out {
		s.arch[r.e.ID] = archived{ev: r.e, vec: r.v}
	}
	s.archLoaded = true
	return nil
}

type ReplayMatch struct {
	Event         store.Event        `json:"event"`
	Score         float64            `json:"score"`
	Contributions map[string]float64 `json:"contributions"`
}

const replayLimit = 100

// Replay scores archived events against the subscription's current steered
// vector (exact, in process) and returns those at or above its threshold,
// best first. The window is the `days` before the newest archived event, not
// before now: the demo replays a frozen snapshot whose dates are in the past.
func (s *Service) Replay(ctx context.Context, sub store.Subscription, days int) ([]ReplayMatch, error) {
	if days <= 0 || days > 30 {
		return nil, errf("invalid", "days must be 1 to 30")
	}
	c, ok, err := s.lookup(ctx, sub.ID)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errf("not_found", "subscription %s not found", sub.ID)
	}
	if err := s.loadArchive(ctx); err != nil {
		return nil, err
	}
	set := s.JobSet(ctx, c.sub)
	s.archMu.Lock()
	var newest time.Time
	for _, a := range s.arch {
		if a.ev.PublishedAt.After(newest) {
			newest = a.ev.PublishedAt
		}
	}
	since := newest.Add(-time.Duration(days) * 24 * time.Hour)
	out := []ReplayMatch{}
	for _, a := range s.arch {
		if a.ev.PublishedAt.Before(since) || !sameRadar(a.ev.Kind, c.sub) {
			continue
		}
		if score, cos, _ := JobScore(set, a.vec, c.base, c.sub.Weights); jobAbove(set, score, cos, c.sub.Threshold) {
			contrib := s.explain(a.vec, c, set)
			out = append(out, ReplayMatch{Event: a.ev, Score: score, Contributions: contrib})
		}
	}
	s.archMu.Unlock()
	sort.Slice(out, func(i, j int) bool { return out[i].Score > out[j].Score })
	if len(out) > replayLimit {
		out = out[:replayLimit]
	}
	return out, nil
}

// Deliveries lists a subscription's newest deliveries.
func (s *Service) Deliveries(ctx context.Context, subID string, limit int) ([]store.Delivery, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	return s.Store.ListDeliveries(ctx, subID, limit)
}

// Feedback records +1, -1 or 0 on a delivery the caller may see.
func (s *Service) Feedback(ctx context.Context, d store.Delivery, value int) error {
	if value < -1 || value > 1 {
		return errf("invalid", "value must be 1, -1 or 0")
	}
	return s.Store.SetFeedback(ctx, d.ID, value)
}

func (s *Service) GetDelivery(ctx context.Context, id string) (store.Delivery, error) {
	d, err := s.Store.GetDelivery(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return d, errf("not_found", "delivery %s not found", id)
	}
	return d, err
}
