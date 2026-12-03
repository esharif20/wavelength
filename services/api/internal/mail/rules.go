package mail

import (
	"regexp"
	"strings"
	"time"
	"unicode"
)

// Labels a recruiting mail can get. The model's answer is checked against
// this set; anything else is dropped.
const (
	LabelApplied    = "applied"
	LabelAssessment = "assessment"
	LabelInterview  = "interview"
	LabelOffer      = "offer"
	LabelRejected   = "rejected"
	LabelIgnore     = "ignore"
)

// Labels is the enum, in the order the UI lists them.
var Labels = []string{LabelApplied, LabelAssessment, LabelInterview, LabelOffer, LabelRejected, LabelIgnore}

// ValidLabel reports whether l is in the enum.
func ValidLabel(l string) bool {
	for _, x := range Labels {
		if x == l {
			return true
		}
	}
	return false
}

// Mail is one recruiting email as the script posts it. Text is the plain
// body, cut by the script; it lives only for the length of a request or a
// Pub/Sub message and is never stored or logged.
type Mail struct {
	MessageID string    `json:"message_id"`
	From      string    `json:"from"`
	Subject   string    `json:"subject"`
	Date      time.Time `json:"date"`
	Text      string    `json:"text"`
}

// Verdict is what rules or the model made of a mail. Sentence is the one
// sentence quoted back to the owner as evidence.
type Verdict struct {
	Label    string `json:"label" firestore:"label"`
	Company  string `json:"company,omitempty" firestore:"company,omitempty"`
	Role     string `json:"role,omitempty" firestore:"role,omitempty"`
	Platform string `json:"platform,omitempty" firestore:"platform,omitempty"`
	Sentence string `json:"sentence,omitempty" firestore:"sentence,omitempty"`
	// By is "rules" or "model".
	By string `json:"by" firestore:"by"`
	// Confidence is "high" or "low"; low always becomes a proposal.
	Confidence string `json:"confidence" firestore:"confidence"`
}

// Platforms maps assessment-platform sender domains to their names.
var Platforms = map[string]string{
	"hackerrank.com":  "HackerRank",
	"codesignal.com":  "CodeSignal",
	"codility.com":    "Codility",
	"hirevue.com":     "HireVue",
	"pymetrics.ai":    "Pymetrics",
	"pymetrics.com":   "Pymetrics",
	"harver.com":      "Harver",
	"testgorilla.com": "TestGorilla",
	"mettl.com":       "Mettl",
}

// atsDomains send mail on a company's behalf: the company is in the display
// name or the subject, never the domain.
var atsDomains = []string{"greenhouse.io", "greenhouse-mail.io", "lever.co", "ashbyhq.com", "workable.com", "workablemail.com", "myworkday.com", "smartrecruiters.com", "oleeo.com", "tal.net", "docusign.net"}

// freemail domains say nothing about the company.
var freemail = map[string]bool{"gmail.com": true, "googlemail.com": true, "outlook.com": true, "hotmail.com": true, "yahoo.com": true, "icloud.com": true, "linkedin.com": true}

// phrases per label, lower case, matched against subject + body.
var phrases = map[string][]string{
	LabelOffer: {"pleased to offer", "offer of employment", "job offer", "offer letter", "extend an offer", "delighted to offer"},
	LabelRejected: {"not to move forward", "not be moving forward", "not moving forward with your application", "will not be progressing",
		"not progress your application", "not be progressing", "decided to pursue other candidates", "pursue other candidates",
		"regret to inform", "were unsuccessful", "been unsuccessful", "position has been filled", "hiring freeze", "not been selected",
		"not selected to move forward", "decided not to proceed"},
	LabelInterview: {"invite you to interview", "invitation to interview", "interview invitation", "schedule an interview",
		"schedule a call", "book a time", "your availability", "phone screen", "recruiter screen", "first round", "final round",
		"assessment centre", "assessment center", "invite you to an interview", "invited to interview"},
	LabelAssessment: {"online assessment", "coding challenge", "coding assessment", "technical assessment", "complete the assessment",
		"complete your assessment", "online test", "video interview", "situational judgement", "numerical reasoning",
		"game-based assessment", "take-home", "complete the test", "invited to complete"},
	LabelApplied: {"thank you for applying", "thanks for applying", "application received", "received your application",
		"application has been submitted", "application submitted", "thank you for your application", "thanks for your application",
		"application has been received", "confirmation of your application", "successfully submitted", "thank you for your interest"},
}

// done marks a platform's receipt for a finished assessment, not an invite.
var done = []string{"thank you for completing", "you have completed", "successfully completed", "results are", "your score"}

