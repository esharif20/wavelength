package mail_test

// Tests for the JR-70 review (.tsf/review/JR-70.md). All mail is synthetic.

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/core"
	"github.com/esharif20/wavelength/services/api/internal/mail"
)

const wonkaText = "Hi Sam. Thanks for your time so far. We would love to chat on Tuesday 8 December at 2pm. SECRET-BODY"

// P1-1: queued mail for a deleted profile or account reaches neither the
// model nor the store.
func TestQueuedMailForADeletedProfileOrAccountIsDroppedBeforeAnyWork(t *testing.T) {
	r := newRig(t)
	acct := r.add(t, "uni")
	r.model.a = mail.Answer{Label: "interview", Company: "Wonka", Sentence: "We would love to chat", Confidence: "high"}
	m := msg("m1", "Wonka <careers@wonka.com>", "Next steps", wonkaText)
	m.AccountID = "gone-account"
	if _, err := r.c.Handle(context.Background(), m); !errors.Is(err, mail.ErrPermanent) {
		t.Fatalf("unknown account: %v", err)
	}
	m.AccountID = acct.Account.ID
	if w := r.do("DELETE", "/profile", nil, alice); w.Code != 204 {
		t.Fatal(w.Code)
	}
	for _, mm := range []mail.Message{m, msg("m2", "Mum <mum@example.org>", "Sunday lunch", "x")} {
		mm.AccountID = acct.Account.ID
		if _, err := r.c.Handle(context.Background(), mm); !errors.Is(err, mail.ErrPermanent) {
			t.Errorf("%s after delete: %v", mm.Mail.MessageID, err)
		}
	}
	if r.model.calls != 0 || len(r.recs.All()) != 0 {
		t.Fatalf("model calls %d, records %d", r.model.calls, len(r.recs.All()))
	}
}

// P1-2: an interview time needs a quoted sentence that states it.
func TestModelEventStartNeedsAQuotedSentenceThatStatesIt(t *testing.T) {
	r := newRig(t)
	acct := r.add(t, "uni")
	r.putApp("Wonka", "Analyst", "applied")
	for i, c := range []struct {
		a    mail.Answer
		want bool
	}{
		{mail.Answer{Label: "interview", Company: "Wonka", Sentence: "We would love to chat", EventStart: "2026-12-10T10:00:00", Confidence: "high"}, false},
		{mail.Answer{Label: "interview", Company: "Wonka", Sentence: "We would love to chat", EventStart: "2026-12-10T10:00:00", EventStartSentence: "We would love to chat on Tuesday 8 December at 2pm", Confidence: "high"}, false},
		{mail.Answer{Label: "interview", Company: "Wonka", Sentence: "We would love to chat", EventStart: "2026-12-08T14:00:00", EventStartSentence: "We would love to chat on Tuesday 8 December at 2pm", Confidence: "high"}, true},
	} {
		r.model.a = c.a
		delete(r.budget.Calls, "mail_2026-12-03") // the rig's daily cap is 2
		m := msg("m"+string(rune('1'+i)), "Wonka <careers@wonka.com>", "Next steps", wonkaText)
		m.AccountID = acct.Account.ID
		rec := r.handle(t, m)
		if got := rec.Note.EventStart != nil; got != c.want || rec.Status != "proposal" {
			t.Errorf("case %d: event start %v status %s", i, rec.Note.EventStart, rec.Status)
		}
	}
}

