// Package store is the Firestore adapter for the Job Radar poll: companies,
// per-source poll state (ingest_sources) and the events docs that lifecycle
// compares against.
package store

import (
	"context"
	"slices"
	"sync"
	"time"

	"cloud.google.com/go/firestore"

	"github.com/esharif20/wavelength/services/ingest/internal/pipeline"
	"github.com/esharif20/wavelength/services/ingest/internal/radar"
)

// Firestore implements radar.Store.
type Firestore struct {
	C *firestore.Client
	// CompaniesTTL caches the company list between ticks. Companies change
	// when someone watches one, and an hour's delay before the first poll of
	// a new company is fine; it saves a full collection read every 15 min.
	CompaniesTTL time.Duration

	mu        sync.Mutex
	companies []radar.CompanyRow
	loadedAt  time.Time
}

type companyDoc struct {
	Name string `firestore:"name"`
	ATS  struct {
		Type string `firestore:"type"`
		Slug string `firestore:"slug"`
	} `firestore:"ats"`
	Sponsor   *bool    `firestore:"sponsor"`
	Tags      []string `firestore:"tags"`
	WatchedBy []string `firestore:"watched_by"`
}

func (f *Firestore) PollableCompanies(ctx context.Context) ([]radar.CompanyRow, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.companies != nil && time.Since(f.loadedAt) < f.CompaniesTTL {
		return f.companies, nil
	}
	it := f.C.Collection("companies").Where("ats.type", "in", []string{"greenhouse", "lever", "ashby"}).Documents(ctx)
	docs, err := it.GetAll()
	if err != nil {
		return nil, err
	}
	out := []radar.CompanyRow{}
	for _, d := range docs {
		var c companyDoc
		if err := d.DataTo(&c); err != nil {
			continue
		}
		if len(c.WatchedBy) == 0 && !slices.Contains(c.Tags, "tech") {
			continue
		}
		out = append(out, radar.CompanyRow{ID: d.Ref.ID, Name: c.Name, ATSType: c.ATS.Type, ATSSlug: c.ATS.Slug, Sponsor: c.Sponsor})
	}
	f.companies, f.loadedAt = out, time.Now()
	return out, nil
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
	_, err := e.col().Doc(s.EventID).Set(ctx, map[string]any{
		"kind": s.Kind, "source": s.Source, "source_id": s.SourceID, "url": s.URL, "title": s.Title,
		"published_at": s.PublishedAt, "content_hash": s.ContentHash, "canonical_key": s.CanonicalKey,
		"lifecycle": s.Lifecycle, "ingest_scope": s.Scope, "simhash": s.SimHash, "simhash_bands": s.Bands,
		"company": map[string]any{"id": s.Company.ID, "name": s.Company.Name},
		"remote":  s.Remote, "seniority": s.Seniority, "ingest_at": s.IngestAt,
	}, firestore.MergeAll)
	return err
}
