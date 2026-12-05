// Package core is the api's service layer: subscriptions and their steered
// vectors, the index version bump, the idempotent delivery writer and replay.
// HTTP handlers call it after authentication and ownership checks.
package core

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/esharif20/wavelength/libs/go/skills"
	"github.com/esharif20/wavelength/services/api/internal/googleid"
	"hash/fnv"
	"log/slog"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/blob"
	"github.com/esharif20/wavelength/services/api/internal/index"
	"github.com/esharif20/wavelength/services/api/internal/steer"
	"github.com/esharif20/wavelength/services/api/internal/store"
	"github.com/esharif20/wavelength/services/api/internal/vec"
	"github.com/esharif20/wavelength/services/api/internal/verdict"
)

// Error is a client-facing error with a contract code: not_found, forbidden,
// unauthenticated, invalid, rate_limited, stale_index.
type Error struct{ Code, Message string }

func (e *Error) Error() string { return e.Code + ": " + e.Message }

func errf(code, format string, a ...any) error { return &Error{code, fmt.Sprintf(format, a...)} }

const (
	DefaultThreshold = 0.62
	SandboxTTL       = time.Hour
	sandboxPrefix    = "sbx_"
	cacheTTL         = time.Minute
)

type Embedder interface {
	Embed(ctx context.Context, texts []string) ([][]float64, error)
}

// LabSink receives Matches that belong to a Lab run.
type LabSink interface {
	Record(ctx context.Context, m Matches) error
}

// IDTokenVerifier checks a Google ID token (googleid.Verifier).
type IDTokenVerifier interface {
	Verify(ctx context.Context, raw string) (googleid.Claims, error)
}

type Service struct {
	// Evidence keeps the owner's gap answers (cover v5). Set in main.go: Store is wrapped (notify.Store), so it cannot
	// be found by asserting on Store. Nil falls back to Store itself (the Mem store in tests).
	Evidence store.EvidenceStore
	// IDTokens verifies the Google ID tokens a keyless Gmail script sends as
	// Bearer; nil refuses every Bearer (no script client id configured).
	IDTokens IDTokenVerifier
	// MailDelete removes the owner's mail records (JR-70) in the profile
	// cascade; nil when mail is not wired.
	MailDelete func(ctx context.Context, uid string) error
	// GoogleDelete revokes and removes the owner's connected Google accounts
	// (Connections, package gconnect) in the profile cascade; nil: none.
	GoogleDelete func(ctx context.Context, uid string) error
	// Mean returns the archive mean the verdict centres on (the same
	// RecentDays mean search and fill use); nil turns the interest gate
	// and avoid list off on the push path.
	Mean func(ctx context.Context) ([]float64, error)
	// Hide is the eligibility kinds that hide (VERDICT_HIDE_KINDS).
	Hide verdict.HideKinds
	// Verdicts re-judges at read time (JR-59): the current verdict of
	// every archived job for uid's profile, so an avoid phrase, facts or
	// rule change applies to deliveries already made. Nil: the inbox uses
	// the verdict each delivery was made with.
	Verdicts func(ctx context.Context, uid string, eventIDs []string) (map[string]store.Verdict, error)
	// LiveScore scores archived jobs against uid's profile as it is now
	// (current CV and weights), so the inbox judges a delivery by the
	// score the client shows and the radar counts, not the one it was
	// delivered with (e2e-live P0 #4). Nil, or a job it does not know:
	// the delivery's own score.
	LiveScore func(ctx context.Context, uid string) (func(eventID string) (Live, bool), error)
	// DialSample is a sample of the archive's job vectors the dials'
	// stats (steer.Stat) are measured over, the same slice until it is
	// refreshed; nil scores job profiles with the steered vector.
	DialSample func(ctx context.Context) ([][]float64, error)
	// Skills is the tech taxonomy for pasted jobs; nil extracts no skills.
	Skills   *skills.Taxonomy
	Store    store.Store
	Blob     blob.Store
	Index    *index.Writer
	Concepts *steer.Set
	// JobConcepts are the Job radar dials; nil steers job subscriptions
	// with Concepts.
	JobConcepts *steer.Set
	// Calibrate returns the score of the k-th best job of the last 30 days
	// for a job subscription steered to vec, under its rules, and how many
	// jobs passed (search.Service.CalibrateSub). Nil keeps every bar as set.
	Calibrate func(ctx context.Context, sub store.Subscription, vec []float64, k int) (bar float64, n int, err error)

	// LiveTwin finds an open archived job with this apply URL other than
	// exceptID (search.Archive.LiveTwin); nil skips the re-key check (Rekey).
	LiveTwin func(ctx context.Context, url, exceptID string) (eventID string, ok bool, err error)
	// OpenByURL reports another open archived job with this apply URL than
	// exceptID (search.Archive.OpenTwin): Rekey's second check for a
	// 'closed', normalised on both sides. Nil: ingest's events only.
	OpenByURL func(ctx context.Context, url, exceptID string) (bool, error)
	Embed     Embedder
	Lab       LabSink
	Tailor    CVParser
	Render    Renderer
	Cover     CoverStreamer
	// Capture reads captured ATS postings; nil stores links only.
	Capture Fetcher
	Now     func() time.Time

	mu    sync.Mutex
	cache map[string]cached // sub_id → subscription state for the delivery path
	gone  map[string]bool   // tombstones: subscriptions with a DELETE started

	locks  [lockStripes]sync.Mutex // per-subscription (striped) locks
	ulocks [lockStripes]sync.Mutex // per-user (striped) locks for profile changes

	// bvecs caches each profile's bullet vectors for requirement_fit;
	// reqs caches requirement vectors by text.
	bvecs map[string]bulletVecs
	reqs  map[string][]float64
	// dials caches each profile's bullet-to-dial tags (BulletDials) by
	// the key of the CV, spokes and day they were worked out for.
	dials map[string]cachedDials
	// dialStats caches the dials' archive stats (JobSet).
	dialStats *dialCache

	Events    Publisher // events.raw: pasted jobs
	TailorReq Publisher // tailor.requests: shortlisted jobs

	archMu     sync.Mutex
	arch       map[string]archived
	archLoaded bool

	// alertCache holds the email-ingest token holders until alertUntil (under mu).
	alertCache []store.Profile
	alertUntil time.Time
}

