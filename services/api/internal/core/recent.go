package core

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log/slog"
	"sort"
	"strings"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/index"
	"github.com/esharif20/wavelength/services/api/internal/store"
	"github.com/esharif20/wavelength/services/api/internal/vec"
)

// Recent searches (JR-66): every search the owner runs is remembered as a
// job subscription in the normal match path, so the matchers deliver new
// jobs that fit it as they arrive. Notifications only ever fire for the
// profile subscription, so these stay silent; GET /search/{id}/new lists
// what arrived since the owner last looked. "Watch this" subscriptions are
// separate and never expire.
const (
	MaxRecentSearches = 5
	RecentSearchTTL   = 7 * 24 * time.Hour
)

// RecentSearchID is the subscription id of uid's search for text: one per
// owner and normalised text, so a repeat refreshes rather than adds.
func RecentSearchID(uid, text string) string {
	h := sha256.Sum256([]byte(uid + "\n" + strings.ToLower(strings.Join(strings.Fields(text), " "))))
	return "rs-" + hex.EncodeToString(h[:8])
}

// RememberSearch makes or refreshes uid's recent search for text, steered
// like the search (weights over the profile's concepts and own spokes)
// from base, the query's vector. It keeps at most MaxRecentSearches and
// drops expired ones.
func (s *Service) RememberSearch(ctx context.Context, uid, text string, weights map[string]float64, base []float64) (string, error) {
	text = strings.TrimSpace(text)
	if text == "" || len(base) != vec.Dim {
		return "", errf("invalid", "a search needs text and a vector")
	}
	defer s.lockUser(uid)()
	_, psub, err := s.ProfileSub(ctx, uid)
	if err != nil {
		return "", err
	}
	id := RecentSearchID(uid, text)
	now := s.now().UTC()
	exp := now.Add(RecentSearchTTL)
	if old, err := s.Store.GetSubscription(ctx, id); err == nil {
		old.ExpiresAt, old.UpdatedAt = &exp, now
		if err := s.Store.UpdateSubscription(ctx, old); err != nil {
			return "", err
		}
		return id, s.pruneRecent(ctx, uid, now)
	} else if !errors.Is(err, store.ErrNotFound) {
		return "", err
	}
	sub := store.Subscription{ID: id, OwnerUID: uid, Text: text, Threshold: DefaultThreshold, Weights: map[string]float64{},
		CreatedAt: now, UpdatedAt: now, Kind: store.KindSearch, Recent: true, ExpiresAt: &exp, LastSeenAt: &now,
		Spokes: psub.Spokes}
	if psub.Rules != nil {
		r := *psub.Rules
		sub.Rules = &r
	}
	set := s.ConceptsFor(sub)
	if set != nil {
		w, _ := set.Known(weights)
		for k, x := range w {
			sub.Weights[k] = x
		}
	}
	if err := s.Blob.Put(ctx, baseKey(id), vec.EncodeF32(base)); err != nil {
		return "", err
	}
	sub.BaseVectorURI = s.Blob.URI(baseKey(id))
	s.calibrate(ctx, &sub, base)
	v, err := s.Index.Apply(ctx, index.Change{Upserts: []index.Entry{s.entry(sub, base)}})
	if err != nil {
		return "", err
	}
	sub.IndexVersion = v
	if err := s.Store.CreateSubscription(ctx, sub); err != nil {
		_, _ = s.Index.Apply(context.WithoutCancel(ctx), index.Change{Deletes: []string{id}})
		return "", err
	}
	s.remember(sub, base)
	return id, s.pruneRecent(ctx, uid, now)
}

// pruneRecent deletes uid's expired recent searches and all but the
// newest MaxRecentSearches.
func (s *Service) pruneRecent(ctx context.Context, uid string, now time.Time) error {
	subs, err := s.Store.ListSubscriptions(ctx, uid)
	if err != nil {
		return err
	}
	var keep []store.Subscription
	for _, sub := range subs {
		if !sub.Recent {
			continue
		}
		if sub.ExpiresAt != nil && now.After(*sub.ExpiresAt) {
			if err := s.DeleteSubscription(ctx, sub.ID, uid); err != nil {
				return err
			}
			continue
		}
		keep = append(keep, sub)
	}
	sort.Slice(keep, func(i, k int) bool { return keep[i].UpdatedAt.After(keep[k].UpdatedAt) })
	for _, sub := range keep[min(len(keep), MaxRecentSearches):] {
		if err := s.DeleteSubscription(ctx, sub.ID, uid); err != nil {
			return err
		}
	}
	return nil
}

// NewJob is one job that arrived for a recent search.
type NewJob struct {
	EventID     string  `json:"event_id"`
	Title       string  `json:"title"`
	Company     string  `json:"company"`
	URL         string  `json:"url"`
	PublishedAt string  `json:"published_at"`
	Score       float64 `json:"score"`
	DeliveredAt string  `json:"delivered_at"`
}

// SearchNew is GET /search/{id}/new.
type SearchNew struct {
	ID    string    `json:"id"`
	Text  string    `json:"text"`
	Since time.Time `json:"since"`
	Jobs  []NewJob  `json:"jobs"`
}

// NewForSearch lists the jobs delivered to uid's search id since the
// owner last looked, best first, and marks them seen.
func (s *Service) NewForSearch(ctx context.Context, uid, id string) (SearchNew, error) {
	sub, err := s.Store.GetSubscription(ctx, id)
	if errors.Is(err, store.ErrNotFound) || err == nil && (sub.OwnerUID != uid || sub.Kind != store.KindSearch) {
		return SearchNew{}, errf("not_found", "no such search")
	}
	if err != nil {
		return SearchNew{}, err
	}
	now := s.now().UTC()
	since := sub.CreatedAt
	if sub.LastSeenAt != nil {
		since = *sub.LastSeenAt
	}
	ds, err := s.Store.ListDeliveriesSince(ctx, id, since.Format(time.RFC3339Nano))
	if err != nil {
		return SearchNew{}, err
	}
	out := SearchNew{ID: id, Text: sub.Text, Since: since, Jobs: []NewJob{}}
	for _, d := range ds {
		if d.ClosedAt != nil || d.Hops.Delivered <= since.Format(time.RFC3339Nano) {
			continue
		}
		out.Jobs = append(out.Jobs, NewJob{EventID: d.EventID, Title: d.Event.Title, Company: d.Event.Company, URL: d.Event.URL,
			PublishedAt: d.Event.PublishedAt, Score: d.Score, DeliveredAt: d.Hops.Delivered})
	}
	sort.SliceStable(out.Jobs, func(i, k int) bool { return out.Jobs[i].Score > out.Jobs[k].Score })
	sub.LastSeenAt = &now
	if err := s.Store.UpdateSubscription(ctx, sub); err != nil {
		slog.WarnContext(ctx, "search new: mark seen", "err", err)
	}
	return out, nil
}
