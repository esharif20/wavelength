// Package reqs tags the must-haves a job ad states (JR-60): years of
// experience, degree level and subject, degree class, graduation window,
// right to work and sponsorship, clearance and nationality, and spoken
// languages. Each tag carries the sentence it was read from, so a verdict
// that rests on it can quote the ad instead of a score. Tags are read from
// the words of the ad only; nothing is inferred from vectors.
package reqs

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/esharif20/wavelength/libs/go/headings"
	"github.com/esharif20/wavelength/services/ingest/internal/clean"
	"github.com/esharif20/wavelength/services/ingest/internal/jobs"
)

// Requirement kinds.
const (
	Years       = "years"        // Value: minimum years, "0" for "no experience required"
	Degree      = "degree"       // Value: bachelor|master|phd|degree, Subject set when named
	DegreeClass = "degree_class" // Value: first|2:1|2:2
	GradWindow  = "grad_window"  // Value: "2025" or "2025-2026"
	RightToWork = "right_to_work"
	Sponsorship = "sponsorship" // Value: "none" (the ad will not sponsor)
	Clearance   = "clearance"   // Value: sc|dv|bpss|ctc|ts|security
	Nationality = "nationality" // Value: british|us|eu
	Language    = "language"    // Value: the language, lower case; "nordic" for any Nordic one
)

// Requirement is one stated must-have (or nice-to-have) of an ad. Essential
// is false when the ad marks it preferred, desirable, a bonus, or offers an
// alternative ("or equivalent experience").
type Requirement = jobs.Stated

// maxQuote bounds a stored sentence: the quote is evidence, not the ad.
const maxQuote = 300

