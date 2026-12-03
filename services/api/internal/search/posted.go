package search

import (
	"github.com/esharif20/wavelength/libs/go/jobclass"
	"regexp"
	"strings"
	"sync"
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
	// Memoised: every search judges every archived title, and the regexes
	// were a fifth of a search's time (profile 2026-12-03). Titles repeat
	// and the archive's set is bounded by its window.
	if v, ok := junkMemo.Load(title); ok {
		return v.(bool)
	}
	v := junkTitleUncached(title)
	junkMemo.Store(title, v)
	return v
}

var junkMemo sync.Map

func junkTitleUncached(title string) bool {
	t := strings.ToLower(strings.Join(strings.Fields(title), " "))
	t = strings.Trim(t, " .,:;-–—()[]")
	if len(t) < 3 || junkTitle.MatchString(t) {
		return true
	}
	// A title made only of places, work modes, sector or department names
	// and filler ("Remote (EU)", "Multiple Roles", "LegalTech") names no
	// role either. One role word ("Engineer", "Analyst") is enough to keep it.
	words := titleWord.FindAllString(t, -1)
	if len(words) == 0 {
		return true
	}
	for _, w := range words {
		if !noRole[w] {
			return false
		}
	}
	return true
}

var titleWord = regexp.MustCompile(`[\p{L}\p{N}]+`)

// noRole are words that never name a role on their own.
var noRole = func() map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(`
		remote hybrid onsite on site office based anywhere worldwide global international flexible
		uk gb us usa eu emea apac europe european america americas asia
		england scotland wales ireland london manchester edinburgh glasgow bristol cambridge oxford leeds birmingham belfast dublin
		germany berlin munich france paris netherlands amsterdam spain madrid barcelona portugal lisbon poland warsaw
		sweden stockholm denmark copenhagen switzerland zurich austria vienna belgium brussels italy milan
		canada toronto india bangalore singapore japan tokyo australia sydney israel new york san francisco
		multiple various several many open general speculative future opportunities opportunity roles role
		positions position vacancies vacancy jobs job careers career talent pool community network hiring
		fintech legaltech healthtech edtech proptech insurtech regtech climatetech cleantech deeptech biotech medtech agritech
		engineering technology tech it sales marketing operations finance design product people hr legal data
		and or the a in of for at with to
	`) {
		m[w] = true
	}
	return m
}()
