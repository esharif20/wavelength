// Package store is the Firestore adapter for the Job Radar poll: companies,
// per-source poll state (ingest_sources) and the events docs that lifecycle
// compares against.
package store

import (
	"context"
	"slices"
	"sort"
	"sync"
	"time"

	"cloud.google.com/go/firestore"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/esharif20/wavelength/services/ingest/internal/discover"
	"github.com/esharif20/wavelength/services/ingest/internal/jobs"
	"github.com/esharif20/wavelength/services/ingest/internal/pipeline"
	"github.com/esharif20/wavelength/services/ingest/internal/radar"
	"github.com/esharif20/wavelength/services/ingest/internal/signals"
)

// Firestore implements radar.Store and signals.Store.
type Firestore struct {
	C *firestore.Client
	// CompaniesTTL is how long the full company list is reused between
	// ticks; it saves a collection read every 15 min. New watches do not
	// wait for it: each call also reads companies whose watched_at moved
	// past the last one seen, which costs one read when none did.
	CompaniesTTL time.Duration

	mu        sync.Mutex
	companies map[string]companyDoc
	loadedAt  time.Time
	watchMark time.Time
}

type companyDoc struct {
	Name string `firestore:"name"`
	ATS  struct {
		Type string `firestore:"type"`
		Slug string `firestore:"slug"`
	} `firestore:"ats"`
	Sponsor   *bool     `firestore:"sponsor"`
	Tags      []string  `firestore:"tags"`
	WatchedBy []string  `firestore:"watched_by"`
	WatchedAt time.Time `firestore:"watched_at"`
	// Handles for the signal sources (JR-22); empty skips that source.
	Website   string `firestore:"website"`
	Domain    string `firestore:"domain"` // the seed's; used when website is unset
	CHNumber  string `firestore:"companies_house_number"`
	GitHubOrg string `firestore:"github_org"`
}

// loadCompanies refreshes the cached company docs. Callers hold f.mu.
func (f *Firestore) loadCompanies(ctx context.Context) error {
	col := f.C.Collection("companies")
	if f.companies == nil || time.Since(f.loadedAt) >= f.CompaniesTTL {
		docs, err := col.Documents(ctx).GetAll()
		if err != nil {
			return err
		}
		m := make(map[string]companyDoc, len(docs))
		for _, d := range docs {
			var c companyDoc
			if err := d.DataTo(&c); err != nil {
				continue
			}
			m[d.Ref.ID] = c
			if c.WatchedAt.After(f.watchMark) {
				f.watchMark = c.WatchedAt
			}
		}
		f.companies, f.loadedAt = m, time.Now()
		return nil
	}
	docs, err := col.Where("watched_at", ">", f.watchMark).Documents(ctx).GetAll()
	if err != nil {
		return err
	}
	for _, d := range docs {
		var c companyDoc
		if err := d.DataTo(&c); err != nil {
			continue
		}
		f.companies[d.Ref.ID] = c
		if c.WatchedAt.After(f.watchMark) {
			f.watchMark = c.WatchedAt
		}
	}
	return nil
}

// pollable are the ATS kinds polled per company. Workday was left out on 2026-12-04: all six seeded tenants answered
// 429 on the list POST from GCP and their hourly retries crowded every tick. It is back with a polite backoff: a 429
// is not asked again for a day, then two, up to a week (radar.rateLimitedAfter), so a tenant that never opens costs one
// call a day. Nothing here changes how we identify ourselves or where from. Workable boards: the Workable feed covers them.
var pollable = map[string]bool{"greenhouse": true, "lever": true, "ashby": true, "jsonld": true, "oracle": true, "amazon": true, "workday": true}