// P1-3: nothing the model says moves or creates an application without a
// confirmed proposal; rules auto-move only applied -> assessment|interview
// from a known ATS or platform sender onto an existing application.
func TestOnlyKnownSenderRulesMoveApplicationsUnconfirmed(t *testing.T) {
	r := newRig(t)
	acct := r.add(t, "uni")
	wonka := r.putApp("Wonka", "Analyst", "applied")
	hooli := r.putApp("Hooli", "SWE", "applied")
	globex := r.putApp("Globex", "Engineer", "applied")
	in := func(id string, from, subj, text string) mail.Record {
		m := msg(id, from, subj, text)
		m.AccountID = acct.Account.ID
		return r.handle(t, m)
	}
	r.model.a = mail.Answer{Label: "interview", Company: "Wonka", Sentence: "We would love to chat", Confidence: "high"}
	if rec := in("m1", "Wonka <careers@wonka.com>", "Next steps", wonkaText); rec.Status != "proposal" || r.app(t, wonka).State != "applied" {
		t.Errorf("model high moved it: %+v", rec)
	}
	// Rules, but from the company's own domain: a proposal.
	if rec := in("m2", "Hooli Careers <careers@hooli.com>", "Interview invitation", "We would like to invite you to interview."); rec.Status != "proposal" || r.app(t, hooli).State != "applied" {
		t.Errorf("company-domain rules moved it: %+v", rec)
	}
	// Rules from a known platform onto an applied application: moves.
	if rec := in("m3", "HackerRank <support-noreply@hackerrank.com>", "Globex invited you to a test", "Please complete the assessment within 7 days."); rec.Status != "applied" || r.app(t, globex).State != "assessment" {
		t.Errorf("known sender did not move it: %+v", rec)
	}
	// Rules from a known ATS but no matching application: a proposal, and
	// no application is created until confirmed.
	rec := in("m4", "Initech via Lever <no-reply@hire.lever.co>", "Thanks for applying", "Thanks for applying to Initech.")
	apps, _ := r.e.Store.ListApplications(context.Background(), "alice")
	if rec.Status != "proposal" || len(apps) != 3 {
		t.Fatalf("created without confirm: %+v, %d apps", rec, len(apps))
	}
	if w := r.do("POST", "/mail/proposals/"+rec.ID+"/confirm", nil, alice); w.Code != 204 {
		t.Fatalf("confirm: %d %s", w.Code, w.Body)
	}
	if apps, _ = r.e.Store.ListApplications(context.Background(), "alice"); len(apps) != 4 {
		t.Errorf("confirm did not create: %d", len(apps))
	}
}

// P1-4: an ambiguous proposal lists its candidates; confirm names one.
func TestAmbiguousProposalsConfirmAnExplicitApplication(t *testing.T) {
	r := newRig(t)
	acct := r.add(t, "uni")
	a1 := r.putApp("Acme", "Data Analyst", "applied")
	a2 := r.e.Store
	second := "alice__ev-acme-2"
	ap, _ := a2.GetApplication(context.Background(), a1)
	ap.ID, ap.EventID, ap.Event.Title = second, "ev-acme-2", "Platform Engineer"
	_ = a2.PutApplication(context.Background(), ap)

	m := msg("m1", "Acme Careers <careers@acme.com>", "Your application to Acme", "We regret to inform you we will not be progressing.")
	m.AccountID = acct.Account.ID
	rec := r.handle(t, m)
	if rec.Status != "proposal" || rec.Reason != "ambiguous" || len(rec.Candidates) != 2 {
		t.Fatalf("ambiguous %+v", rec)
	}
	var pv mail.ProposalsView
	_ = json.Unmarshal(r.do("GET", "/mail/proposals", nil, alice).Body.Bytes(), &pv)
	if len(pv.Proposals) != 1 || len(pv.Proposals[0].Candidates) != 2 || pv.Proposals[0].Candidates[0].Title == "" {
		t.Fatalf("view %+v", pv.Proposals)
	}
	path := "/mail/proposals/" + rec.ID + "/confirm"
	if w := r.do("POST", path, nil, alice); w.Code != 400 {
		t.Errorf("confirm without a choice: %d", w.Code)
	}
	if w := r.do("POST", path, []byte(`{"application_id":"alice__other"}`), alice); w.Code != 400 {
		t.Errorf("confirm outside the candidates: %d", w.Code)
	}
	if w := r.do("POST", path, []byte(`{"application_id":"`+second+`"}`), alice); w.Code != 204 {
		t.Fatalf("confirm: %d %s", w.Code, w.Body)
	}
	if a := r.app(t, second); a.Outcome == nil || *a.Outcome != "rejected" {
		t.Error("the chosen application was not updated")
	}
	if a := r.app(t, a1); a.Outcome != nil {
		t.Error("the other application was updated")
	}
}