// Rules settles a mail without a model when the evidence is plain: one
// label's phrases (or an assessment platform's domain) and a company. ok is
// false when they conflict or say nothing, which leaves the mail to the
// model.
func Rules(m Mail) (v Verdict, ok bool) {
	if !Prefilter(m.From, m.Subject) {
		return Verdict{Label: LabelIgnore, By: "rules", Confidence: "high"}, true
	}
	name, domain := senderParts(m.From)
	subj, body := strings.ToLower(m.Subject), strings.ToLower(m.Text)
	all := subj + "\n" + body
	hits := map[string]string{}
	for _, l := range Labels {
		for _, p := range phrases[l] {
			if strings.Contains(all, p) {
				hits[l] = p
				break
			}
		}
	}
	platform := platformOf(domain)
	if platform != "" {
		for _, p := range done {
			if strings.Contains(all, p) {
				return Verdict{Label: LabelIgnore, Platform: platform, By: "rules", Confidence: "high"}, true
			}
		}
	}
	label := ""
	switch {
	case len(hits) == 1:
		for l := range hits {
			label = l
		}
	case len(hits) == 2 && hits[LabelRejected] != "" && hits[LabelApplied] != "":
		// "Thank you for applying ... unfortunately we will not be
		// progressing" is the usual rejection.
		label = LabelRejected
	case len(hits) == 2 && hits[LabelApplied] != "" && hits[LabelAssessment] != "":
		// A confirmation that also asks for the test is an assessment.
		label = LabelAssessment
	case platform != "" && hits[LabelOffer] == "" && hits[LabelRejected] == "":
		label = LabelAssessment
	}
	if label == "" {
		return Verdict{Platform: platform}, false
	}
	if label == LabelAssessment && platform == "" {
		platform = platformInText(body)
	}
	company := companyOf(name, domain, m.Subject)
	if company == "" {
		return Verdict{Label: label, Platform: platform}, false
	}
	return Verdict{Label: label, Company: company, Platform: platform, Sentence: Sentence(m.Text, m.Subject, hits[label]), By: "rules", Confidence: "high"}, true
}

func platformOf(domain string) string {
	for d, n := range Platforms {
		if domain == d || strings.HasSuffix(domain, "."+d) {
			return n
		}
	}
	return ""
}

func platformInText(body string) string {
	for d, n := range Platforms {
		if strings.Contains(body, d+"/") {
			return n
		}
	}
	return ""
}

func isATS(domain string) bool {
	for _, d := range atsDomains {
		if domain == d || strings.HasSuffix(domain, "."+d) {
			return true
		}
	}
	return false
}

var subjectCompany = []*regexp.Regexp{
	regexp.MustCompile(`(?i)(?:applying|application|applied|interest)\s+(?:to|at|with)\s+([A-Z][\w&.\- ]{1,40}?)(?:\s*[!.,:|\-–]|\s+for\b|\s+has\b|\s+was\b|$)`),
	regexp.MustCompile(`(?i)^([A-Z][\w&.\- ]{1,40}?)\s*[|:\-–]\s`),
	regexp.MustCompile(`^([A-Z][\w&.\- ]{1,40}?)\s+(?:has\s+)?(?:invited|would like|wants)\b`),
	regexp.MustCompile(`(?i)\bfrom\s+([A-Z][\w&.\- ]{1,40}?)(?:\s*[!.,:|\-–]|$)`),
}

// viaName strips the ATS part of a display name: "Acme via Greenhouse",
// "Acme Recruiting", "Acme Talent Team" all give "Acme".
var viaName = regexp.MustCompile(`(?i)\s+(?:via|@|at)\s+\S.*$|\s+(?:recruiting|recruitment|careers|talent(?:\s+acquisition)?(?:\s+team)?|hiring(?:\s+team)?|team|hr|jobs|early careers)$`)

var noCompany = map[string]bool{"": true, "recruiting": true, "recruitment": true, "careers": true, "talent": true, "hiring team": true, "hr": true, "jobs": true, "team": true, "no-reply": true, "noreply": true, "notifications": true, "greenhouse": true, "lever": true, "workday": true, "ashby": true, "workable": true, "smartrecruiters": true}

// companyOf finds the company a mail is about. An ATS sends for the company
// named in its display name or subject; a company's own domain names it
// (its display name is often a person); freemail names nothing.
func companyOf(name, domain, subject string) string {
	n := strings.TrimSpace(viaName.ReplaceAllString(name, ""))
	if noCompany[strings.ToLower(n)] || platformOf(domain) != "" {
		n = ""
	}
	fromSubject := func() string {
		for _, re := range subjectCompany {
			if m := re.FindStringSubmatch(subject); m != nil {
				c := strings.TrimSpace(m[1])
				if !noCompany[strings.ToLower(c)] && !strings.EqualFold(c, "your") {
					return c
				}
			}
		}
		return ""
	}
	if domain == "" || freemail[domain] || isATS(domain) || platformOf(domain) != "" {
		if n != "" && !freemail[domain] {
			return n
		}
		return fromSubject()
	}
	core := domainCore(domain)
	if n != "" && strings.Contains(strings.ToLower(strings.ReplaceAll(n, " ", "")), strings.ToLower(core)) {
		return n
	}
	r := []rune(core)
	r[0] = unicode.ToUpper(r[0])
	return string(r)
}

// domainCore is the registrable name of a domain: "umbrella" for
// mail.umbrella.co.uk.
func domainCore(domain string) string {
	parts := strings.Split(domain, ".")
	if len(parts) < 2 {
		return domain
	}
	core := parts[len(parts)-2]
	if len(parts) >= 3 && (core == "co" || core == "ac" || core == "org" || core == "com") && len(parts[len(parts)-1]) == 2 {
		core = parts[len(parts)-3]
	}
	return core
}

var sentenceEnd = regexp.MustCompile(`[.!?]\s+|\n+`)

const maxSentence = 240

// Sentence is the first sentence of text containing phrase (the subject
// when the body has none), trimmed for display. It is the only text from a
// mail that is ever stored.
func Sentence(text, subject, phrase string) string {
	phrase = strings.ToLower(phrase)
	if phrase != "" {
		for _, s := range sentenceEnd.Split(text, -1) {
			if strings.Contains(strings.ToLower(s), phrase) {
				return clip(strings.Join(strings.Fields(s), " "))
			}
		}
	}
	return clip(strings.Join(strings.Fields(subject), " "))
}

func clip(s string) string {
	r := []rune(s)
	if len(r) <= maxSentence {
		return s
	}
	return string(r[:maxSentence-1]) + "…"
}
