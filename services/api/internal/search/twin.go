package search

import (
	"errors"
	"log/slog"

	"github.com/esharif20/wavelength/libs/go/posting"

	"context"
)

// TwinDays is how far back a live twin is looked for: the archive window
// the owner's pages read.
const TwinDays = 30

// NormURL is the form two events' apply URLs are compared in: trimmed (the
// Workable feed padded its fields), scheme and host lower-cased, no
// trailing slash or fragment. The query is kept: on some boards it names
// the job (gh_jid=...).
func NormURL(raw string) string { return posting.URL(raw) }

// LiveByURL returns the event id of the open job in the last TwinDays whose
// apply URL is rawURL's (NormURL), if any. A posting re-keyed by ingest
// (2026-12-03: every Workable job got a new event_id) arrives as 'opened'
// under a new id with its live twin's URL; the push paths treat it as a
// refresh of the twin instead of a new job.
//
// The index is built once from Recent and then kept by Put, so a burst of
// pushes never rescans.
func (a *Archive) LiveByURL(ctx context.Context, rawURL string) (string, bool, error) {
	return a.LiveTwin(ctx, rawURL, "")
}

// LiveTwin is LiveByURL for another job than exceptID: the latest opened
// id of the URL, or any other open one when the latest is exceptID.
func (a *Archive) LiveTwin(ctx context.Context, rawURL, exceptID string) (string, bool, error) {
	u := NormURL(rawURL)
	if u == "" {
		return "", false, nil
	}
	if err := a.loadURLs(ctx); err != nil {
		return "", false, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	e := a.urls[u]
	if e == nil {
		return "", false, nil
	}
	if e.latest != "" && e.latest != exceptID {
		return e.latest, true, nil
	}
	for id := range e.open {
		if id != exceptID {
			return id, true, nil
		}
	}
	return "", false, nil
}

// OpenTwin reports an open job in the index with rawURL's apply URL
// (NormURL, so padding on either side does not matter) other than
// exceptID: core.Rekey's check that a 'closed' is a re-keyed duplicate's.
func (a *Archive) OpenTwin(ctx context.Context, rawURL, exceptID string) (bool, error) {
	u := NormURL(rawURL)
	if u == "" {
		return false, nil
	}
	if err := a.loadURLs(ctx); err != nil {
		return false, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if e := a.urls[u]; e != nil {
		for id := range e.open {
			if id != exceptID {
				return true, nil
			}
		}
	}
	return false, nil
}

// urlEntry is one apply URL's open jobs: all of them (a re-keyed posting
// has two ids, 2026-12-03) and the latest opened, which LiveByURL names.
type urlEntry struct {
	latest string
	open   map[string]bool
}

// ErrNotWarm is a twin lookup before the URL index is built. The push
// handlers answer it with a 503 so Pub/Sub redelivers: "cannot tell" must
// never count as "no twin" (on 2026-12-03 a new id with no known twin was
// delivered as a new job).
var ErrNotWarm = errors.New("search: url index not built yet")

// loadURLs returns nil once the index is built. Until then it starts one
// background build and returns ErrNotWarm rather than holding a push
// request through a cold scan.
func (a *Archive) loadURLs(ctx context.Context) error {
	a.mu.Lock()
	ready, building := a.urls != nil, a.urlsBuilding
	if !ready && !building {
		a.urlsBuilding = true
	}
	a.mu.Unlock()
	if ready {
		return nil
	}
	if !building {
		go func() {
			if err := a.buildURLs(context.WithoutCancel(ctx)); err != nil {
				slog.WarnContext(ctx, "url index build", "err", err)
			}
		}()
	}
	return ErrNotWarm
}

// WarmURLs builds the URL index now (the api's start-up; tests).
func (a *Archive) WarmURLs(ctx context.Context) error {
	a.mu.Lock()
	ready := a.urls != nil
	a.mu.Unlock()
	if ready {
		return nil
	}
	return a.buildURLs(ctx)
}

func (a *Archive) buildURLs(ctx context.Context) error {
	// Never the snapshot: a twin archived after it would read as "no twin".
	jobs, err := a.recentJobs(ctx, TwinDays, true)
	if err != nil {
		a.mu.Lock()
		a.urlsBuilding = false // the next lookup tries again
		a.mu.Unlock()
		return err
	}
	idx := make(map[string]*urlEntry, len(jobs))
	// Recent is newest first: walk oldest first so the newest live job wins.
	for i := len(jobs) - 1; i >= 0; i-- {
		noteURL(idx, jobs[i])
	}
	a.mu.Lock()
	if a.urls == nil {
		a.urls = idx
	}
	a.urlsBuilding = false
	a.mu.Unlock()
	return nil
}

// noteURL records j's latest state in the URL index. Callers hold a.mu or
// own idx.
func noteURL(idx map[string]*urlEntry, j Job) {
	u := NormURL(j.URL)
	if u == "" {
		return
	}
	e := idx[u]
	switch j.Lifecycle {
	case "closed":
		if e == nil {
			return
		}
		delete(e.open, j.EventID)
		if e.latest == j.EventID {
			e.latest = ""
			for id := range e.open {
				e.latest = id // any other open id stays live
				break
			}
		}
		if len(e.open) == 0 {
			delete(idx, u)
		}
	case lifecycleRefreshed:
		// A refresh changes no identity.
	default:
		if e == nil {
			e = &urlEntry{open: map[string]bool{}}
			idx[u] = e
		}
		e.open[j.EventID], e.latest = true, j.EventID
	}
}