type cached struct {
	sub     store.Subscription
	base    []float64
	missing bool
	until   time.Time
}

type archived struct {
	ev  store.Event
	vec []float64
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func newID() string {
	b := make([]byte, 10)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func baseKey(id string) string    { return "subs/" + id + "/base.f32" }
func sandboxKey(id string) string { return "sandbox/" + id + ".json" }
func eventKey(id string) string   { return "archive/vectors/" + id + ".f32" }

// IsSandbox reports whether id is an ephemeral sandbox subscription.
func IsSandbox(id string) bool { return strings.HasPrefix(id, sandboxPrefix) }

// SandboxExpiry reads the expiry encoded in a sandbox id. Encoding it in the
// id lets the index writer drop expired rows without reading any state.
func SandboxExpiry(id string) (time.Time, bool) {
	parts := strings.SplitN(strings.TrimPrefix(id, sandboxPrefix), "_", 2)
	if !IsSandbox(id) || len(parts) != 2 {
		return time.Time{}, false
	}
	sec, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		return time.Time{}, false
	}
	return time.Unix(sec, 0), true
}

// SandboxExpired is the index writer's Drop hook.
func (s *Service) SandboxExpired(id string) bool {
	exp, ok := SandboxExpiry(id)
	return ok && !s.now().Before(exp)
}

// Input is the body of POST /subscriptions and PATCH /subscriptions/{id}.
type Input struct {
	// Radar "job" makes a Job Radar search subscription ("Watch this"):
	// job Events only, under the owner's profile rules. Empty is research.
	Radar     string             `json:"radar,omitempty"`
	Text      *string            `json:"text"`
	Threshold *float64           `json:"threshold"`
	Weights   map[string]float64 `json:"weights"`
	// PickK calibrates a job subscription's bar (k-th best of the month);
	// a Threshold instead is a manual bar.
	PickK *int `json:"pick_k,omitempty"`
}

func (s *Service) validate(in Input) error {
	if in.Radar != "" && in.Radar != "job" && in.Radar != "research" {
		return errf("invalid", `radar must be "job" or "research"`)
	}
	if in.Text != nil {
		if t := strings.TrimSpace(*in.Text); t == "" || len(t) > 2000 {
			return errf("invalid", "text must be 1 to 2000 characters")
		}
	}
	if in.PickK != nil && (*in.PickK < 1 || *in.PickK > MaxPickK) {
		return errf("invalid", "pick_k must be 1..%d", MaxPickK)
	}
	if in.PickK != nil && in.Threshold != nil {
		return errf("invalid", "set pick_k or threshold, not both")
	}
	if in.Threshold != nil && (math.IsNaN(*in.Threshold) || *in.Threshold <= 0 || *in.Threshold > 1) {
		return errf("invalid", "threshold must be in (0, 1]")
	}
	if err := s.Concepts.Validate(in.Weights); err != nil {
		return errf("invalid", "%v", err)
	}
	return nil
}

func (s *Service) embedBase(ctx context.Context, id, text string) ([]float64, string, error) {
	vs, err := s.Embed.Embed(ctx, []string{text})
	if err != nil {
		return nil, "", fmt.Errorf("embed: %w", err)
	}
	if len(vs[0]) != vec.Dim {
		return nil, "", fmt.Errorf("embed: %d dims", len(vs[0]))
	}
	if err := s.Blob.Put(ctx, baseKey(id), vec.EncodeF32(vs[0])); err != nil {
		return nil, "", err
	}
	return vs[0], s.Blob.URI(baseKey(id)), nil
}

// Calibrated bars (Calibrate). Raw cosines are compressed into a narrow
// band that differs per subscription, so one fixed bar never fires for
// some and always for others (2026-12-03: 0 pushes to the owner in 7
// days). A rank in the subscription's own distribution means the same for
// every one: a new job that beats its k-th best of the month is pushed,
// about k a month.
const (
	DefaultProfilePickK = 60
	DefaultSearchPickK  = 20
	MaxPickK            = 500
	// ManualBar as PickK keeps the Threshold set by hand.
	ManualBar = -1
)

// calibrate sets a job subscription's Threshold from Calibrate; it reports
// whether the bar changed. A failure or an empty archive keeps the bar.
func (s *Service) calibrate(ctx context.Context, sub *store.Subscription, base []float64) bool {
	if s.Calibrate == nil || !sub.JobRadar() || sub.PickK == ManualBar {
		return false
	}
	k := sub.PickK
	if k == 0 {
		k = DefaultSearchPickK
		if sub.Kind == store.KindProfile {
			k = DefaultProfilePickK
		}
	}
	vec := s.entry(*sub, base).Vec
	if s.additive(*sub) {
		// The bar is the k-th best CV match, under the rules alone: the
		// dials (and the gate their weights drive) must not move it.
		calSub := *sub
		calSub.Weights = nil
		bar, n, err := s.Calibrate(ctx, calSub, vec, k)
		return s.setBar(ctx, sub, bar, n, err)
	}
	bar, n, err := s.Calibrate(ctx, *sub, vec, k)
	return s.setBar(ctx, sub, bar, n, err)
}

// setBar stores a calibrated bar; a failure or an empty archive keeps the
// old one.
func (s *Service) setBar(ctx context.Context, sub *store.Subscription, bar float64, n int, err error) bool {
	if err != nil {
		slog.WarnContext(ctx, "calibrate bar", "sub", sub.ID, "err", err)
		return false
	}
	if n == 0 {
		return false
	}
	bar = math.Round(bar*1e4) / 1e4
	at := s.now().UTC()
	changed := bar != sub.Threshold
	sub.Threshold, sub.BarN, sub.BarAt = bar, n, &at
	return changed
}

// Recalibrate recomputes every calibrated job subscription's bar against
// the archive as it now is (nightly), moving the index with it, and the
// profile's shown bar. It returns how many bars changed.
func (s *Service) Recalibrate(ctx context.Context) (int, error) {
	changed := 0
	for _, kind := range []string{store.KindProfile, store.KindSearch} {
		subs, err := s.Store.ListSubscriptionsByKind(ctx, kind)
		if err != nil {
			return changed, err
		}
		for _, sub := range subs {
			if sub.PickK == ManualBar {
				continue
			}
			ok, err := s.recalibrate(ctx, sub)
			if err != nil {
				return changed, err
			}
			if ok {
				changed++
			}
		}
	}
	return changed, nil
}

func (s *Service) recalibrate(ctx context.Context, sub store.Subscription) (bool, error) {
	defer s.lockSub(sub.ID)()
	base, err := s.loadBase(ctx, sub.ID)
	if err != nil {
		slog.WarnContext(ctx, "recalibrate: no base vector", "sub", sub.ID, "err", err)
		return false, nil
	}
	if !s.calibrate(ctx, &sub, base) {
		return false, nil
	}
	v, err := s.Index.Apply(ctx, index.Change{Upserts: []index.Entry{s.entry(sub, base)}})
	if err != nil {
		return false, err
	}
	sub.IndexVersion, sub.UpdatedAt = v, s.now().UTC()
	if err := s.Store.UpdateSubscription(ctx, sub); err != nil {
		return false, err
	}
	s.forget(sub.ID)
	if sub.Kind == store.KindProfile {
		if p, err := s.Store.GetProfile(ctx, sub.OwnerUID); err == nil && p.SubID == sub.ID {
			p.Threshold = sub.Threshold
			if err := s.Store.PutProfile(ctx, p); err != nil {
				return true, err
			}
		}
	}
	return true, nil
}

// entry is sub's index row for the matcher. A job profile's row is its CV
// match alone at the bar less DialDelta: the matcher cannot add per-dial
// terms, so it passes every job the dials could lift over the bar, and
// deliver scores it in full (Above). Its bar is calibrated on this row too,
// so the bar is the CV match's own and never moves with the dials.
func (s *Service) entry(sub store.Subscription, base []float64) index.Entry {
	if s.additive(sub) {
		u, _ := vec.Normalize(base)
		return index.Entry{SubID: sub.ID, Threshold: sub.Threshold - DialDelta, Vec: u, Rules: sub.Rules, Radar: "job"}
	}
	st, _ := s.ConceptsFor(sub).Steer(base, sub.Weights)
	e := index.Entry{SubID: sub.ID, Threshold: sub.Threshold, Vec: st, Rules: sub.Rules}
	if sub.JobRadar() {
		e.Radar = "job"
	}
	return e
}

func (s *Service) newSub(ctx context.Context, id, owner string, in Input) (store.Subscription, []float64, error) {
	if in.Text == nil {
		return store.Subscription{}, nil, errf("invalid", "text is required")
	}
	if err := s.validate(in); err != nil {
		return store.Subscription{}, nil, err
	}
	now := s.now().UTC()
	sub := store.Subscription{ID: id, OwnerUID: owner, Text: strings.TrimSpace(*in.Text), Threshold: DefaultThreshold,
		Weights: map[string]float64{}, CreatedAt: now, UpdatedAt: now}
	if in.Threshold != nil {
		sub.Threshold, sub.PickK = *in.Threshold, ManualBar
	}
	if in.PickK != nil {
		sub.PickK = *in.PickK
	}
	if in.Radar == "job" {
		if owner == "" {
			return sub, nil, errf("invalid", "a sandbox subscription is research only")
		}
		sub.Kind = store.KindSearch
		// The owner's hard rules (country, seniority, visa, fields) apply to
		// a watched search as to the profile.
		if p, err := s.Store.GetProfile(ctx, owner); err == nil && p.SubID != "" {
			if ps, err := s.Store.GetSubscription(ctx, p.SubID); err == nil && ps.Rules != nil {
				r := *ps.Rules
				sub.Rules = &r
			}
		}
	}
	for k, v := range in.Weights {
		sub.Weights[k] = v
	}
	base, uri, err := s.embedBase(ctx, id, sub.Text)
	if err != nil {
		return sub, nil, err
	}
	sub.BaseVectorURI = uri
	s.calibrate(ctx, &sub, base)
	v, err := s.Index.Apply(ctx, index.Change{Upserts: []index.Entry{s.entry(sub, base)}})
	if err != nil {
		return sub, nil, err
	}
	sub.IndexVersion = v
	return sub, base, nil
}

// CreateSubscription embeds the text, writes the steered vector into a new
// index version and then saves the document.
func (s *Service) CreateSubscription(ctx context.Context, owner string, in Input) (store.Subscription, error) {
	sub, base, err := s.newSub(ctx, newID(), owner, in)
	if err != nil {
		return sub, err
	}
	if err := s.Store.CreateSubscription(ctx, sub); err != nil {
		// Undo the index row so an unsaved subscription cannot match.
		_, _ = s.Index.Apply(context.WithoutCancel(ctx), index.Change{Deletes: []string{sub.ID}})
		return sub, err
	}
	s.remember(sub, base)
	return sub, nil
}

// CreateSandbox makes an ephemeral subscription that lives 1 h. It is kept in
// the blob store, not in the subscriptions collection.
func (s *Service) CreateSandbox(ctx context.Context, in Input) (store.Subscription, error) {
	exp := s.now().Add(SandboxTTL)
	id := fmt.Sprintf("%s%d_%s", sandboxPrefix, exp.Unix(), newID())
	sub, base, err := s.newSub(ctx, id, "", in)
	if err != nil {
		return sub, err
	}
	if err := s.putSandbox(ctx, sub); err != nil {
		return sub, err
	}
	s.remember(sub, base)
	return sub, nil
}

func (s *Service) putSandbox(ctx context.Context, sub store.Subscription) error {
	type stored struct {
		store.Subscription
		BaseVectorURI string `json:"base_vector_uri"`
	}
	b, _ := json.Marshal(stored{sub, sub.BaseVectorURI})
	return s.Blob.Put(ctx, sandboxKey(sub.ID), b)
}

// GetSubscription returns a saved or sandbox subscription; expired sandbox
// subscriptions are not_found.
func (s *Service) GetSubscription(ctx context.Context, id string) (store.Subscription, error) {
	if !IsSandbox(id) {
		sub, err := s.Store.GetSubscription(ctx, id)
		if errors.Is(err, store.ErrNotFound) {
			return sub, errf("not_found", "subscription %s not found", id)
		}
		return sub, err
	}
	if s.SandboxExpired(id) {
		return store.Subscription{}, errf("not_found", "sandbox subscription expired")
	}
	b, _, err := s.Blob.Get(ctx, sandboxKey(id))
	if errors.Is(err, blob.ErrNotFound) {
		return store.Subscription{}, errf("not_found", "subscription %s not found", id)
	}
	if err != nil {
		return store.Subscription{}, err
	}
	var sub struct {
		store.Subscription
		BaseVectorURI string `json:"base_vector_uri"`
	}
	if err := json.Unmarshal(b, &sub); err != nil {
		return store.Subscription{}, err
	}
	sub.Subscription.BaseVectorURI = sub.BaseVectorURI
	return sub.Subscription, nil
}

func (s *Service) ListSubscriptions(ctx context.Context, owner string) ([]store.Subscription, error) {
	return s.Store.ListSubscriptions(ctx, owner)
}

func (s *Service) loadBase(ctx context.Context, id string) ([]float64, error) {
	b, _, err := s.Blob.Get(ctx, baseKey(id))
	if err != nil {
		return nil, fmt.Errorf("base vector %s: %w", id, err)
	}
	rows, err := vec.DecodeF32(b, vec.Dim)
	if err != nil || len(rows) != 1 {
		return nil, fmt.Errorf("base vector %s: %v", id, err)
	}
	return rows[0], nil
}

// PatchSubscription recomputes the steered vector and writes index v(N+1).
// When it returns, meta.json already names v(N+1), so the next event the
// router handles is matched against the new vector (read-your-writes).
//
// It holds the subscription's lock and re-reads the document under it, so
// concurrent PATCHes apply one after another on the latest state (no lost
// fields, document and index agree), and a DELETE either runs entirely
// before (PATCH returns not_found) or after.
func (s *Service) PatchSubscription(ctx context.Context, snap store.Subscription, in Input) (out store.Subscription, err error) {
	if err := s.validate(in); err != nil {
		return snap, err
	}
	defer s.lockSub(snap.ID)()
	if s.isGone(snap.ID) {
		return snap, errf("not_found", "subscription %s was deleted", snap.ID)
	}
	sub, err := s.GetSubscription(ctx, snap.ID)
	if err != nil {
		return snap, err
	}
	base, err := s.loadBase(ctx, sub.ID)
	if errors.Is(err, blob.ErrNotFound) {
		return sub, errf("not_found", "subscription %s was deleted", sub.ID)
	}
	if err != nil {
		return sub, err
	}
	if in.Text != nil && strings.TrimSpace(*in.Text) != sub.Text {
		old := base
		sub.Text = strings.TrimSpace(*in.Text)
		if base, sub.BaseVectorURI, err = s.embedBase(ctx, sub.ID, sub.Text); err != nil {
			return sub, err
		}
		defer func() {
			if err != nil {
				// The new text was not saved: put its base vector back so
				// base.f32 keeps describing the stored text.
				_ = s.Blob.Put(context.WithoutCancel(ctx), baseKey(sub.ID), vec.EncodeF32(old))
			}
		}()
	}
	if in.Threshold != nil {
		sub.Threshold, sub.PickK = *in.Threshold, ManualBar
	}
	if in.PickK != nil {
		sub.PickK = *in.PickK
	}
	if in.Weights != nil {
		// Weights replace the whole map: the radar control sends every spoke.
		sub.Weights = map[string]float64{}
		for k, v := range in.Weights {
			if v != 0 {
				sub.Weights[k] = v
			}
		}
	}
	s.calibrate(ctx, &sub, base)
	s.forget(sub.ID)
	v, err := s.Index.Apply(ctx, index.Change{Upserts: []index.Entry{s.entry(sub, base)}})
	if err != nil {
		return sub, err
	}
	sub.IndexVersion = v
	sub.UpdatedAt = s.now().UTC()
	if IsSandbox(sub.ID) {
		err = s.putSandbox(ctx, sub)
	} else {
		err = s.Store.UpdateSubscription(ctx, sub)
	}
	if err != nil {
		return sub, err
	}
	s.remember(sub, base)
	return sub, nil
}

// DeleteSubscription removes the subscription's index row, its deliveries
// owned by owner, its base vector and finally its document. It holds the
// subscription's lock and tombstones the id first, so no PATCH or delivery
// can run in between or after. Every step tolerates work already done, and
// the document goes last, so a DELETE that failed part-way can be retried;
// if the document is already gone it still cleans up the rest.
func (s *Service) DeleteSubscription(ctx context.Context, subID, owner string) error {
	defer s.lockSub(subID)()
	s.tombstone(subID)
	if _, err := s.Index.Apply(ctx, index.Change{Deletes: []string{subID}}); err != nil {
		return err
	}
	if _, err := s.Store.DeleteDeliveries(ctx, subID, owner); err != nil {
		return err
	}
	if err := s.Blob.Delete(ctx, baseKey(subID)); err != nil {
		return err
	}
	if err := s.Store.DeleteSubscription(ctx, subID); err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}
	return nil
}

