package search

import (
	"github.com/esharif20/wavelength/libs/go/jobclass"
	"regexp"
	"strings"
	"time"
)

// The posted-date rules live in jobclass so core's inbox applies the same
// ones without importing search.
const (
	RecentDays    = jobclass.RecentDays
	PostedRecent  = jobclass.PostedRecent
	PostedOld     = jobclass.PostedOld
	PostedUnknown = jobclass.PostedUnknown
)

func Posted(s string, now time.Time) (time.Time, bool) { return jobclass.Posted(s, now) }

func Recency(published string, now time.Time, days int) string {
	return jobclass.Recency(published, now, days)
}

var junkTitle = regexp.MustCompile(`^(full|part)?[ -]?(time|timer)?$|^(full[ -]?time|part[ -]?time|permanent|temporary|temp|contract|contractor|freelance|fixed[ -]term|internship|apprenticeship|remote|hybrid|on[ -]?site|job|jobs|role|position|vacancy|vacancies|opening|careers?|hiring|general application|open application)( (role|position|job|contract))?$`)

// JunkTitle reports a title that names no role: a bare employment type or
// placeholder some boards put in the title field ("Full-time").
func JunkTitle(title string) bool {
	t := strings.ToLower(strings.Join(strings.Fields(title), " "))
	t = strings.Trim(t, " .,:;-–—()[]")
	return len(t) < 3 || junkTitle.MatchString(t)
}
