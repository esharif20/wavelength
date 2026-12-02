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

type Service struct {
	Store    store.Store
	Blob     blob.Store
	Index    *index.Writer
	Concepts *steer.Set
	Embed    Embedder
	Lab      LabSink
	Now      func() time.Time

	mu    sync.Mutex
	cache map[string]cached // sub_id → subscription state for the delivery path

	archMu     sync.Mutex
	arch       map[string]archived
	archLoaded bool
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
	Text      *string            `json:"text"`
	Threshold *float64           `json:"threshold"`
	Weights   map[string]float64 `json:"weights"`
}

func (s *Service) validate(in Input) error {
	if in.Text != nil {
		if t := strings.TrimSpace(*in.Text); t == "" || len(t) > 2000 {
			return errf("invalid", "text must be 1 to 2000 characters")
		}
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

func (s *Service) entry(sub store.Subscription, base []float64) index.Entry {
	st, _ := s.Concepts.Steer(base, sub.Weights)
	return index.Entry{SubID: sub.ID, Threshold: sub.Threshold, Vec: st}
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
		sub.Threshold = *in.Threshold
	}
	for k, v := range in.Weights {
		sub.Weights[k] = v
	}
	base, uri, err := s.embedBase(ctx, id, sub.Text)
	if err != nil {
		return sub, nil, err
	}
	sub.BaseVectorURI = uri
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
func (s *Service) PatchSubscription(ctx context.Context, sub store.Subscription, in Input) (store.Subscription, error) {
	if err := s.validate(in); err != nil {
		return sub, err
	}
	var base []float64
	var err error
	if in.Text != nil && strings.TrimSpace(*in.Text) != sub.Text {
		sub.Text = strings.TrimSpace(*in.Text)
		base, sub.BaseVectorURI, err = s.embedBase(ctx, sub.ID, sub.Text)
	} else {
		base, err = s.loadBase(ctx, sub.ID)
	}
	if errors.Is(err, blob.ErrNotFound) {
		return sub, errf("not_found", "subscription %s was deleted", sub.ID)
	}
	if err != nil {
		return sub, err
	}
	if in.Threshold != nil {
		sub.Threshold = *in.Threshold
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
	if errors.Is(err, store.ErrNotFound) {
		// Deleted while we patched: take the row back out.
		_, _ = s.Index.Apply(context.WithoutCancel(ctx), index.Change{Deletes: []string{sub.ID}})
		return sub, errf("not_found", "subscription %s was deleted", sub.ID)
	}
	if err != nil {
		return sub, err
	}
	s.remember(sub, base)
	return sub, nil
}

// DeleteSubscription removes the index row, the deliveries and the document.
// Index first, so no new match is routed; document after the deliveries so a
// failed delete can be retried; then deliveries again to catch any written by
// an in-flight event between the two steps.
func (s *Service) DeleteSubscription(ctx context.Context, sub store.Subscription) error {
	s.forget(sub.ID)
	if _, err := s.Index.Apply(ctx, index.Change{Deletes: []string{sub.ID}}); err != nil {
		return err
	}
	if _, err := s.Store.DeleteDeliveries(ctx, sub.ID); err != nil {
		return err
	}
	s.markMissing(sub.ID)
	if err := s.Store.DeleteSubscription(ctx, sub.ID); err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}
	if _, err := s.Store.DeleteDeliveries(ctx, sub.ID); err != nil {
		return err
	}
	return s.Blob.Delete(ctx, baseKey(sub.ID))
}

// --- delivery path cache. The api runs as one Cloud Run instance; the TTL
// bounds staleness if it ever runs as more.

func (s *Service) remember(sub store.Subscription, base []float64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cache == nil {
		s.cache = map[string]cached{}
	}
	s.cache[sub.ID] = cached{sub: sub, base: base, until: s.now().Add(cacheTTL)}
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
	if IsSynthetic(id) {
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
	s.remember(sub, base)
	return cached{sub: sub, base: base}, true, nil
}