// --- per-subscription locks, tombstones and the delivery-path cache.
// The api is deployed as one Cloud Run instance (--max-instances 1), so
// these in-process structures see every PATCH, DELETE and delivery: the
// cache is updated under the subscription's lock and is never stale here.
// The TTL only bounds memory. After a restart the cache is empty and the
// tombstones are gone, but by then the documents they guarded are deleted.

const lockStripes = 64

func (s *Service) lockSub(id string) func() {
	h := fnv.New32a()
	_, _ = h.Write([]byte(id))
	m := &s.locks[h.Sum32()%lockStripes]
	m.Lock()
	return m.Unlock
}

func (s *Service) tombstone(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.gone == nil {
		s.gone = map[string]bool{}
	}
	s.gone[id] = true
	delete(s.cache, id)
}

func (s *Service) isGone(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.gone[id]
}

func (s *Service) remember(sub store.Subscription, base []float64) {
	s.rememberCached(cached{sub: sub, base: base})
}

func (s *Service) rememberCached(c cached) {
	sub := c.sub
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.gone[sub.ID] {
		return // a DELETE has started; never re-cache the subscription as present
	}
	if s.cache == nil {
		s.cache = map[string]cached{}
	}
	c.until = s.now().Add(cacheTTL)
	s.cache[sub.ID] = c
}

