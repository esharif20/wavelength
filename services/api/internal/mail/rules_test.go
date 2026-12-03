package mail

import "testing"

// All mail here is synthetic: invented companies, senders and wording.
func TestRulesSettlePlainMailAndLeaveConflictsToTheModel(t *testing.T) {
	cases := []struct {
		name, from, subject, text string
		ok                        bool
		label, company, platform  string
	}{
		{"ats confirmation", "Acme Recruiting <no-reply@greenhouse.io>", "Thank you for applying to Acme", "We received your application for Graduate Engineer.", true, LabelApplied, "Acme", ""},
		{"ats via", "Initech via Lever <no-reply@hire.lever.co>", "Your application", "Thanks for applying to Initech.", true, LabelApplied, "Initech", ""},
		{"platform invite", "HackerRank <support-noreply@hackerrank.com>", "Globex invited you to a test", "Please complete the assessment within 7 days.", true, LabelAssessment, "Globex", "HackerRank"},
		{"platform receipt", "Codility <no-reply@codility.com>", "Globex test", "Thank you for completing the test.", true, LabelIgnore, "", "Codility"},
		{"company domain interview", "Sam Lee <sam@umbrella.co.uk>", "Interview invitation", "We would like to invite you to interview on Friday.", true, LabelInterview, "Umbrella", ""},
		{"rejection after thanks", "Hooli Careers <careers@hooli.com>", "Your application to Hooli", "Thank you for applying. We regret to inform you we will not be progressing.", true, LabelRejected, "Hooli", ""},
		{"assessment link in a confirmation", "Vandelay <careers@vandelay.com>", "Application received", "Thank you for applying. Next, complete the coding challenge at https://www.hackerrank.com/test/abc", true, LabelAssessment, "Vandelay", "HackerRank"},
		{"not recruiting mail", "Mum <mum@example.org>", "Sunday lunch", "See you then", true, LabelIgnore, "", ""},
		{"job alert", "LinkedIn <jobalerts-noreply@linkedin.com>", "New jobs for you", "", true, LabelIgnore, "", ""},
		{"conflict", "Wonka <careers@wonka.com>", "Update on your application", "We regret to inform you... but we invite you to interview.", false, "", "", ""},
		{"no evidence", "Wonka <careers@wonka.com>", "Next steps", "Please reply to this email.", false, "", "", ""},
		{"no company", "Recruiting <no-reply@greenhouse.io>", "Next steps", "Thank you for applying.", false, LabelApplied, "", ""},
		{"offer needs no rival", "Acme <careers@acme.com>", "Your offer letter", "We are delighted to offer you the role.", true, LabelOffer, "Acme", ""},
	}
	for _, c := range cases {
		v, ok := Rules(Mail{From: c.from, Subject: c.subject, Text: c.text})
		if ok != c.ok || v.Label != c.label || v.Company != c.company || v.Platform != c.platform {
			t.Errorf("%s: ok=%v %+v", c.name, ok, v)
		}
		if ok && v.Label != LabelIgnore && (v.Sentence == "" || v.By != "rules") {
			t.Errorf("%s: no sentence or source %+v", c.name, v)
		}
	}
}

func TestSentenceQuotesTheEvidenceOnly(t *testing.T) {
	s := Sentence("Hello Sam. Please complete the assessment by 12 December. Private stuff here.", "subj", "complete the assessment")
	if s != "Please complete the assessment by 12 December" {
		t.Fatalf("%q", s)
	}
	if Sentence("nothing", "Subject line", "absent") != "Subject line" {
		t.Fatal("fallback")
	}
}
