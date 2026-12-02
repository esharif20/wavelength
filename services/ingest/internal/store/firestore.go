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
