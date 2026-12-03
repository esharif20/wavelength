// Package calendar writes the owner's deadlines feed (JR-27): an iCalendar
// (RFC 5545) file with the closing date of every job they kept, and a
// nudge three days after a shortlist that has not become an application.
package calendar

import (
	"net/url"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/esharif20/wavelength/services/api/internal/store"
)

// NudgeAfter is how long a shortlisted job waits before the feed asks for
// a decision.
const NudgeAfter = 3 * 24 * time.Hour

// History keeps past entries this long, so a calendar app does not see
// recent deadlines vanish the day after they pass.
const History = 30 * 24 * time.Hour

var (
	// kept states show the job's closing date.
	kept = map[string]bool{"shortlist": true, "tailoring": true, "ready": true, "applied": true, "assessment": true, "interview": true}
	// waiting states (kept but not applied) get the nudge.
	waiting = map[string]bool{"shortlist": true, "tailoring": true, "ready": true}
)

type entry struct {
	uid, summary, url string
	day               time.Time
}

// webURL accepts an absolute http(s) URL with no control characters. The
// URL comes from a third-party job ad and is written unescaped (a URI
// value has no escaping), so a CR or LF in it would start a property or
// event of the advertiser's choosing.
func webURL(s string) bool {
	if strings.ContainsFunc(s, unicode.IsControl) {
		return false
	}
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != ""
}

// ClosesAt is a kept job's closing time: the application's own, else the
// job card's (RFC 3339 or a date).
func ClosesAt(a store.Application) (time.Time, bool) {
	if a.ClosesAt != nil {
		return a.ClosesAt.UTC(), true
	}
	for _, layout := range []string{time.RFC3339, "2006-01-02"} {
		if t, err := time.Parse(layout, a.Event.ClosesAt); err == nil {
			return t.UTC(), true
		}
	}
	return time.Time{}, false
}

func label(a store.Application) string {
	t := strings.TrimSpace(a.Event.Title)
	if t == "" {
		t = "a job"
	}
	if c := strings.TrimSpace(a.Event.Company); c != "" {
		t += " at " + c
	}
	return t
}

// ICS renders the feed for apps at time now. Jobs the source closed are
// left out: there is nothing left to apply to.
func ICS(apps []store.Application, now time.Time) []byte {
	var es []entry
	since := now.Add(-History)
	for _, a := range apps {
		if !kept[a.State] || a.ClosedAt != nil {
			continue
		}
		url := a.Event.ApplyURL
		if url == "" {
			url = a.Event.URL
		}
		if t, ok := ClosesAt(a); ok && !t.Before(since) {
			es = append(es, entry{uid: a.EventID + "-closes@wavelength", summary: "Closes: " + label(a), url: url, day: t})
		}
		if waiting[a.State] && a.ShortlistedAt != nil {
			if t := a.ShortlistedAt.UTC().Add(NudgeAfter); !t.Before(since) {
				es = append(es, entry{uid: a.EventID + "-nudge@wavelength",
					summary: "Apply or skip: " + label(a) + " (shortlisted 3 days ago)", url: url, day: t})
			}
		}
	}
	sort.Slice(es, func(i, k int) bool {
		if !es[i].day.Equal(es[k].day) {
			return es[i].day.Before(es[k].day)
		}
		return es[i].uid < es[k].uid
	})
	var b strings.Builder
	line := func(s string) { b.WriteString(fold(s)) }
	line("BEGIN:VCALENDAR")
	line("VERSION:2.0")
	line("PRODID:-//Wavelength//Job Radar//EN")
	line("CALSCALE:GREGORIAN")
	line("METHOD:PUBLISH")
	line("X-WR-CALNAME:Wavelength deadlines")
	stamp := now.UTC().Format("20060102T150405Z")
	for _, e := range es {
		line("BEGIN:VEVENT")
		line("UID:" + text(e.uid))
		line("DTSTAMP:" + stamp)
		// All-day: a deadline is a date, and a timed event would land at
		// midnight UTC in the wrong place for the owner's calendar.
		line("DTSTART;VALUE=DATE:" + e.day.Format("20060102"))
		line("DTEND;VALUE=DATE:" + e.day.AddDate(0, 0, 1).Format("20060102"))
		line("SUMMARY:" + text(e.summary))
		if webURL(e.url) {
			line("URL:" + e.url)
		}
		line("TRANSP:TRANSPARENT")
		line("END:VEVENT")
	}
	line("END:VCALENDAR")
	return []byte(b.String())
}

// text escapes a TEXT value (RFC 5545 3.3.11); newlines become \n, so a
// job title cannot start a property of its own.
func text(s string) string {
	r := strings.NewReplacer(`\`, `\\`, ";", `\;`, ",", `\,`, "\r\n", `\n`, "\n", `\n`, "\r", `\n`)
	return r.Replace(s)
}

// fold ends a content line with CRLF, splitting it every 75 octets without
// cutting a UTF-8 character (RFC 5545 3.1).
func fold(s string) string {
	var b strings.Builder
	n := 0
	for _, r := range s {
		w := utf8.RuneLen(r)
		if n+w > 75 {
			b.WriteString("\r\n ")
			n = 1
		}
		b.WriteRune(r)
		n += w
	}
	b.WriteString("\r\n")
	return b.String()
}