var (
	reNiceHead = regexp.MustCompile(`(?i)nice[- ]to[- ]have|bonus|preferred|desirable|a plus|plus points|good to have|ideally|extra credit|not required|we'?d love|would be (great|nice)`)
	reNiceLine = regexp.MustCompile(`(?i)\b(preferred|preferably|desirable|desired|nice[- ]to[- ]have|is a (big )?(plus|bonus|advantage)|are a (plus|bonus)|ideally|bonus|beneficial|advantageous|would be (great|nice|helpful)|not (essential|required|necessary)|helpful but)\b`)
	reMust     = regexp.MustCompile(`(?i)\b(must|required|requires|requirement|essential|mandatory|minimum|at least|need to have|you will need|you'll need|only consider|we can only)\b`)
	reEquiv    = regexp.MustCompile(`(?i)or (an? )?(equivalent|comparable|similar|relevant) (practical |industry |professional |work )?(experience|qualification|background)|or (an? )?equivalent\b|equivalent (practical |industry |professional |work )?experience`)

	numWord  = `(\d{1,2}|one|two|three|four|five|six|seven|eight|nine|ten)`
	reYears  = regexp.MustCompile(`(?i)(?:at least |minimum (?:of )?|over |more than )?` + numWord + `\s*\+?\s*(?:(?:-|–|to)\s*` + numWord + `\s*\+?\s*)?(?:years?|yrs?)['’]?\s*(?:of\s+)?(?:[\w/&+,.-]+\s+){0,6}?(?:experience|exp\b|in (?:industry|a similar|the field))`)
	reNoExp  = regexp.MustCompile(`(?i)no (prior |previous |professional |commercial |industry )?experience (is )?(required|necessary|needed)|(experience|previous experience) (is )?not (required|necessary|needed)`)
	wordNums = map[string]int{"one": 1, "two": 2, "three": 3, "four": 4, "five": 5, "six": 6, "seven": 7, "eight": 8, "nine": 9, "ten": 10}

	rePhD      = regexp.MustCompile(`(?i)\b(ph\.? ?d|d\.?phil|doctorate|doctoral degree)\b`)
	reMaster   = regexp.MustCompile(`(?i)\b(master['’]?s\b|masters\b|master (?:degree|of)|ms (?:or|in|degree)|ms/|msc|m\.sc|meng|m\.eng|mres|mphil|postgraduate degree)\b`)
	reBachelor = regexp.MustCompile(`(?i)\b(bachelor['’]?s?|bsc|b\.sc|beng|b\.eng|ba (?:in|degree|\(?hons)|b\.a\.|undergraduate degree|bs degree|bs in)\b`)
	reDegree   = regexp.MustCompile(`(?i)\b(degree|graduate of|university education|qualification in)\b`)
	// reDegreeNot drops lines where "degree" is not a qualification.
	reDegreeNot  = regexp.MustCompile(`(?i)(360[- ]degree|\bdegree of\b|some degree|to a degree|degrees? of (freedom|autonomy|ambiguity|ownership|independence)|varying degree|certain degree|great degree|significant degree|large degree|\b[0-9]+ ?degrees? (celsius|fahrenheit|view|feedback|turn))`)
	reSubjectIn  = regexp.MustCompile(`(?i)(?:degree|bsc|msc|ba|ma|meng|beng|phd|ph\.d\.?|masters?|bachelors?|doctorate)['’]?s?\s+(?:degree\s+)?(?:in|on)\s+(?:a\s+|an\s+)?([A-Za-z][A-Za-z ,/&-]{2,80}?)(?:[.;:()]|\bis\b|\bare\b|\bpreferred\b|\bor equivalent|\bor (?:a )?related|\bor similar|\band/or experience|\bwith\b|\bfrom\b|$)`)
	reSubjectPre = regexp.MustCompile(`(?i)\b((?:computer science|software engineering|mathematics|maths|physics|engineering|electrical engineering|electronic engineering|statistics|data science|economics|finance|chemistry|biology|stem|technical|quantitative)(?:[ ,/&]+(?:or |and )?(?:computer science|software engineering|mathematics|maths|physics|engineering|statistics|data science|economics|finance|stem|related))*)\s+(?:related\s+)?(?:degree|bsc|msc|phd|background)`)

	reClass = regexp.MustCompile(`(?i)\b(first[- ]class|1st class|2[:.]1|2[:.]i\b|upper second|2[:.]2|lower second|first or upper)`)

	reGradWin     = regexp.MustCompile(`(?i)(graduating|graduated|graduation|graduate (?:in|between|by|from|before|after)|class of|completing (?:your |a )?(?:degree|studies)|finish\w* (?:your )?(?:degree|studies)|final[- ]year|expected to graduate)[^.;]{0,60}?\b(20[2-3]\d)\b(?:[^.;0-9]{0,15}?\b(20[2-3]\d)\b)?`)
	reRightWork   = regexp.MustCompile(`(?i)(?:must|need to|should|required to|you will need to|you'll need to|applicants must|candidates must|please note[^.]{0,30}must)?[^.;]{0,40}?(?:have|hold|possess|already have)\s+(?:the\s+|a\s+|full\s+|existing\s+|current\s+|valid\s+|an?\s+existing\s+)*(?:legal\s+|unrestricted\s+|permanent\s+)?right to work(?:\s+(?:in|within)\s+(?:the\s+)?([A-Z][A-Za-z.]+(?: [A-Z][A-Za-z]+)?))?|(?:eligible|authori[sz]ed|permitted|entitled) to work (?:(?:full[- ]time |permanently )?in|within) (?:the\s+)?([A-Z][A-Za-z.]+(?: [A-Z][A-Za-z]+)?)[^.]{0,40}?without (?:the need for |requiring |needing )?(?:visa |future |company |employer |any )*sponsorship`)
	reNoSponsor   = regexp.MustCompile(`(?i)(unable|not able|cannot|can't|can ?not|do not|don't|will not|won't|are not able|not in a position|does not|doesn't)\s+(?:to\s+)?(?:currently\s+)?(?:offer|provide|support|sponsor)\w*\s+(?:any\s+|employment\s+|work\s+|for\s+)?(?:visa|sponsorship|work permits?|immigration)|no (?:visa |work )?sponsorship|sponsorship (?:is )?not (?:available|offered|provided)|without (?:the need for |requiring |needing )?(?:visa |future |company |employer |any )*sponsorship`)
	reClearance   = regexp.MustCompile(`(?i)\b(sc clearance|security clearance|dv clearance|developed vetting|security check \(sc\)|\bsc[- ]cleared|dv[- ]cleared|bpss|counter terrorist check|\bctc\b|ts/sci|top secret|active clearance|obtain (?:and maintain )?(?:uk )?(?:government )?(?:security )?clearance|eligible for (?:sc|dv|security) clearance)`)
	reNationality = regexp.MustCompile(`(?i)\b(sole british (?:national|citizen)|british (?:citizens?|nationals?|citizenship|nationality)|uk (?:citizens?|nationals?|citizenship|nationality)|u\.?s\.? (?:citizens?|citizenship|persons?)|eu (?:citizens?|citizenship|nationals?)|citizen of the (?:uk|united kingdom|united states|eu))\b`)

	languages  = []string{"english", "dutch", "german", "french", "spanish", "italian", "portuguese", "swedish", "norwegian", "danish", "finnish", "icelandic", "polish", "czech", "slovak", "hungarian", "romanian", "bulgarian", "greek", "turkish", "russian", "ukrainian", "arabic", "hebrew", "hindi", "urdu", "bengali", "mandarin", "chinese", "cantonese", "japanese", "korean", "vietnamese", "thai", "indonesian", "malay", "flemish", "nordic", "scandinavian", "welsh", "irish", "croatian", "serbian", "estonian", "latvian", "lithuanian"}
	langAlt    = strings.Join(languages, "|")
	reLangName = regexp.MustCompile(`(?i)\b(` + langAlt + `)\b`)
	reLangCue  = regexp.MustCompile(`(?i)\b(fluen\w*|native|bilingual|proficien\w*|business[- ]level|professional[- ]level|working knowledge of|speak\w*|written and (?:spoken|verbal)|spoken and written|verbal and written|mother tongue|language skills|c1|c2|b2)\b`)
	// reLangNot are lines where a language name is not a spoken language:
	// "French Riviera", programming talk, or the ad's own language.
	reLangNot = regexp.MustCompile(`(?i)(english premier|danish pastry|german engineering|chinese wall|spanish inquisition)`)
)

