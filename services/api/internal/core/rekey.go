package core

import (
	"context"
	"strings"
)

// Rekey decides what a job push means when ingest has re-keyed a posting.
// On 2026-12-03 a parser change gave every Workable job a new event_id: the
// same postings came again as 'opened' under new ids, and their old ids as
// 'closed'. Neither may reach the owner as news:
//   - an 'opened' whose apply URL is a live archived job's is a refresh of
//     that job: it is answered under the live job's id as 'refreshed' (card
//     fields only, no delivery, push or alert);
//   - a 'closed' whose posting is still open in ingest under another id
//     (same URL) is dropped, so no delivery or application is closed.
//
// It returns the id and lifecycle to use, and drop when the push must be
// acked and ignored.
func (s *Service) Rekey(ctx context.Context, eventID, lifecycle, url string) (string, string, bool, error) {
	switch lifecycle {
	case "opened":
		if s.LiveByURL == nil {
			return eventID, lifecycle, false, nil
		}
		twin, ok, err := s.LiveByURL(ctx, url)
		if err != nil || !ok {
			return eventID, lifecycle, false, err
		}
		return twin, LifecycleRefreshed, false, nil
	case "closed":
		open, err := s.Store.OpenTwinByURL(ctx, strings.TrimSpace(url), eventID)
		return eventID, lifecycle, open, err
	}
	return eventID, lifecycle, false, nil
}