func (s *Service) markMissing(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cache == nil {
		s.cache = map[string]cached{}
	}
	s.cache[id] = cached{missing: true, until: s.now().Add(cacheTTL)}
}

func (s *Service) forget(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.cache, id)
}

// lookup returns the subscription and base vector for a matched sub_id, or
// ok=false for ids with no subscription (deleted, expired sandbox, or the
// Lab's synthetic subscriptions).
func (s *Service) lookup(ctx context.Context, id string) (cached, bool, error) {
	if IsSynthetic(id) || s.isGone(id) {
		return cached{}, false, nil
	}
	s.mu.Lock()
	c, hit := s.cache[id]
	s.mu.Unlock()
	if hit && s.now().Before(c.until) {
		return c, !c.missing, nil
	}
	sub, err := s.GetSubscription(ctx, id)
	var ce *Error
	if errors.As(err, &ce) && ce.Code == "not_found" {
		s.markMissing(id)
		return cached{}, false, nil
	}
	if err != nil {
		return cached{}, false, err
	}
	base, err := s.loadBase(ctx, id)
	if errors.Is(err, blob.ErrNotFound) {
		s.markMissing(id)
		return cached{}, false, nil
	}
	if err != nil {
		return cached{}, false, err
	}
	nc := cached{sub: sub, base: base}
	if sub.Kind == store.KindProfile {
	}
	s.rememberCached(nc)
	return nc, true, nil
}