// Tag reads the stated requirements from an ad's title and lines. A
// requirement kind appears once per value; the first sentence wins, with
// essential set if any of its sentences was essential.
func Tag(title string, lines []clean.Line) []Requirement {
	var out []Requirement
	add := func(r Requirement) {
		for i, x := range out {
			if x.Kind == r.Kind && x.Value == r.Value {
				if r.Essential && !x.Essential {
					out[i].Essential = true
					out[i].Quote = r.Quote
				}
				if x.Subject == "" {
					out[i].Subject = r.Subject
				}
				return
			}
		}
		out = append(out, r)
	}
	if rePhD.MatchString(title) {
		add(Requirement{Kind: Degree, Value: "phd", Essential: true, Quote: quote(title)})
	}
	for _, l := range lines {
		for _, s := range sentences(l.Text) {
			for _, r := range tagSentence(l.Heading, s) {
				add(r)
			}
		}
	}
	return out
}

// essential reads whether a sentence under heading states a must-have.
// The heading decides first (a "Nice to have" list is never essential),
// then the sentence's own words; a requirements heading makes it essential.
func essential(heading, s string) bool {
	if reNiceHead.MatchString(heading) || reNiceLine.MatchString(s) {
		return false
	}
	return reMust.MatchString(s) || headings.Classify(heading) == headings.Req || heading == ""
}

var reClauseEnd = regexp.MustCompile(`, |; | but | - | – |\(|\)`)

// clause is the part of s around byte offset at, between commas, "but"
// and brackets: "Bachelor's degree required, with X highly preferred"
// is a required degree and a preferred background.
func clause(s string, at int) string {
	lo, hi := 0, len(s)
	for _, loc := range reClauseEnd.FindAllStringIndex(s, -1) {
		if loc[1] <= at {
			lo = loc[1]
		} else if loc[0] >= at {
			hi = loc[0]
			break
		}
	}
	return s[lo:hi]
}

