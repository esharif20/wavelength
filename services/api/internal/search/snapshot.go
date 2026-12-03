package search

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/blob"
)

// The snapshot is the merged RecentDays scan in one object, written by the
// jobs-packer after each pack (every 15 minutes). A cold api instance
// (min-instances 0) answers its first reads from it instead of listing and
// reading every day: that scan took 10-25 s on Cloud Run and up to 100 s
// under contention (2026-12-03 logs). The scan still runs, in the
// background, and replaces the snapshot's answer when it lands.
//
// The URL index (twin.go) and the packer itself never use a snapshot: a
// stale "no twin" would deliver a re-keyed posting as a new job, and a
// packer copying a loaded snapshot forward would never refresh it.
const snapshotName = archivePrefix + "snapshot.json.gz"

// SnapshotMaxAge is the oldest snapshot a cold instance serves. The packer
// writes one every 15 minutes; an older one means it has stopped, and a
// scan is better than an answer hours old.
const SnapshotMaxAge = 6 * time.Hour

// snapshotLoadTimeout bounds the one load per process: past it the read
// scans as before.
const snapshotLoadTimeout = 20 * time.Second

type snapshotFile struct {
	At   time.Time `json:"at"`
	Days int       `json:"days"`
	Jobs []packJob `json:"jobs"`
}

type snapshotState struct {
	at   time.Time
	days int
	jobs []Job
}

// WriteSnapshot writes the snapshot from a real RecentDays scan and returns
// how many jobs it holds.
func (a *Archive) WriteSnapshot(ctx context.Context) (n int, err error) {
	jobs, err := a.recentJobs(ctx, RecentDays, true)
	if err != nil {
		return 0, err
	}
	ow := a.createObject(ctx, snapshotName)
	defer func() {
		if err != nil {
			ow.abort()
		}
	}()
	// Fastest level: the vectors (most of the bytes) barely compress, and
	// the packer has one CPU.
	zw, _ := gzip.NewWriterLevel(ow, gzip.BestSpeed)
	at, _ := json.Marshal(a.Now().UTC())
	if _, err = fmt.Fprintf(zw, `{"at":%s,"days":%d,"jobs":[`, at, RecentDays); err != nil {
		return 0, err
	}
	enc := json.NewEncoder(zw)
	for i, j := range jobs {
		if i > 0 {
			if _, err = zw.Write([]byte{','}); err != nil {
				return 0, err
			}
		}
		v := j.Vector
		j.Vector = nil
		if err = enc.Encode(packJob{Job: j, V: encodeVec(v)}); err != nil {
			return 0, err
		}
	}
	if _, err = zw.Write([]byte("]}")); err != nil {
		return 0, err
	}
	if err = zw.Close(); err != nil {
		return 0, err
	}
	return len(jobs), ow.commit()
}

// loadSnapshot reads the snapshot once per process. Callers arriving while
// it loads wait for it (about a second for 22k jobs); a missing or
// unreadable snapshot is remembered as absent and costs nothing again.
func (a *Archive) loadSnapshot(ctx context.Context) {
	a.snapMu.Lock()
	defer a.snapMu.Unlock()
	if a.snapTried {
		return
	}
	a.snapTried = true
	start := time.Now()
	lctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), snapshotLoadTimeout)
	defer cancel()
	s, err := a.readSnapshot(lctx)
	if err != nil {
		if !errors.Is(err, blob.ErrNotFound) {
			slog.WarnContext(ctx, "archive snapshot unreadable, scanning", "err", err)
		}
		return
	}
	a.mu.Lock()
	a.snap = s
	a.mu.Unlock()
	slog.InfoContext(ctx, "archive snapshot loaded", "jobs", len(s.jobs), "age_s", int(a.Now().Sub(s.at).Seconds()), "ms", time.Since(start).Milliseconds())
}

func (a *Archive) readSnapshot(ctx context.Context) (*snapshotState, error) {
	r, err := a.openObject(ctx, snapshotName)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	zr, err := gzip.NewReader(r)
	if err != nil {
		return nil, err
	}
	var f snapshotFile
	if err := json.NewDecoder(zr).Decode(&f); err != nil {
		return nil, err
	}
	if f.Days < 1 {
		return nil, errors.New("snapshot without a window")
	}
	jobs := make([]Job, len(f.Jobs))
	for i, pj := range f.Jobs {
		v, err := decodeVec(pj.V)
		if err != nil {
			return nil, err
		}
		jobs[i] = pj.Job
		jobs[i].Vector = v
	}
	return &snapshotState{at: f.At, days: f.Days, jobs: jobs}, nil
}

// fromSnapshot is the snapshot's answer for days at now, cut to the arrival
// days a scan of that window reads; false when there is none to serve.
// a.mu is held.
func (a *Archive) fromSnapshot(days int, now time.Time) (recentResult, bool) {
	s := a.snap
	if s == nil || days > s.days || now.Sub(s.at) > SnapshotMaxAge {
		return recentResult{}, false
	}
	today := now.UTC().Format("2006-01-02")
	first := now.UTC().AddDate(0, 0, -(days - 1)).Format("2006-01-02")
	jobs := make([]Job, 0, len(s.jobs))
	for _, j := range s.jobs {
		if j.ArrivedAt.UTC().Format("2006-01-02") >= first {
			jobs = append(jobs, j)
		}
	}
	return recentResult{at: s.at, day: today, jobs: jobs}, true
}
