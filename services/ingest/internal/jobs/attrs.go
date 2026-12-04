package jobs

import (
	"regexp"
	"strings"

	"github.com/esharif20/wavelength/libs/go/jobclass"
	"github.com/esharif20/wavelength/services/ingest/internal/geo"
)

// modeRe deletes the work-mode and region words an ad puts in its location
// line ("Remote-Friendly (Travel Required)", "Hybrid; In-Office", "Distributed",
// "EMEA") before any place is looked for. They say how or roughly where a job
// is worked, not where it is, and they must never become a city. Matching
// places is the gazetteer's job (internal/geo); this is the closed set of
// non-place words, not a place table.
var modeRe = regexp.MustCompile(`(?i)\b(fully[- ]remote|remote[- ](friendly|first|only|ok|eligible)|remote|hybrid|on[- ]?site|in[- ]office|office[- ]based|offices?|distributed|work from home|wfh|anywhere|worldwide|global(ly)?|travel[- ]required|n/a|tbd|flexible|various|multiple( locations?)?|locations?|emea|apac|amer|latam|mena|anz|north america|south america|europe|asia|eu)\b`)

// stopRe drops joining words once a phrase has more than one word left
// ("Remote in the US" leaves "us"); a lone "in" stays, it is India's code.
var stopRe = regexp.MustCompile(`(?i)\b(in|the|of|or|and|based|within|across|region|metro|greater)\b`)

var sepRe = regexp.MustCompile(`[,;|/·()\[\]]|\s[-–—]\s`)

// ParseLocation reads a source's location line into a country and a city. A
// city is set only when the gazetteer knows it; any other word is dropped,
// and the raw line is kept in Raw so a later rule change can re-derive it.
func ParseLocation(raw string) Location {
	loc := Location{Raw: raw}
	var lists [][]geo.City // every city named, in order: "Barcelona; Cardiff, London" has three
	var codes []string     // two-letter pieces, read once every city is known
	var seen []string      // countries named in the line, in order; a region name that is also a country (Georgia) adds both
	see := func(c string) {
		for _, x := range seen {
			if x == c {
				return
			}
		}
		seen = append(seen, c)
	}
	// note reads one piece of the line. codeOK says a two-letter piece may be a country or US state code: true for a
	// whole comma piece and for the first part of "IN-Pune", false inside a hyphenated name ("Hauts-de-Seine").
	note := func(seg string, codeOK bool) {
		toks := strings.Fields(strings.NewReplacer("-", " ", ".", " ").Replace(seg))
		if len(toks) > 1 {
			toks = strings.Fields(stopRe.ReplaceAllString(strings.Join(toks, " "), " "))
		}
		if len(toks) == 0 {
			return
		}
		phrase := geo.Fold(strings.Join(toks, " "))
		if len(toks) == 1 && len(phrase) == 2 {
			if !codeOK {
				return
			}
			if cs := geo.Cities(phrase); len(cs) > 0 && geo.Country(phrase) == "" && !geo.USState(phrase) {
				lists = append(lists, cs) // "SF"
			} else {
				codes = append(codes, phrase)
			}
			return
		}
		// Longest run of words that is a place: "San Francisco Bay Area" leaves "san francisco".
		for n := min(len(toks), 4); n >= 1; n-- {
			for i := 0; i+n <= len(toks); i++ {
				g := geo.Fold(strings.Join(toks[i:i+n], " "))
				if n == 1 && len(g) <= 2 {
					continue
				}
				c, r := geo.Country(g), geo.Region(g)
				if cs := geo.Cities(g); len(cs) > 0 {
					if c == "" {
						lists = append(lists, cs)
						return
					}
					// Hong Kong, Singapore, Luxembourg: a city that is also its country's name.
					for _, x := range cs {
						if x.Country == c {
							lists = append(lists, []geo.City{x})
						}
					}
				}
				if c != "" || r != "" {
					if c != "" {
						see(c)
					}
					if r != "" {
						see(r)
					}
					return
				}
			}
		}
	}
	text := modeRe.ReplaceAllString(raw, " ")
	for _, seg := range sepRe.Split(text, -1) {
		if strings.TrimSpace(seg) == "" {
			continue
		}
		note(seg, true)
		// "DE-Germany", "IN-Pune": a hyphenated piece that was no place as a whole is read as parts.
		if strings.Contains(seg, "-") && !geo.IsPlace(strings.TrimSpace(seg)) {
			for i, part := range strings.Split(seg, "-") {
				note(part, i == 0)
			}
		}
	}
	// A code is a US state when some city named is in the US ("Austin, TX"), else a country ("Berlin, DE").
	for _, c := range codes {
		us := false
		for _, l := range lists {
			us = us || hasCountry(l, "US")
		}
		var cc []geo.City
		for _, l := range lists {
			cc = append(cc, l...)
		}
		switch k := geo.Country(c); {
		case k != "" && (len(cc) == 0 || hasCountry(cc, k)):
			see(k)
		case geo.USState(c) && us:
			see("US")
		case k != "":
			see(k)
		}
	}
	country := ""
	for _, l := range lists {
		pick, ok := l[0], false
		for _, c := range l {
			if hasSeen(seen, c.Country) {
				pick, ok = c, true
				break
			}
		}
		if ok || len(seen) == 0 {
			loc.City = Str(pick.Name)
			country = pick.Country
			break
		}
	}
	if country == "" && len(seen) > 0 {
		country = seen[0]
	}
	if country != "" {
		loc.Country = Str(country)
	}
	return loc
}

