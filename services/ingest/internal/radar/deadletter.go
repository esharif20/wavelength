package radar

import (
	"context"
	"time"

	"github.com/esharif20/wavelength/services/ingest/internal/jobs"
	"github.com/esharif20/wavelength/services/ingest/internal/sources"
)

// DeadLetter is an ingest.dlq message: one source whose fetch or parse
// failed. A replay polls the source again (POST /dlq/replay).
type DeadLetter struct {
	SourceID string    `json:"source_id"`
	Kind     string    `json:"kind"`
	Slug     string    `json:"slug"`
	Error    string    `json:"error"`
	Fails    int       `json:"fails"`
	At       time.Time `json:"at"`
}

// RawStore keeps a poll's parsed postings so a parser or pay rule change
// can be replayed over them without fetching the boards again (backfill).
type RawStore interface {
	PutRaw(ctx context.Context, sourceID string, at time.Time, ps []jobs.Posting) (uri string, err error)
}

// Repoll polls one source now by id, as a tick would, breaker included:
// the DLQ replay. A source that is no longer pollable is not an error.
func (t *Ticker) Repoll(ctx context.Context, sourceID string) (Polled, error) {
	all, sponsors, fast, err := t.sources(ctx)
	if err != nil {
		return Polled{}, err
	}
	for _, s := range all {
		if s.ID != sourceID {
			continue
		}
		states, err := t.Store.SourceStates(ctx, []string{s.ID})
		if err != nil {
			return Polled{}, err
		}
		st, out := t.poll(ctx, due{src: s, state: states[s.ID], sponsor: sponsors[s.ID]}, fast[s.ID])
		if err := t.Store.PutSourceState(context.WithoutCancel(ctx), s.ID, st); err != nil {
			return Polled{}, err
		}
		return Polled{Roles: out.roles, Published: out.published, Outcome: st.Outcome}, out.err
	}
	return Polled{Outcome: "not_polled"}, nil
}

// Backfill republishes stored raw postings of one source through the
// pipeline. It is never a complete listing, so it closes nothing, and
// jobs whose content_hash is unchanged publish nothing.
func (t *Ticker) Backfill(ctx context.Context, sourceID string, ps []jobs.Posting) (int, error) {
	all, sponsors, _, err := t.sources(ctx)
	if err != nil {
		return 0, err
	}
	for _, s := range all {
		if s.ID == sourceID {
			return t.Pipeline.Process(ctx, s, sources.Result{Postings: ps}, sponsors[s.ID])
		}
	}
	return 0, nil
}
