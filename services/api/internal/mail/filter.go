// Package mail turns recruiting email into application updates (JR-70).
// Bodies arrive in the request, are read for rules and the model, and are
// never stored or logged: only the extracted fields, the Gmail message id
// and one quoted sentence are kept.
package mail

import (
	"net/mail"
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
	"invitation to",
	"recruiting screen",
	"recruitment screen",
	"round",
	"scheduling",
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
	"pymetrics",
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
// Gmail; the api applies it again so nothing else is ever read.
func Prefilter(from, subject string) bool {
	f, s := strings.ToLower(from), strings.ToLower(subject)
	for _, t := range ExcludeSubjects {
		if strings.Contains(s, t) {
			return false
		}
	}
	for _, t := range ExcludeSenders {
		if strings.Contains(f, t) {
			return false
		}
	}
	for _, t := range SenderTerms {
		if strings.Contains(f, t) {
			return true
		}
	}
	for _, t := range SubjectTerms {
		if wildcard(s, t) {
			return true
		}
	}
	return false
}

// wildcard reports whether s contains pattern, where "*" in pattern
// matches any run of characters.
func wildcard(s, pattern string) bool {
	parts := strings.Split(pattern, "*")
	i := strings.Index(s, parts[0])
	if i < 0 {
		return false
	}
	s = s[i+len(parts[0]):]
	for _, p := range parts[1:] {
		j := strings.Index(s, p)
		if j < 0 {
			return false
		}
		s = s[j+len(p):]
	}
	return true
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