// P2: the pre-filter matches whole words and the sender's address only.
func TestPrefilterMatchesWholeWordsAndAddressesOnly(t *testing.T) {
	for _, c := range []struct {
		from, subject string
		want          bool
	}{
		{"News <news@example.org>", "Weekly roundup", false},
		{"Clinic <a@hospital.net>", "Your appointment", false},
		{"Portal <x@portal.net>", "Update", false},
		{"greenhouse.io <spam@example.org>", "Hello", false},
		{"Events <e@example.org>", "Invitation to our launch party", false},
		{"Acme <no-reply@greenhouse.io>", "Hello", true},
		{"Acme <x@acme.tal.net>", "Hello", true},
		{"Acme <careers@acme.com>", "Hello", true},
		{"Acme <a@acme.com>", "Final round interview", true},
		{"Acme <a@acme.com>", "Thank you for applying to Acme", true},
		{"Acme <a@acme.com>", "Your application to Acme was successfully submitted", true},
	} {
		if got := mail.Prefilter(c.from, c.subject); got != c.want {
			t.Errorf("%q %q: %v", c.from, c.subject, got)
		}
	}
}

// P2: mail the model could not read yet is listed for the account's script
// to send again; it is not lost.
func TestUnsettledMailIsListedForTheScriptToResend(t *testing.T) {
	r := newRig(t)
	acct := r.add(t, "uni")
	r.model.err = errors.New("boom")
	m := msg("m1", "Wonka <careers@wonka.com>", "Next steps", wonkaText)
	m.AccountID = acct.Account.ID
	if rec := r.handle(t, m); rec.Status != "unsettled" {
		t.Fatal(rec.Status)
	}
	w := r.do("GET", "/mail/retry", nil, map[string]string{mail.TokenHeader: acct.Token})
	var out struct {
		MessageIDs []string `json:"message_ids"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil || len(out.MessageIDs) != 1 || out.MessageIDs[0] != "m1" {
		t.Fatalf("retry %d %s", w.Code, w.Body)
	}
	r.model.err = nil
	r.model.a = mail.Answer{Label: "interview", Company: "Wonka", Sentence: "We would love to chat", Confidence: "high"}
	if rec := r.handle(t, m); rec.Status != "proposal" {
		t.Errorf("resent: %+v", rec)
	}
	_ = json.Unmarshal(r.do("GET", "/mail/retry", nil, map[string]string{mail.TokenHeader: acct.Token}).Body.Bytes(), &out)
	if len(out.MessageIDs) != 0 {
		t.Errorf("still listed %v", out.MessageIDs)
	}
}

type flakyApps struct {
	mail.Apps
	fails int
}

func (f *flakyApps) ApplyMail(ctx context.Context, uid string, u core.MailUpdate, confirm bool) (core.MailResult, error) {
	if f.fails > 0 {
		f.fails--
		return core.MailResult{}, errors.New("firestore unavailable")
	}
	return f.Apps.ApplyMail(ctx, uid, u, confirm)
}

// P2: a redelivery after a transient failure does not call the model again.
func TestTheModelIsCalledOncePerMessage(t *testing.T) {
	r := newRig(t)
	acct := r.add(t, "uni")
	r.c.Apps = &flakyApps{Apps: r.c.Apps, fails: 1}
	r.model.a = mail.Answer{Label: "interview", Company: "Wonka", Sentence: "We would love to chat", Confidence: "high"}
	m := msg("m1", "Wonka <careers@wonka.com>", "Next steps", wonkaText)
	m.AccountID = acct.Account.ID
	if _, err := r.c.Handle(context.Background(), m); err == nil || errors.Is(err, mail.ErrPermanent) {
		t.Fatalf("want a transient error, got %v", err)
	}
	if rec := r.handle(t, m); rec.Status != "proposal" || r.model.calls != 1 {
		t.Fatalf("calls %d, %+v", r.model.calls, rec)
	}
	if strings.Contains(r.recs.All()[0].Verdict.Sentence, "SECRET") {
		t.Fatal("text kept")
	}
}

// P2: the model runs only in the EU multi-region.
func TestVertexRefusesAnyLocationButEU(t *testing.T) {
	for _, loc := range []string{"global", "us-central1", "europe-west1", ""} {
		v := &mail.Vertex{HTTP: nil, Project: "p", Location: loc, Model: "gemini-3.1-flash-lite", MaxOutput: 10}
		if _, _, err := v.Read(context.Background(), mail.Mail{Date: time.Now()}); err == nil {
			t.Errorf("%q accepted", loc)
		}
	}
}