// essentialAt is essential judged on the clause around the match at loc,
// with the sentence's must-words still counting.
func essentialAt(heading, s string, loc []int) bool {
	if loc == nil {
		return essential(heading, s)
	}
	c := clause(s, loc[0])
	if reNiceLine.MatchString(c) {
		return false
	}
	// "Bachelor's degree required" under "Preferred qualifications": the
	// sentence's own word beats the heading.
	if reNiceHead.MatchString(heading) && !reMust.MatchString(c) {
		return false
	}
	if reNiceLine.MatchString(s) && !reMust.MatchString(c) {
		return false
	}
	return reMust.MatchString(s) || headings.Classify(heading) == headings.Req || heading == ""
}

func tagSentence(heading, s string) []Requirement {
	var out []Requirement
	ess := essential(heading, s)
	q := quote(s)
	put := func(kind, value, subject string, e bool) {
		out = append(out, Requirement{Kind: kind, Value: value, Subject: subject, Essential: e, Quote: q})
	}

	if reNoExp.MatchString(s) {
		put(Years, "0", "", true)
	} else if m := reYears.FindStringSubmatch(s); m != nil {
		if n := atoi(m[1]); n > 0 && n <= 20 {
			// "or equivalent experience" softens a degree, not a years ask.
			put(Years, strconv.Itoa(n), "", ess)
		}
	}

	if !reDegreeNot.MatchString(s) {
		// The lowest level named wins: "Bachelor's, Master's or PhD" asks
		// for a bachelor's.
		level, loc := "", []int(nil)
		switch {
		case reBachelor.MatchString(s):
			level, loc = "bachelor", reBachelor.FindStringIndex(s)
		case reMaster.MatchString(s):
			level, loc = "master", reMaster.FindStringIndex(s)
		case rePhD.MatchString(s):
			level, loc = "phd", rePhD.FindStringIndex(s)
		case reDegree.MatchString(s) && degreeAsk(s):
			level, loc = "degree", reDegree.FindStringIndex(s)
		}
		if level != "" {
			subj := ""
			if m := reSubjectIn.FindStringSubmatch(s); m != nil {
				subj = tidySubject(m[1])
			} else if m := reSubjectPre.FindStringSubmatch(s); m != nil {
				subj = tidySubject(m[1])
			}
			put(Degree, level, subj, essentialAt(heading, s, loc) && !reEquiv.MatchString(s))
		}
	}

	if m := reClass.FindStringSubmatch(s); m != nil && reClassCtx.MatchString(s) {
		put(DegreeClass, classValue(m[1]), "", ess)
	}

	if m := reGradWin.FindStringSubmatch(s); m != nil {
		v := m[2]
		if m[3] != "" && m[3] != m[2] {
			v = m[2] + "-" + m[3]
		}
		put(GradWindow, v, "", ess)
	}

	if m := reRightWork.FindStringSubmatch(s); m != nil {
		place := strings.ToLower(strings.TrimSpace(m[1] + m[2]))
		put(RightToWork, country(place), "", true)
	}
	if reNoSponsor.MatchString(s) && !reExport.MatchString(s) {
		put(Sponsorship, "none", "", true)
	}
	if m := reClearance.FindStringSubmatch(s); m != nil {
		put(Clearance, clearanceValue(s), "", essentialAt(heading, s, reClearance.FindStringIndex(s)))
		_ = m
	}
	if m := reNationality.FindStringSubmatch(s); m != nil && !reExport.MatchString(s) && !reNatNot.MatchString(s) {
		put(Nationality, nationalityValue(m[1]), "", true)
	}

	if reLangCue.MatchString(s) && !reLangNot.MatchString(s) {
		for _, m := range reLangName.FindAllString(s, -1) {
			l := strings.ToLower(m)
			if l == "scandinavian" {
				l = "nordic"
			}
			put(Language, l, "", ess)
		}
	}
	return out
}

// degreeAsk reports a bare "degree" sentence that asks for one ("degree in",
// "a degree", "degree-level"), not one that mentions graduates in passing.
var reDegreeAsk = regexp.MustCompile(`(?i)(an? ([\w:.-]+ ){0,3}degree|degree (in|level|or)|degree-level|university degree|relevant degree|stem degree|have (\w+ ){0,2}degree|hold (\w+ ){0,2}degree|graduate of)`)

func degreeAsk(s string) bool { return reDegreeAsk.MatchString(s) }

