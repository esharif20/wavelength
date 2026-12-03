package jobclass

import (
	"strings"
	"time"
)

// RecentDays is how recent a posting must be, by its own posted date, to be
// shown by default in the inbox, the fill and search (JR-41, JR-44).
const RecentDays = 30

// Posted parses a posting's published_at. A missing, unparseable or absurd
// date (before 2000, or more than a day ahead of now) is unknown: boards
// send zero dates, and one showed as "739952 days ago".
func Posted(s string, now time.Time) (time.Time, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, false
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05", "2006-01-02"} {
		if t, err := time.Parse(layout, s); err == nil {
			if t.Year() < 2000 || t.After(now.Add(24*time.Hour)) {
				return time.Time{}, false
			}
			return t.UTC(), true
		}
	}
	return time.Time{}, false
}

// Recency of a posting: dated within the window, too old, or unknown.
const (
	PostedRecent  = "recent"
	PostedOld     = "old"
	PostedUnknown = "unknown"
)

// Recency places a posting against a window of days counted back from now.
func Recency(published string, now time.Time, days int) string {
	return RecencyWithin(published, now, time.Duration(days)*24*time.Hour)
}

// RecencyWithin is Recency for any window length (the inbox has a 24 h one).
func RecencyWithin(published string, now time.Time, win time.Duration) string {
	t, ok := Posted(published, now)
	switch {
	case !ok:
		return PostedUnknown
	case now.Sub(t) > win:
		return PostedOld
	}
	return PostedRecent
}
