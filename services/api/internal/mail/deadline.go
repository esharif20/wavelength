package mail

import (
	"regexp"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // London time in a container without a zoneinfo
)

var london = func() *time.Location {
	l, err := time.LoadLocation("Europe/London")
	if err != nil {
		return time.UTC
	}
	return l
}()

// A deadline sentence must carry one of these cues, so a date that is
// merely mentioned ("you applied on 3 December") is not read as one.
var deadlineCue = regexp.MustCompile(`(?i)\b(by|before|until|no later than|deadline|expires?|expiry|due|within|closes?|complete .{0,40} in)\b`)

var (
	withinRe  = regexp.MustCompile(`(?i)\b(?:within|in(?: the next)?)\s+(\d{1,2}|one|two|three|four|five|six|seven|ten|fourteen)\s+(calendar\s+|working\s+|business\s+)?(day|days|hour|hours|week|weeks)\b`)
	dmyRe     = regexp.MustCompile(`(?i)\b(\d{1,2})(?:st|nd|rd|th)?\s+(?:of\s+)?(jan|feb|mar|apr|may|jun|jul|aug|sep|sept|oct|nov|dec)[a-z]*\.?,?(?:\s+(\d{4}))?`)
	mdyRe     = regexp.MustCompile(`(?i)\b(jan|feb|mar|apr|may|jun|jul|aug|sep|sept|oct|nov|dec)[a-z]*\.?\s+(\d{1,2})(?:st|nd|rd|th)?,?(?:\s+(\d{4}))?`)
	isoRe     = regexp.MustCompile(`\b(20\d\d)-(\d\d)-(\d\d)\b`)
	slashRe   = regexp.MustCompile(`\b(\d{1,2})/(\d{1,2})/(20\d\d)\b`)
	clockRe   = regexp.MustCompile(`(?i)\b(\d{1,2})(?::(\d\d))?\s*(am|pm)\b|\b([01]?\d|2[0-3]):([0-5]\d)\b`)
	wordCount = map[string]int{"one": 1, "two": 2, "three": 3, "four": 4, "five": 5, "six": 6, "seven": 7, "ten": 10, "fourteen": 14}
	months    = map[string]time.Month{"jan": 1, "feb": 2, "mar": 3, "apr": 4, "may": 5, "jun": 6, "jul": 7, "aug": 8, "sep": 9, "sept": 9, "oct": 10, "nov": 11, "dec": 12}
)

// Deadline finds the first deadline the text states, resolved against the
// email's date (London time; a date with no time is the end of that day),
// and the sentence it came from. ok is false when the text names none:
// the UI then says "deadline not found" rather than guessing.
func Deadline(text string, sent time.Time) (at time.Time, sentence string, ok bool) {
	sent = sent.In(london)
	for _, s := range sentenceEnd.Split(text, -1) {
		if !deadlineCue.MatchString(s) {
			continue
		}
		if t, ok := resolve(s, sent); ok {
			return t.UTC(), clip(strings.Join(strings.Fields(s), " ")), true
		}
	}
	return time.Time{}, "", false
}