func tidySubject(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.TrimSuffix(s, ",")
	s = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(s), " or"))
	s = strings.TrimSpace(strings.TrimSuffix(s, " and"))
	if len(s) > 80 {
		s = s[:80]
	}
	return s
}

func classValue(s string) string {
	l := strings.ToLower(s)
	switch {
	case strings.HasPrefix(l, "first") || strings.HasPrefix(l, "1st"):
		return "first"
	case strings.Contains(l, "upper") || strings.HasPrefix(l, "2:1") || strings.HasPrefix(l, "2.1") || strings.HasPrefix(l, "2:i") || strings.HasPrefix(l, "2.i"):
		return "2:1"
	}
	return "2:2"
}

var (
	reClassCtx = regexp.MustCompile(`(?i)\b(degree|honours|hons|graduat\w*|bsc|msc|beng|meng|ba)\b`)
	// US export-control notices ("without sponsorship for an export
	// license", "must be US persons") are about licences, not visas.
	reExport = regexp.MustCompile(`(?i)export (licen[cs]e|control)|u\.?s\.? persons`)
	// reNatNot: "UK National Cyber Security Centre", "for non-UK nationals".
	reNatNot = regexp.MustCompile(`(?i)national (cyber|insurance|grid|health|security|crime|audit|trust|minimum|living)|non[- ](uk|eu|british|us)\b|out of (the )?eu`)
	reTS     = regexp.MustCompile(`(?i)ts/sci|top secret`)
	reDV     = regexp.MustCompile(`(?i)\bdv\b|developed vetting`)
	reSC     = regexp.MustCompile(`(?i)\bsc\b|security check`)
	reBPSS   = regexp.MustCompile(`(?i)\bbpss\b`)
	reCTC    = regexp.MustCompile(`(?i)\bctc\b|counter terrorist`)
)

// clearanceValue names the highest clearance a sentence mentions.
func clearanceValue(s string) string {
	switch {
	case reTS.MatchString(s):
		return "ts"
	case reDV.MatchString(s):
		return "dv"
	case reSC.MatchString(s):
		return "sc"
	case reCTC.MatchString(s):
		return "ctc"
	case reBPSS.MatchString(s):
		return "bpss"
	}
	return "security"
}

func nationalityValue(s string) string {
	l := strings.ToLower(s)
	switch {
	case strings.Contains(l, "british") || strings.Contains(l, "uk") || strings.Contains(l, "united kingdom"):
		return "british"
	case strings.Contains(l, "eu"):
		return "eu"
	}
	return "us"
}

// country maps the place a right-to-work line names to a short code; ""
// when it names none (the ad's own country is meant).
func country(p string) string {
	p = strings.TrimSuffix(p, ".")
	switch p {
	case "":
		return ""
	case "uk", "u.k", "united kingdom", "britain", "great britain", "england", "london":
		return "gb"
	case "us", "u.s", "usa", "united states", "u.s.a":
		return "us"
	case "eu", "european union", "europe", "eea":
		return "eu"
	}
	if f := strings.Fields(p); len(f) > 0 {
		return f[0]
	}
	return p
}

func atoi(s string) int {
	if n, ok := wordNums[strings.ToLower(s)]; ok {
		return n
	}
	n, _ := strconv.Atoi(s)
	return n
}

var reSentence = regexp.MustCompile(`[.!?;](\s+|$)`)

// sentences splits a line at sentence ends, so a quote is one sentence and
// "preferred" in one sentence does not soften the next.
func sentences(line string) []string {
	var out []string
	last := 0
	for _, loc := range reSentence.FindAllStringIndex(line, -1) {
		// Keep "e.g. " and "2.1" together: a split needs a letter after it.
		if loc[1] < len(line) && !isUpper(line[loc[1]]) {
			continue
		}
		if s := strings.TrimSpace(line[last:loc[1]]); s != "" {
			out = append(out, s)
		}
		last = loc[1]
	}
	if s := strings.TrimSpace(line[last:]); s != "" {
		out = append(out, s)
	}
	return out
}

func isUpper(b byte) bool { return b >= 'A' && b <= 'Z' }

func quote(s string) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) > maxQuote {
		return string(r[:maxQuote-1]) + "…"
	}
	return string(r)
}
