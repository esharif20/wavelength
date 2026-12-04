package search

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/blob"
)

// EstimatesKey is the pay estimates file the payest batch writes
// (services/ingest/payest): {estimates: {event_id: pay with layer
// "estimated"}}.
const EstimatesKey = "jobs/pay_estimates.json.gz"

// EstimatesTTL is how long a loaded estimates file is used before its
// generation is checked again; the batch rewrites it once a day.
const EstimatesTTL = 10 * time.Minute

type estimatesFile struct {
	Estimates map[string]*Pay `json:"estimates"`
}

// estimatesFor returns the current estimates by event id, reloading the
// file at most once per EstimatesTTL. A missing or unreadable file means
// no estimates, never a failed search.
func (a *Archive) estimatesFor(ctx context.Context) map[string]*Pay {
	a.estMu.Lock()
	defer a.estMu.Unlock()
	now := a.Now()
	if a.estLoaded && now.Sub(a.estAt) < EstimatesTTL {
		return a.est
	}
	a.estAt, a.estLoaded = now, true
	b, gen, err := a.Blob.Get(ctx, EstimatesKey)
	if errors.Is(err, blob.ErrNotFound) {
		a.est, a.estGen = nil, 0
		return nil
	}
	if err != nil {
		slog.Warn("pay estimates not read", "err", err)
		return a.est
	}
	if gen != 0 && gen == a.estGen {
		return a.est
	}
	m, err := decodeEstimates(b)
	if err != nil {
		slog.Warn("pay estimates not decoded", "err", err)
		return a.est
	}
	a.est, a.estGen = m, gen
	return m
}

// decodeEstimates reads the file whether the store handed it back
// gzipped or already decompressed (GCS serves gzip-encoded objects
// decompressed unless asked not to).
func decodeEstimates(b []byte) (map[string]*Pay, error) {
	var r io.Reader = bytes.NewReader(b)
	if len(b) > 1 && b[0] == 0x1f && b[1] == 0x8b {
		gz, err := gzip.NewReader(r)
		if err != nil {
			return nil, err
		}
		defer gz.Close()
		r = gz
	}
	var f estimatesFile
	if err := json.NewDecoder(r).Decode(&f); err != nil {
		return nil, err
	}
	for _, p := range f.Estimates {
		if p != nil {
			p.Layer = "estimated" // whatever the file says, it is not stated
		}
	}
	return f.Estimates, nil
}

// withEstimates sets PayEstimate on jobs that state no pay and carry no
// estimate of their own. jobs is the caller's copy.
func withEstimates(jobs []Job, est map[string]*Pay) {
	if len(est) == 0 {
		return
	}
	for i := range jobs {
		if jobs[i].Pay != nil || jobs[i].PayEstimate != nil {
			continue
		}
		if e, ok := est[jobs[i].EventID]; ok && e != nil {
			c := *e
			jobs[i].PayEstimate = &c
		}
	}
}