// PollableCompanies are companies with an ATS board that someone watches
// or that the seed tagged as tech.
func (f *Firestore) PollableCompanies(ctx context.Context) ([]radar.CompanyRow, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.loadCompanies(ctx); err != nil {
		return nil, err
	}
	out := []radar.CompanyRow{}
	for id, c := range f.companies {
		if !pollable[c.ATS.Type] {
			continue
		}
		if len(c.WatchedBy) == 0 && !slices.Contains(c.Tags, "tech") {
			continue
		}
		out = append(out, radar.CompanyRow{ID: id, Name: c.Name, ATSType: c.ATS.Type, ATSSlug: c.ATS.Slug, Sponsor: c.Sponsor,
			Fast: len(c.WatchedBy) > 0 || slices.Contains(c.Tags, discover.LearnedTag)})
	}
	sort.Slice(out, func(i, k int) bool { return out[i].ID < out[k].ID })
	return out, nil
}

// Watched are the companies someone watches, with their signal handles.
func (f *Firestore) Watched(ctx context.Context) ([]signals.Watched, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.loadCompanies(ctx); err != nil {
		return nil, err
	}
	var out []signals.Watched
	for id, c := range f.companies {
		if len(c.WatchedBy) == 0 {
			continue
		}
		site := c.Website
		if site == "" {
			site = c.Domain
		}
		out = append(out, signals.Watched{Company: jobs.Company{ID: id, Name: c.Name}, Website: site,
			CHNumber: c.CHNumber, GitHubOrg: c.GitHubOrg})
	}
	sort.Slice(out, func(i, k int) bool { return out[i].Company.ID < out[k].Company.ID })
	return out, nil
}

// Windows keeps each company's signal window in company_signals/{id}.
type Windows struct{ C *firestore.Client }

func (w Windows) Update(ctx context.Context, id string, fn func(signals.State) (signals.State, error)) error {
	ref := w.C.Collection("company_signals").Doc(id)
	return w.C.RunTransaction(ctx, func(ctx context.Context, tx *firestore.Transaction) error {
		var st signals.State
		snap, err := tx.Get(ref)
		switch {
		case status.Code(err) == codes.NotFound:
		case err != nil:
			return err
		default:
			if err := snap.DataTo(&st); err != nil {
				return err
			}
		}
		next, err := fn(st)
		if err != nil {
			return err
		}
		return tx.Set(ref, next)
	})
}

// Source ids contain ':' which Firestore allows in doc ids; '/' never appears.
func (f *Firestore) SourceStates(ctx context.Context, ids []string) (map[string]radar.SourceState, error) {
	refs := make([]*firestore.DocumentRef, len(ids))
	for i, id := range ids {
		refs[i] = f.C.Collection("ingest_sources").Doc(id)
	}
	snaps, err := f.C.GetAll(ctx, refs)
	if err != nil {
		return nil, err
	}
	out := map[string]radar.SourceState{}
	for i, s := range snaps {
		if !s.Exists() {
			continue
		}
		var st radar.SourceState
		if err := s.DataTo(&st); err == nil {
			out[ids[i]] = st
		}
	}
	return out, nil
}

func (f *Firestore) PutSourceState(ctx context.Context, id string, s radar.SourceState) error {
	_, err := f.C.Collection("ingest_sources").Doc(id).Set(ctx, s)
	return err
}

// Events is the pipeline.Store over events/{event_id}. Put merges only
// ingest's fields so the api's summary, vector_uri and expires_at survive.
type Events struct{ C *firestore.Client }

func (e Events) col() *firestore.CollectionRef { return e.C.Collection("events") }

func storedDocs(snaps []*firestore.DocumentSnapshot) []pipeline.Stored {
	var out []pipeline.Stored
	for _, s := range snaps {
		if s == nil || !s.Exists() {
			continue
		}
		var st pipeline.Stored
		if err := s.DataTo(&st); err != nil {
			continue
		}
		st.EventID = s.Ref.ID
		out = append(out, st)
	}
	return out
}

func (e Events) InScope(ctx context.Context, scope string) ([]pipeline.Stored, error) {
	snaps, err := e.col().Where("ingest_scope", "==", scope).Documents(ctx).GetAll()
	if err != nil {
		return nil, err
	}
	return storedDocs(snaps), nil
}

