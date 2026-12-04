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

	"github.com/esharif20/wavelength/libs/go/payest"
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
	At          time.Time       `json:"at"`
	Report      *payest.Report  `json:"report,omitempty"`
	Estimates   map[string]*Pay `json:"estimates"`
	Attribution string          `json:"attribution,omitempty"`
}

// EstimatesEvery is how often the packer re-estimates: the pool of jobs
// stating pay moves little in a few hours, and a run reads every recent
// job's vector.
const EstimatesEvery = 6 * time.Hour

// estimatesAttribution is shown wherever an ASHE estimate is (OGL v3.0).
const estimatesAttribution = "Contains public sector information from the ONS Annual Survey of Hours and Earnings 2025, licensed under the Open Government Licence v3.0."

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
	f, err := decodeEstimates(b)
	if err != nil {
		slog.Warn("pay estimates not decoded", "err", err)
		return a.est
	}
	a.est, a.estGen, a.estFileAt = f.Estimates, gen, f.At
	return f.Estimates
}

// WritePayEstimates re-estimates pay for the recent archive and writes
// EstimatesKey, unless the file is younger than EstimatesEvery (ran is
// false then). The packer calls it after each pack.
func (a *Archive) WritePayEstimates(ctx context.Context) (rep payest.Report, ran bool, err error) {
	a.estimatesFor(ctx)
	a.estMu.Lock()
	fresh := !a.estFileAt.IsZero() && a.Now().Sub(a.estFileAt) < EstimatesEvery
	a.estMu.Unlock()
	if fresh {
		return rep, false, nil
	}
	// A real scan, never the snapshot: a cold snapshot can predate the pay
	// refreshes carry. After a pack the scan is already cached.
	jobs, err := a.recentJobs(ctx, RecentDays, true)
	if err != nil {
		return rep, false, err
	}
	in := make([]payest.Job, 0, len(jobs))
	for _, j := range jobs {
		in = append(in, estimateInput(j))
	}
	est, rep := payest.Run(in)
	f := estimatesFile{At: a.Now().UTC(), Report: &rep, Estimates: make(map[string]*Pay, len(est)), Attribution: estimatesAttribution}
	for id, e := range est {
		lo, hi := e.Min, e.Max
		f.Estimates[id] = &Pay{Min: &lo, Max: &hi, Currency: e.Currency, Period: "year", Layer: "estimated", Source: e.Method, N: e.N, Confidence: e.Confidence}
	}
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	if err := json.NewEncoder(gz).Encode(f); err != nil {
		return rep, false, err
	}
	if err := gz.Close(); err != nil {
		return rep, false, err
	}
	if err := a.Blob.Put(ctx, EstimatesKey, buf.Bytes()); err != nil {
		return rep, false, err
	}
	a.estMu.Lock()
	a.est, a.estFileAt, a.estAt, a.estLoaded, a.estGen = f.Estimates, f.At, a.Now(), true, 0
	a.estMu.Unlock()
	return rep, true, nil
}

func estimateInput(j Job) payest.Job {
	city := ""
	if j.Location != nil {
		city = j.Location.City
	}
	in := payest.Job{ID: j.EventID, Vec: j.Vector, Closed: j.Lifecycle == "closed",
		Group: payest.Group{Field: j.Attrs["field"], Level: j.Attrs["seniority"], Region: payest.Region(j.Attrs["country"], city)}}
	if j.Pay != nil && j.Pay.Layer != "estimated" {
		in.Pay = &payest.Stated{Min: j.Pay.Min, Max: j.Pay.Max, Currency: j.Pay.Currency, Period: j.Pay.Period}
	}
	return in
}

// decodeEstimates reads the file whether the store handed it back
// gzipped or already decompressed (GCS serves gzip-encoded objects
// decompressed unless asked not to).
func decodeEstimates(b []byte) (estimatesFile, error) {
	var r io.Reader = bytes.NewReader(b)
	if len(b) > 1 && b[0] == 0x1f && b[1] == 0x8b {
		gz, err := gzip.NewReader(r)
		if err != nil {
			return estimatesFile{}, err
		}
		defer gz.Close()
		r = gz
	}
	var f estimatesFile
	if err := json.NewDecoder(r).Decode(&f); err != nil {
		return estimatesFile{}, err
	}
	for _, p := range f.Estimates {
		if p != nil {
			p.Layer = "estimated" // whatever the file says, it is not stated
		}
	}
	return f, nil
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
