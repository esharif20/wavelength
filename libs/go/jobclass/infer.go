package jobclass

import (
	"regexp"
	"strings"
)

// Level inference for jobs whose title and board tag name no level (role
// type "unstated"). Most ads are titled "AI Engineer" with no level, so the
// Graduate and Junior chips hid them: a job whose ad asks at most
// EntryMaxYears years, or says it is for new graduates, reads as entry
// level. The rule is the search lane's (services/api/internal/search/level.go);
// a parity test there keeps the two equal.

// EntryMaxYears is the most essential years of experience an entry-level ad asks.
const EntryMaxYears = 2

// Source values of a job's level.
const (
	LevelTitle    = "title"    // the title or the board's tag said it
	LevelInferred = "inferred" // read from the ad's years or words
)

var (
	entryText       = regexp.MustCompile(`(?i)\b[0-2]\s*(?:-|–|to)\s*[1-3]\s*\+?\s*years?\b|\b[12]\+?\s*years?\b|\brecent graduates?\b|\bnew grad(?:uate)?s?\b|\bentry[- ]level\b|\bearly[- ]careers?\b|\bgraduate (?:scheme|programme|program)\b|\bno (?:prior |previous )?experience (?:is )?(?:required|necessary|needed)\b`)
	experiencedText = regexp.MustCompile(`(?i)\b(?:[3-9]|1[0-9])\s*\+?\s*(?:(?:-|–|to)\s*\d+\s*)?\+?\s*years?\b`)
	gradWords       = regexp.MustCompile(`(?i)graduate|new grad|early[- ]career`)
)

// AsksExperienced reports whether a years ask reaches past entry level by its
// top: "2-4+ years" and "1-3 years" ask for up to 3 or 4, so the range's low
// end (which MinYears reads) does not make them entry level.
func AsksExperienced(quote string) bool { return experiencedText.MatchString(quote) }

// InferEntry reads an unstated job as entry level, or returns "". minYears
// is the essential years the ad states (-1: none) and quotes are the
// sentences of every essential years ask, the lowest first. role is
// RoleGraduate when the ad says graduate, else RoleJunior; evidence is the
// phrase or sentence it rests on. A range counts by its top.
func InferEntry(fullText string, minYears int, quotes []string) (role, evidence string) {
	if minYears >= 0 {
		if minYears > EntryMaxYears {
			return "", ""
		}
		for _, q := range quotes {
			if AsksExperienced(q) {
				return "", ""
			}
		}
		if len(quotes) == 0 {
			return RoleJunior, ""
		}
		return RoleJunior, strings.TrimSpace(quotes[0])
	}
	m := entryText.FindString(fullText)
	if m == "" || experiencedText.MatchString(fullText) {
		return "", ""
	}
	m = strings.Join(strings.Fields(m), " ")
	if gradWords.MatchString(m) {
		return RoleGraduate, m
	}
	return RoleJunior, m
}
