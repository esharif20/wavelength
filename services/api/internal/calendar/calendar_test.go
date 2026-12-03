package calendar_test

import (
	"strings"
	"testing"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/calendar"
	"github.com/esharif20/wavelength/services/api/internal/store"
)

var now = time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)

func at(d string) *time.Time {
	t, _ := time.Parse("2006-01-02", d)
	return &t
}

func app(id, state string, ev store.DeliveryEvent) store.Application {
	return store.Application{EventID: id, State: state, Event: ev}
}

func events(ics string) map[string]string {
	out := map[string]string{}
	for _, block := range strings.Split(ics, "BEGIN:VEVENT\r\n")[1:] {
		block = strings.ReplaceAll(block, "\r\n ", "") // unfold
		uid := strings.SplitN(strings.SplitN(block, "UID:", 2)[1], "\r\n", 2)[0]
		out[uid] = block
	}
	return out
}

func TestFeedHasDeadlinesOfKeptJobsAndNudgesForWaitingOnes(t *testing.T) {
	shortlisted := now.Add(-2 * 24 * time.Hour)
	a := app("j1", "shortlist", store.DeliveryEvent{Title: "Backend Engineer", Company: "Acme", ClosesAt: "2026-12-20", ApplyURL: "https://acme.example/apply"})
	a.ShortlistedAt = &shortlisted
	applied := app("j2", "applied", store.DeliveryEvent{Title: "SRE", Company: "Beta"})
	applied.ClosesAt = at("2026-12-10")
	applied.ShortlistedAt = &shortlisted
	skipped := app("j3", "skipped", store.DeliveryEvent{Title: "Skipped", ClosesAt: "2026-12-11"})
	newOne := app("j4", "new", store.DeliveryEvent{Title: "New", ClosesAt: "2026-12-12"})
	closed := app("j5", "shortlist", store.DeliveryEvent{Title: "Gone", ClosesAt: "2026-12-13"})
	closed.ClosedAt = &now
	old := app("j6", "applied", store.DeliveryEvent{Title: "Old", ClosesAt: "2026-09-01"})

	ics := string(calendar.ICS([]store.Application{a, applied, skipped, newOne, closed, old}, now))
	if !strings.HasPrefix(ics, "BEGIN:VCALENDAR\r\nVERSION:2.0\r\n") || !strings.HasSuffix(ics, "END:VCALENDAR\r\n") {
		t.Fatalf("frame: %q", ics[:40])
	}
	ev := events(ics)
	if len(ev) != 3 {
		t.Fatalf("want j1 closes, j1 nudge, j2 closes; got %v", keys(ev))
	}
	c := ev["j1-closes@wavelength"]
	for _, want := range []string{"DTSTART;VALUE=DATE:20261220", "DTEND;VALUE=DATE:20261221",
		"SUMMARY:Closes: Backend Engineer at Acme", "URL:https://acme.example/apply", "DTSTAMP:20261203T120000Z"} {
		if !strings.Contains(c, want) {
			t.Errorf("closes event lacks %q:\n%s", want, c)
		}
	}
	if n := ev["j1-nudge@wavelength"]; !strings.Contains(n, "DTSTART;VALUE=DATE:20261204") ||
		!strings.Contains(n, "SUMMARY:Apply or skip: Backend Engineer at Acme (shortlisted 3 days ago)") {
		t.Errorf("nudge:\n%s", n)
	}
	if _, ok := ev["j2-nudge@wavelength"]; ok {
		t.Error("an applied job got a nudge")
	}
	if !strings.Contains(ev["j2-closes@wavelength"], "DTSTART;VALUE=DATE:20261210") {
		t.Error("Application.closes_at not used")
	}
	// Ordered by day: j2 (10th) after the nudge (4th) and before j1 (20th).
	if i, k := strings.Index(ics, "j1-nudge"), strings.Index(ics, "j2-closes"); i > k || k > strings.Index(ics, "j1-closes") {
		t.Error("events not in date order")
	}
}

func keys(m map[string]string) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}

func TestTextIsEscapedFoldedAndURLsAreWebOnly(t *testing.T) {
	title := "Engineer; Platform, Infra\nDESCRIPTION:injected " + strings.Repeat("é", 60)
	a := app("j1", "applied", store.DeliveryEvent{Title: title, Company: "A\\B", ClosesAt: "2026-12-20", ApplyURL: "javascript:alert(1)"})
	ics := string(calendar.ICS([]store.Application{a}, now))
	for _, l := range strings.Split(strings.TrimSuffix(ics, "\r\n"), "\r\n") {
		if len(l) > 75 {
			t.Fatalf("line of %d octets: %q", len(l), l)
		}
		if strings.HasPrefix(l, "DESCRIPTION") {
			t.Fatal("a title started a property")
		}
	}
	if strings.Contains(ics, "\uFFFD") || !strings.Contains(strings.ReplaceAll(ics, "\r\n ", ""), strings.Repeat("é", 60)) {
		t.Fatal("folding split a character")
	}
	un := strings.ReplaceAll(ics, "\r\n ", "")
	if !strings.Contains(un, `SUMMARY:Closes: Engineer\; Platform\, Infra\nDESCRIPTION:injected`) || !strings.Contains(un, `at A\\B`) {
		t.Fatalf("escaping:\n%s", un)
	}
	if strings.Contains(un, "URL:") {
		t.Fatal("a non-web URL was kept")
	}
}

func TestEmptyFeedIsAValidCalendar(t *testing.T) {
	if got := string(calendar.ICS(nil, now)); !strings.Contains(got, "X-WR-CALNAME:Wavelength deadlines\r\nEND:VCALENDAR\r\n") {
		t.Fatalf("%q", got)
	}
}

// Review JR-27 #1: an apply URL from a job ad must not start lines of its own.
func TestURLWithControlCharactersIsDropped(t *testing.T) {
	inject := "\r\nEND:VEVENT\r\nBEGIN:VEVENT\r\nUID:x\r\nSUMMARY:Interview moved"
	for _, u := range []string{"https://boards.example/j/1" + inject, "https://boards.example/j/1\nATTACH:https://evil.example",
		"https://boards.example/j/\x00x", "https://boards.example/j/1\x7f", "https://bad host.example/"} {
		a := app("j1", "applied", store.DeliveryEvent{Title: "Engineer", ClosesAt: "2026-12-20", ApplyURL: u})
		ics := string(calendar.ICS([]store.Application{a}, now))
		if strings.Count(ics, "BEGIN:VEVENT") != 1 || strings.Contains(ics, "URL:") || strings.Contains(ics, "ATTACH") {
			t.Fatalf("%q:\n%s", u, ics)
		}
	}
	a := app("j1", "applied", store.DeliveryEvent{Title: "Engineer", ClosesAt: "2026-12-20", ApplyURL: "https://boards.example/j/1?a=b"})
	if !strings.Contains(string(calendar.ICS([]store.Application{a}, now)), "URL:https://boards.example/j/1?a=b") {
		t.Fatal("a clean URL was dropped")
	}
}
