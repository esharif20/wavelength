package jobs

import (
	"regexp"
	"strings"
)

// countryNames maps normalised country names and common city names to ISO
// 3166 alpha-2. The matcher only compares countries, so the table covers the
// places UK-based users filter on and the countries most ads name; anything
// else stays unknown and passes the filter.
var countryNames = map[string]string{
	"gb": "GB", "uk": "GB", "united kingdom": "GB", "great britain": "GB", "england": "GB", "scotland": "GB", "wales": "GB", "northern ireland": "GB", "britain": "GB",
	"us": "US", "usa": "US", "united states": "US", "united states of america": "US", "america": "US",
	"ie": "IE", "ireland": "IE", "de": "DE", "germany": "DE", "fr": "FR", "france": "FR", "nl": "NL", "netherlands": "NL",
	"es": "ES", "spain": "ES", "pt": "PT", "portugal": "PT", "it": "IT", "italy": "IT", "pl": "PL", "poland": "PL",
	"se": "SE", "sweden": "SE", "dk": "DK", "denmark": "DK", "ch": "CH", "switzerland": "CH", "at": "AT", "austria": "AT",
	"be": "BE", "belgium": "BE", "lv": "LV", "latvia": "LV", "ca": "CA", "canada": "CA", "au": "AU", "australia": "AU",
	"sg": "SG", "singapore": "SG", "in": "IN", "india": "IN", "jp": "JP", "japan": "JP", "il": "IL", "israel": "IL",
}

var cityCountry = map[string]string{
	"london": "GB", "manchester": "GB", "edinburgh": "GB", "glasgow": "GB", "bristol": "GB", "leeds": "GB", "birmingham": "GB",
	"cambridge": "GB", "oxford": "GB", "belfast": "GB", "cardiff": "GB", "reading": "GB", "brighton": "GB", "newcastle": "GB",
	"sheffield": "GB", "nottingham": "GB", "liverpool": "GB",
	"new york": "US", "new york city": "US", "nyc": "US", "san francisco": "US", "sf": "US", "seattle": "US", "austin": "US", "boston": "US",
	"los angeles": "US", "chicago": "US", "denver": "US", "washington": "US", "palo alto": "US", "mountain view": "US",
	"dublin": "IE", "berlin": "DE", "munich": "DE", "paris": "FR", "amsterdam": "NL", "madrid": "ES", "barcelona": "ES",
	"lisbon": "PT", "warsaw": "PL", "stockholm": "SE", "copenhagen": "DK", "zurich": "CH", "riga": "LV", "toronto": "CA",
	"sydney": "AU", "tel aviv": "IL", "bangalore": "IN", "bengaluru": "IN", "tokyo": "JP",
}

// US state codes that show up as "City, CA"; checked only in the last
// position so "CA" means California there, not Canada.
var usStates = map[string]bool{"ca": true, "ny": true, "wa": true, "tx": true, "ma": true, "co": true, "il": true, "ga": true, "nc": true, "fl": true, "or": true, "va": true, "dc": true, "nj": true, "pa": true}

// ParseLocation reads "London, UK", "Lisbon, Portugal", "Remote - UK" or
// "Long Beach, CA" into country and city. Unknown parts stay nil.
func ParseLocation(raw string) Location {
	loc := Location{Raw: raw}
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == '/' || r == '|' || r == '(' || r == ')' || r == ';' || r == '-' || r == '·'
	})
	var city string
	for i, p := range parts {
		n := Normalise(p)
		if n == "" || n == "remote" || n == "hybrid" {
			continue
		}
		last := i == len(parts)-1
		if c, ok := countryNames[n]; ok && !(last && usStates[n] && city != "") {
			loc.Country = Str(c)
			continue
		}
		if last && usStates[n] && city != "" {
			loc.Country = Str("US")
			continue
		}
		if c, ok := cityCountry[n]; ok {
			if city == "" {
				city = titleCase(n)
			}
			if loc.Country == nil {
				loc.Country = Str(c)
			}
			continue
		}
		if city == "" {
			city = strings.TrimSpace(p)
		}
	}
	loc.City = Str(city)
	return loc
}

// Country maps a country name or code to alpha-2, or "".
func Country(s string) string {
	if c, ok := countryNames[Normalise(s)]; ok {
		return c
	}
	return ""
}

func titleCase(s string) string {
	w := strings.Fields(s)
	for i := range w {
		w[i] = strings.ToUpper(w[i][:1]) + w[i][1:]
	}
	return strings.Join(w, " ")
}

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

var seniorityRules = []struct {
	re    *regexp.Regexp
	level string
}{
	{regexp.MustCompile(`(?i)\b(intern|internship|placement|industrial placement|spring week|summer analyst|work experience)\b`), "intern"},
	{regexp.MustCompile(`(?i)\b(graduate|grad|new grad|entry[- ]level|early careers?|apprentice|trainee)\b`), "grad"},
	{regexp.MustCompile(`(?i)\b(senior|sr\.?|staff|principal|lead|head of|director|manager|vp|architect|distinguished)\b`), "senior"},
	{regexp.MustCompile(`(?i)\b(junior|jr\.?|associate)\b`), "junior"},
	{regexp.MustCompile(`(?i)\b(mid[- ]level|intermediate|ii|iii|2|3|postdoc\w*|post-doc\w*|postdoctoral)\b`), "mid"},
}

// Seniority derives the level from the title, and from the source's
// structured hint (Workable experience) only when the title has no level
// word: in the live archive the hint said "Entry level" for "Principal EC &
// I Engineer" and "Associate" for "Lead Data Platform Engineer" (JR-35).
// Order matters: "Senior Graduate Recruiter" is a senior role, but
// "Graduate Software Engineer" is grad, so intern and grad win only when no
// senior word is present.
func Seniority(hint, title string) string {
	if s := titleSeniority(title); s != "" {
		return s
	}
	if s := seniorityHint(hint); s != "" {
		return s
	}
	return "unknown"
}

func titleSeniority(title string) string {
	senior := seniorityRules[2].re.MatchString(title)
	for _, r := range seniorityRules {
		if r.re.MatchString(title) {
			if senior && (r.level == "intern" || r.level == "grad") {
				return "senior"
			}
			return r.level
		}
	}
	return ""
}

func seniorityHint(h string) string {
	switch n := Normalise(h); {
	case n == "":
		return ""
	case strings.Contains(n, "intern"):
		return "intern"
	case strings.Contains(n, "entry") || strings.Contains(n, "graduate"):
		return "grad"
	case strings.Contains(n, "junior") || strings.Contains(n, "associate"):
		return "junior"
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