func hasSeen(seen []string, c string) bool {
	for _, x := range seen {
		if x == c {
			return true
		}
	}
	return false
}

func hasCountry(cs []geo.City, c string) bool {
	for _, x := range cs {
		if x.Country == c {
			return true
		}
	}
	return false
}

// Country maps a country name or code to alpha-2, or "".
func Country(s string) string { return geo.Country(s) }

var (
	reRemote = regexp.MustCompile(`(?i)\b(fully[- ]remote|remote[- ]first|100% remote|remote)\b`)
	reHybrid = regexp.MustCompile(`(?i)\b(hybrid|\d days? (a|per) week in (the )?office)\b`)
	reOnsite = regexp.MustCompile(`(?i)\b(on[- ]?site|in[- ]office|office[- ]based)\b`)
)

// Remote reads remote/hybrid/onsite from free text when the source has no
// structured field. Hybrid wins over remote because "hybrid remote" ads still
// expect office days.
func Remote(text string) string {
	switch {
	case reHybrid.MatchString(text):
		return "hybrid"
	case reRemote.MatchString(text):
		return "remote"
	case reOnsite.MatchString(text):
		return "onsite"
	}
	return "unknown"
}

// RemoteFrom maps source workplace values (Lever "hybrid", Ashby "OnSite",
// Workable "true") to the schema enum.
func RemoteFrom(v string) string {
	switch strings.ReplaceAll(strings.ToLower(v), "-", "") {
	case "remote", "true", "fullyremote":
		return "remote"
	case "hybrid":
		return "hybrid"
	case "onsite", "inoffice", "office", "false":
		return "onsite"
	}
	return "unknown"
}

// Seniority derives the level from the title, and from the source's
// structured hint (Workable experience) only when the title has no level
// word: in the live archive the hint said "Entry level" for "Principal EC &
// I Engineer" and "Associate" for "Lead Data Platform Engineer" (JR-35).
// "Associate" is junior only in a tech field, so callers that know the
// field use SeniorityIn.
func Seniority(hint, title string) string { return SeniorityIn(hint, title, "") }

// SeniorityIn is Seniority with the job's field, which decides "Associate".
func SeniorityIn(hint, title, field string) string {
	if s := jobclass.TitleSeniorityIn(title, field); s != "" {
		return s
	}
	if s := seniorityHint(hint, field); s != "" {
		return s
	}
	return "unknown"
}

func titleSeniority(title string) string { return jobclass.TitleSeniority(title) }

func seniorityHint(h, field string) string {
	switch n := Normalise(h); {
	case n == "":
		return ""
	case strings.Contains(n, "intern"):
		return "intern"
	case strings.Contains(n, "entry") || strings.Contains(n, "graduate"):
		return "grad"
	case strings.Contains(n, "junior"):
		return "junior"
	case strings.Contains(n, "associate"):
		if jobclass.IsTech(field) {
			return "junior"
		}
		return ""
	case strings.Contains(n, "mid"):
		return "mid"
	case strings.Contains(n, "senior") || strings.Contains(n, "executive") || strings.Contains(n, "director"):
		return "senior"
	}
	return ""
}

var (
	reNoSponsor = regexp.MustCompile(`(?i)(unable|not able|cannot|can't|can ?not|do not|don't|will not|won't|no)\s+(to\s+)?(offer|provide|support|sponsor)\w*\s+(any\s+)?(visa|sponsorship|work permits?)|no (visa )?sponsorship|must (already )?have (the )?(full |existing )?right to work`)
	reSponsor   = regexp.MustCompile(`(?i)(visa )?sponsorship (is )?(available|offered|provided)|(we|will) (can )?sponsor|visa support|\bvisa:? ?yes\b`)
)

// SponsorFromText reads the ad's own visa line. The ad overrides the sponsor
// register when it says no, so a "no" here is authoritative.
func SponsorFromText(text string) *bool {
	switch {
	case reNoSponsor.MatchString(text):
		f := false
		return &f
	case reSponsor.MatchString(text):
		t := true
		return &t
	}
	return nil
}
