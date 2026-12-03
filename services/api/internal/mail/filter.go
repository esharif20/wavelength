// Package mail turns recruiting email into application updates (JR-70).
// Bodies arrive in the request, are read for rules and the model, and are
// never stored or logged: only the extracted fields, the Gmail message id
// and one quoted sentence are kept.
package mail

import (
	"net/mail"
	"regexp"
	"strings"
)

// The pre-filter terms below are adapted from JustAJobApp/jobseeker-analytics
// backend/email_query_filters/applied_email_filter.yaml (MIT licence,
// Copyright (c) JustAJobApp contributors), trimmed of entries for services we
// do not see and extended with UK graduate and assessment-platform terms.
// tools/gmail-linkedin/Code.gs carries the same lists; a test keeps them equal.

// SubjectTerms admit a mail when its subject contains any of them; "*"
// matches any run of characters.
var SubjectTerms = []string{
	"application has been submitted",
	"application received",
	"application submitted",
	"application to * successfully submitted",
	"application was sent",
	"applied to",
	"confirmation of your application",
	"job application confirmation",
	"received your * application",
	"successfully submitted",
	"thank you for applying",
	"thank you for application to",
	"thank you for your application",
	"thank you for your interest",
	"thanks for applying",
	"thanks for your application",
	"thanks for your interest",
	"your application for",
	"your application to",
	"your job application has been received",
	"your recent job application",
	"next step",
	"interview",
	"assessment",
	"online test",
	"coding challenge",
	"invitation to interview",
	"invitation to complete",
	"recruiting screen",
	"recruitment screen",
	"first round",
	"second round",
	"final round",
	"schedule an interview",
	"schedule your interview",
	"offer of employment",
	"job offer",
	"offer letter",
	"update on your application",
	"application update",
	"application status",
}

// SenderTerms admit a mail when its From line contains any of them.
var SenderTerms = []string{
	"careers@",
	"recruiting@",
	"recruitment@",
	"talent@",
	"graduates@",
	"@ashbyhq.com",
	"greenhouse.io",
	"greenhouse-mail.io",
	"smartrecruiters.com",
	"myworkday.com",
	"@hire.lever.co",
	"@lever.co",
	"workablemail.com",
	"@workable.com",
	"@docusign.net",
	"hackerrank.com",
	"codesignal.com",
	"codility.com",
	"hirevue.com",
	"pymetrics.ai",
	"pymetrics.com",
	"harver.com",
	"testgorilla.com",
	"mettl.com",
	"oleeo.com",
	"tal.net",
}

// ExcludeSubjects drop a mail whatever else matched.
var ExcludeSubjects = []string{
	"blog",
	"do you want to finish your application",
	"you have new application updates this week",
	"verify your candidate account",
	"account created",
	"welcome to the",
	"% off",
	"sign in link",
	"matched new opportunities",
	"newsletter",
	"found jobs",
	"jobs for you",
	"job alert",
	"mock interview",
	"mock coding",
	"webinar",
}

// ExcludeSenders drop a mail whatever else matched.
var ExcludeSenders = []string{
	"@groups.io",
	"@mail.beehiiv.com",
	"info@",
	"support@",
	"hi@",
	"member@",
	"hello@",
	"newsletter@",
	"@substack.com",
	"notifications@github.com",
	"messaging-digest-noreply@linkedin.com",
	"jobalerts-noreply@linkedin.com",
	"jobs-listings@linkedin.com",
	"@interviewing.io",
	"huntr.co",
	"hello@tryexponent.com",
}

// Prefilter says whether a mail looks like recruiting mail at all. The
// script applies the same test before posting, so most mail never leaves
// Gmail; the api applies it again so nothing else is ever read. Subject
// terms match whole words; sender terms match the address only (never the
// display name, which the sender chooses):
//   - "careers@"         the address starts with it
//   - "@lever.co"        the domain is it or a subdomain of it
//   - "greenhouse.io"    the same
//   - "a@b.com"          the whole address
func Prefilter(from, subject string) bool {
	addr := address(from)
	s := strings.ToLower(subject)
	for _, re := range excludeSubjectRes {
		if re.MatchString(s) {
			return false
		}
	}
	for _, t := range ExcludeSenders {
		if senderMatch(addr, t) {
			return false
		}
	}
	for _, t := range SenderTerms {
		if senderMatch(addr, t) {
			return true
		}
	}
	for _, re := range subjectRes {
		if re.MatchString(s) {
			return true
		}
	}
	return false
}

var subjectRes, excludeSubjectRes = termRes(SubjectTerms), termRes(ExcludeSubjects)

// termRes compiles each term to a whole-word pattern: "*" matches any run
// of characters, and \b is added only at an edge that is a word character
// ("% off" has none on the left).
func termRes(terms []string) []*regexp.Regexp {
	out := make([]*regexp.Regexp, len(terms))
	for i, t := range terms {
		parts := strings.Split(t, "*")
		for j, p := range parts {
			parts[j] = regexp.QuoteMeta(p)
		}
		re := strings.Join(parts, ".*?")
		if isWord(t[0]) {
			re = `\b` + re
		}
		if isWord(t[len(t)-1]) {
			re += `\b`
		}
		out[i] = regexp.MustCompile(re)
	}
	return out
}

func isWord(b byte) bool {
	return b == '_' || b >= '0' && b <= '9' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z'
}

// address is the lower-case address in a From line.
func address(from string) string {
	if a, err := mail.ParseAddress(from); err == nil {
		return strings.ToLower(a.Address)
	}
	if i, j := strings.LastIndex(from, "<"), strings.LastIndex(from, ">"); i >= 0 && j > i {
		return strings.ToLower(strings.TrimSpace(from[i+1 : j]))
	}
	return strings.ToLower(strings.TrimSpace(from))
}

func senderMatch(addr, t string) bool {
	at := strings.LastIndex(addr, "@")
	if at < 0 {
		return false
	}
	domain := addr[at+1:]
	switch {
	case strings.HasSuffix(t, "@"):
		return strings.HasPrefix(addr, t)
	case strings.HasPrefix(t, "@"):
		t = t[1:]
	case strings.Contains(t, "@"):
		return addr == t
	}
	return domain == t || strings.HasSuffix(domain, "."+t)
}

// senderParts splits a From line into its display name and lower-case
// address domain ("" when unreadable).
func senderParts(from string) (name, domain string) {
	a, err := mail.ParseAddress(from)
	if err != nil {
		if at := strings.LastIndex(from, "@"); at >= 0 {
			return "", strings.Trim(strings.ToLower(from[at+1:]), "> ")
		}
		return "", ""
	}
	at := strings.LastIndex(a.Address, "@")
	return strings.TrimSpace(a.Name), strings.ToLower(a.Address[at+1:])
}