func (e Events) Get(ctx context.Context, ids []string) (map[string]pipeline.Stored, error) {
	out := map[string]pipeline.Stored{}
	// GetAll takes at most 100 refs per call in practice; chunk to stay safe.
	for i := 0; i < len(ids); i += 100 {
		end := min(i+100, len(ids))
		refs := make([]*firestore.DocumentRef, 0, end-i)
		for _, id := range ids[i:end] {
			refs = append(refs, e.col().Doc(id))
		}
		snaps, err := e.C.GetAll(ctx, refs)
		if err != nil {
			return nil, err
		}
		for _, s := range storedDocs(snaps) {
			out[s.EventID] = s
		}
	}
	return out, nil
}

func (e Events) SharingBand(ctx context.Context, bands []string) ([]pipeline.Stored, error) {
	snaps, err := e.col().Where("simhash_bands", "array-contains-any", bands).Documents(ctx).GetAll()
	if err != nil {
		return nil, err
	}
	return storedDocs(snaps), nil
}

func (e Events) Put(ctx context.Context, s pipeline.Stored) error {
	_, err := e.col().Doc(s.EventID).Set(ctx, eventDoc(s), firestore.MergeAll)
	return err
}

// eventDoc is every ingest field of s. It must name each Stored field: on
// 2026-12-04 location, loc_v and stated_v were missing, so every stored doc
// read back at version 0, cardFixed held, and each poll republished every
// open job as "refreshed" (11,956 of the day's 12,056 archived events),
// all of them embedded again.
func eventDoc(s pipeline.Stored) map[string]any {
	doc := map[string]any{
		"kind": s.Kind, "source": s.Source, "source_id": s.SourceID, "url": s.URL, "title": s.Title,
		"published_at": s.PublishedAt, "content_hash": s.ContentHash, "canonical_key": s.CanonicalKey,
		"lifecycle": s.Lifecycle, "ingest_scope": s.Scope, "simhash": s.SimHash, "simhash_bands": s.Bands,
		"company": map[string]any{"id": s.Company.ID, "name": s.Company.Name},
		"remote":  s.Remote, "seniority": s.Seniority, "field": s.Field, "ingest_at": s.IngestAt,
		"location": s.Location, "loc_v": s.LocVersion, "stated_v": s.StatedVersion, "level_v": s.LevelVersion, "missed": s.Missed,
	}
	if !s.FirstSeen.IsZero() {
		doc["first_seen"] = s.FirstSeen
	}
	return doc
}

// TickLease lets one tick run at a time across ingest instances. The lease
// is ingest_runtime/tick; it lapses at until, so a crashed instance cannot
// hold it past one tick's time limit.
type TickLease struct{ C *firestore.Client }

type leaseDoc struct {
	Holder string    `firestore:"holder"`
	Until  time.Time `firestore:"until"`
}

func (l TickLease) ref() *firestore.DocumentRef { return l.C.Collection("ingest_runtime").Doc("tick") }

// Acquire takes the lease for holder until now+ttl unless someone else
// holds a live one.
func (l TickLease) Acquire(ctx context.Context, holder string, ttl time.Duration) (bool, error) {
	got := false
	err := l.C.RunTransaction(ctx, func(ctx context.Context, tx *firestore.Transaction) error {
		got = false
		var d leaseDoc
		snap, err := tx.Get(l.ref())
		switch {
		case status.Code(err) == codes.NotFound:
		case err != nil:
			return err
		default:
			if err := snap.DataTo(&d); err != nil {
				return err
			}
		}
		now := time.Now()
		if d.Holder != "" && d.Holder != holder && now.Before(d.Until) {
			return nil
		}
		got = true
		return tx.Set(l.ref(), leaseDoc{Holder: holder, Until: now.Add(ttl)})
	})
	return got, err
}

// Release ends holder's lease; a lease someone else took is left alone.
func (l TickLease) Release(ctx context.Context, holder string) error {
	return l.C.RunTransaction(ctx, func(ctx context.Context, tx *firestore.Transaction) error {
		snap, err := tx.Get(l.ref())
		if err != nil {
			if status.Code(err) == codes.NotFound {
				return nil
			}
			return err
		}
		var d leaseDoc
		if err := snap.DataTo(&d); err != nil || d.Holder != holder {
			return err
		}
		return tx.Delete(l.ref())
	})
}
