package search

import (
	"context"
	"net/url"
	"strings"
)

// TwinDays is how far back a live twin is looked for: the archive window
// the owner's pages read.
const TwinDays = 30

// NormURL is the form two events' apply URLs are compared in: trimmed (the
// Workable feed padded its fields), scheme and host lower-cased, no
// trailing slash or fragment. The query is kept: on some boards it names
// the job (gh_jid=...).
func NormURL(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" {
		return strings.TrimSuffix(s, "/")
	}
	u.Scheme, u.Host, u.Fragment = strings.ToLower(u.Scheme), strings.ToLower(u.Host), ""
	u.Path = strings.TrimSuffix(u.Path, "/")
	return u.String()
}

// LiveByURL returns the event id of the open job in the last TwinDays whose
// apply URL is rawURL's (NormURL), if any. A posting re-keyed by ingest
// (2026-12-03: every Workable job got a new event_id) arrives as 'opened'
// under a new id with its live twin's URL; the push paths treat it as a
// refresh of the twin instead of a new job.
//
// The index is built once from Recent and then kept by Put, so a burst of
// pushes never rescans.
func (a *Archive) LiveByURL(ctx context.Context, rawURL string) (string, bool, error) {
	u := NormURL(rawURL)
	if u == "" {
		return "", false, nil
	}
	if err := a.loadURLs(ctx); err != nil {
		return "", false, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	id, ok := a.urls[u]
	return id, ok, nil
}

func (a *Archive) loadURLs(ctx context.Context) error {
	a.mu.Lock()
	ready := a.urls != nil
	a.mu.Unlock()
	if ready {
		return nil
	}
	jobs, err := a.Recent(ctx, TwinDays)
	if err != nil {
		return err
	}
	idx := make(map[string]string, len(jobs))
	// Recent is newest first: walk oldest first so the newest live job wins.
	for i := len(jobs) - 1; i >= 0; i-- {
		noteURL(idx, jobs[i])
	}
	a.mu.Lock()
	if a.urls == nil {
		a.urls = idx
	}
	a.mu.Unlock()
	return nil
}

// noteURL records j's latest state in the URL index. Callers hold a.mu or
// own idx.
func noteURL(idx map[string]string, j Job) {
	u := NormURL(j.URL)
	if u == "" {
		return
	}
	switch j.Lifecycle {
	case "closed":
		if idx[u] == j.EventID {
			delete(idx, u)
		}
	case lifecycleRefreshed:
		// A refresh changes no identity.
	default:
		idx[u] = j.EventID
	}
}
