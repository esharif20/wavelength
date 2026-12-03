package search

import (
	"regexp"
	"strings"
	"time"
)

// RecentDays is how recent a posting must be, by its own posted date, to be
// shown by default (JR-41, JR-44).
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

// Recency of a posting: dated within days, too old, or unknown.
const (
	PostedRecent  = "recent"
	PostedOld     = "old"
	PostedUnknown = "unknown"
)

func Recency(published string, now time.Time, days int) string {
	t, ok := Posted(published, now)
	switch {
	case !ok:
		return PostedUnknown
	case now.Sub(t) > time.Duration(days)*24*time.Hour:
		return PostedOld
	}
	return PostedRecent
}

var junkTitle = regexp.MustCompile(`^(full|part)?[ -]?(time|timer)?$|^(full[ -]?time|part[ -]?time|permanent|temporary|temp|contract|contractor|freelance|fixed[ -]term|internship|apprenticeship|remote|hybrid|on[ -]?site|job|jobs|role|position|vacancy|vacancies|opening|careers?|hiring|general application|open application)( (role|position|job|contract))?$`)

// JunkTitle reports a title that names no role: a bare employment type or
// placeholder some boards put in the title field ("Full-time").
func JunkTitle(title string) bool {
	t := strings.ToLower(strings.Join(strings.Fields(title), " "))
	t = strings.Trim(t, " .,:;-–—()[]")
	return len(t) < 3 || junkTitle.MatchString(t)
}