func resolve(s string, sent time.Time) (time.Time, bool) {
	if m := withinRe.FindStringSubmatch(s); m != nil {
		n, err := strconv.Atoi(m[1])
		if err != nil {
			n = wordCount[strings.ToLower(m[1])]
		}
		if n <= 0 {
			return time.Time{}, false
		}
		unit := strings.ToLower(m[3])
		switch {
		case strings.HasPrefix(unit, "hour"):
			return sent.Add(time.Duration(n) * time.Hour), true
		case strings.HasPrefix(unit, "week"):
			n *= 7
		case m[2] != "" && !strings.HasPrefix(strings.ToLower(m[2]), "calendar"):
			return endOfDay(addWorkingDays(sent, n)), true
		}
		return endOfDay(sent.AddDate(0, 0, n)), true
	}
	var y, d int
	var mo time.Month
	switch m := firstMatch(s); {
	case m.kind == "iso":
		y, _ = strconv.Atoi(m.g[1])
		mi, _ := strconv.Atoi(m.g[2])
		d, _ = strconv.Atoi(m.g[3])
		mo = time.Month(mi)
	case m.kind == "slash":
		// UK order: day/month/year.
		d, _ = strconv.Atoi(m.g[1])
		mi, _ := strconv.Atoi(m.g[2])
		y, _ = strconv.Atoi(m.g[3])
		mo = time.Month(mi)
	case m.kind == "dmy":
		d, _ = strconv.Atoi(m.g[1])
		mo = months[strings.ToLower(m.g[2])]
		y, _ = strconv.Atoi(m.g[3])
	case m.kind == "mdy":
		mo = months[strings.ToLower(m.g[1])]
		d, _ = strconv.Atoi(m.g[2])
		y, _ = strconv.Atoi(m.g[3])
	default:
		return time.Time{}, false
	}
	if mo < 1 || mo > 12 || d < 1 || d > 31 {
		return time.Time{}, false
	}
	guessYear := y == 0
	if guessYear {
		y = sent.Year()
	}
	t := time.Date(y, mo, d, 23, 59, 0, 0, london)
	if t.Day() != d {
		return time.Time{}, false // 31 June and the like
	}
	if guessYear && t.Before(sent.AddDate(0, 0, -1)) {
		// "by 5 January" in a December mail is next year's.
		t = t.AddDate(1, 0, 0)
	}
	if h, mi, ok := clock(s); ok {
		t = time.Date(t.Year(), t.Month(), t.Day(), h, mi, 0, 0, london)
	}
	return t, true
}

type match struct {
	kind string
	g    []string
	at   int
}

// firstMatch is the earliest date in s, whatever its form.
func firstMatch(s string) match {
	best := match{at: -1}
	for _, c := range []struct {
		kind string
		re   *regexp.Regexp
	}{{"iso", isoRe}, {"slash", slashRe}, {"dmy", dmyRe}, {"mdy", mdyRe}} {
		if loc := c.re.FindStringSubmatchIndex(s); loc != nil && (best.at < 0 || loc[0] < best.at) {
			best = match{kind: c.kind, g: c.re.FindStringSubmatch(s), at: loc[0]}
		}
	}
	return best
}

func clock(s string) (h, m int, ok bool) {
	g := clockRe.FindStringSubmatch(s)
	if g == nil {
		return 0, 0, false
	}
	if g[3] != "" {
		h, _ = strconv.Atoi(g[1])
		m, _ = strconv.Atoi(g[2])
		if h < 1 || h > 12 {
			return 0, 0, false
		}
		if strings.EqualFold(g[3], "pm") && h != 12 {
			h += 12
		}
		if strings.EqualFold(g[3], "am") && h == 12 {
			h = 0
		}
		return h, m, true
	}
	h, _ = strconv.Atoi(g[4])
	m, _ = strconv.Atoi(g[5])
	return h, m, true
}

func endOfDay(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 23, 59, 0, 0, london)
}

func addWorkingDays(t time.Time, n int) time.Time {
	for n > 0 {
		t = t.AddDate(0, 0, 1)
		if wd := t.Weekday(); wd != time.Saturday && wd != time.Sunday {
			n--
		}
	}
	return t
}

// StatesTime reports whether sentence states the date and the clock time
// of t (London), read against the email's date: a date with no time, or a
// time on another day, does not count.
func StatesTime(sentence string, sent, t time.Time) bool {
	m := firstMatch(sentence)
	if m.kind == "" {
		return false
	}
	day, ok := resolve(m.g[0], sent.In(london))
	if !ok {
		return false
	}
	h, mi, ok := clock(sentence)
	if !ok {
		return false
	}
	want := t.In(london)
	return day.Year() == want.Year() && day.YearDay() == want.YearDay() && h == want.Hour() && mi == want.Minute()
}
