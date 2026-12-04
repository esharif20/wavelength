package mail_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/mail"
	"github.com/esharif20/wavelength/services/api/internal/store"
)

// fakeModel answers with a fixed Answer and counts calls.
type fakeModel struct {
	mu    sync.Mutex
	a     mail.Answer
	err   error
	calls int
}

func (f *fakeModel) Name() string { return "gemini-3.1-flash-lite" }
func (f *fakeModel) Read(_ context.Context, _ mail.Mail) (mail.Answer, mail.Usage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	return f.a, mail.Usage{In: 900, Out: 120}, f.err
}

type pub struct{ msgs [][]byte }

func (p *pub) Publish(_ context.Context, b []byte) error { p.msgs = append(p.msgs, b); return nil }

type rig struct {
	env
	c      *mail.Consumer
	recs   *mail.MemRecords
	budget *mail.MemBudget
	model  *fakeModel
	topic  *pub
	acct   string
	tok    string
}

func newRig(t *testing.T) rig { t.Helper(); return newRigWith(t, nil) }

// newRigWith lets a test add to the routes (the server-side calendar writer, say).
func newRigWith(t *testing.T, more func(*mail.Routes)) rig {
	t.Helper()
	recs, budget, model, topic := &mail.MemRecords{}, &mail.MemBudget{}, &fakeModel{}, &pub{}
	var c *mail.Consumer
	v := newEnvWith(t, true, func(r *mail.Routes) {
		c = &mail.Consumer{Records: recs, Apps: r.Accounts.(mail.Apps), Model: model, Budget: budget, DailyCalls: 2, Ceiling: 5_000_000, MaxOutput: 1024}
		r.Consumer, r.Topic, r.Calendar = c, topic, r.Accounts.(mail.Calendar)
		if more != nil {
			more(r)
		}
	})
	c.Now = v.e.Clock.Now
	v.e.Core.MailDelete = recs.DeleteAll
	a := v.add(t, "rig")
	return rig{v, c, recs, budget, model, topic, a.Account.ID, a.Token}
}

var sent = time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)

func msg(id, from, subject, text string) mail.Message {
	return mail.Message{UID: "alice", AccountID: "acct1", Mail: mail.Mail{MessageID: id, From: from, Subject: subject, Date: sent, Text: text}}
}

func (r rig) handle(t *testing.T, m mail.Message) mail.Record {
	t.Helper()
	if m.AccountID == "acct1" {
		m.AccountID = r.acct
	}
	rec, err := r.c.Handle(context.Background(), m)
	if err != nil {
		t.Fatalf("%s: %v", m.Mail.MessageID, err)
	}
	return rec
}

func (r rig) app(t *testing.T, id string) store.Application {
	t.Helper()
	a, err := r.e.Store.GetApplication(context.Background(), id)
	if err != nil {
		t.Fatalf("app %s: %v", id, err)
	}
	return a
}

func (r rig) putApp(company, title, state string) string {
	a := store.Application{ID: store.UserDocID("alice", "ev-"+company), UID: "alice", EventID: "ev-" + company, State: state,
		Event: store.DeliveryEvent{Company: company, Title: title}, UpdatedAt: sent}
	_ = r.e.Store.PutApplication(context.Background(), a)
	return a.ID
}

func TestRulesSettledMailMovesTheMatchingApplicationOnce(t *testing.T) {
	r := newRig(t)
	id := r.putApp("Globex Ltd", "Graduate Engineer", "applied")
	rec := r.handle(t, msg("m1", "HackerRank <support-noreply@hackerrank.com>", "Globex invited you to a test",
		"Hi. Globex has invited you to complete the assessment. Please complete it within 7 days. Start: https://www.hackerrank.com/tests/abc123 SECRET-BODY"))
	if rec.Status != "applied" || rec.ApplicationID != id || rec.Verdict.By != "rules" {
		t.Fatalf("record %+v", rec)
	}
	a := r.app(t, id)
	n := a.Mail
	if a.State != "assessment" || n == nil || n.Platform != "HackerRank" || !n.DeadlineFound || n.LinkHost != "www.hackerrank.com" {
		t.Fatalf("app %+v note %+v", a, n)
	}
	if want := time.Date(2026, 12, 10, 23, 59, 0, 0, time.UTC); !n.Deadline.Equal(want) || !strings.Contains(n.DeadlineSentence, "within 7 days") {
		t.Errorf("deadline %v %q", n.Deadline, n.DeadlineSentence)
	}
	if r.model.calls != 0 {
		t.Error("rules-settled mail reached the model")
	}
	// Redelivery changes nothing.
	_ = r.e.Store.PutApplication(context.Background(), func() store.Application { a.State = "interview"; return a }())
	r.handle(t, msg("m1", "HackerRank <support-noreply@hackerrank.com>", "Globex invited you to a test", "x"))
	if r.app(t, id).State != "interview" {
		t.Error("a redelivered message was applied again")
	}
	// Mail from the company's own domain never moves it unconfirmed.
	rec = r.handle(t, msg("m2", "Globex Careers <careers@globex.com>", "Application received", "Thank you for applying to Globex."))
	if rec.Status != "proposal" || rec.Reason != "sender" || r.app(t, id).State != "interview" {
		t.Errorf("company-domain mail %+v state %s", rec, r.app(t, id).State)
	}
	// A known sender's reminder at the same state only updates the note.
	rec = r.handle(t, msg("m3", "HackerRank <support-noreply@hackerrank.com>", "Globex reminder: assessment", "Please complete the assessment by 14 December."))
	if rec.Status != "proposal" || rec.Reason != "state" {
		t.Errorf("assessment mail onto an interview %+v", rec)
	}
}

func TestNoMatchCreatesAnApplicationFromEmailOnceConfirmed(t *testing.T) {
	r := newRig(t)
	rec := r.handle(t, msg("m1", "Initech via Lever <no-reply@hire.lever.co>", "Thanks for applying", "Thanks for applying to Initech. We will review it."))
	if rec.Status != "proposal" || rec.Reason != "no_match" {
		t.Fatalf("no match %+v", rec)
	}
	if w := r.do("POST", "/mail/proposals/"+rec.ID+"/confirm", nil, alice); w.Code != 204 {
		t.Fatalf("confirm %d %s", w.Code, w.Body)
	}
	rec, _ = r.recs.Get(context.Background(), rec.ID)
	a := r.app(t, rec.ApplicationID)
	if !a.FromEmail || a.State != "applied" || a.Event.Company != "Initech" || a.AppliedAt == nil || a.Mail.DeadlineFound {
		t.Fatalf("from email %+v", a)
	}
	// A second mail about Initech finds the same application.
	rec2 := r.handle(t, msg("m2", "Initech via Lever <no-reply@hire.lever.co>", "Interview invitation", "We would like to invite you to interview."))
	if rec2.ApplicationID != rec.ApplicationID || r.app(t, rec.ApplicationID).State != "interview" {
		t.Errorf("second mail %+v", rec2)
	}
}

func TestOutcomesAreProposalsUntilTheOwnerConfirms(t *testing.T) {
	r := newRig(t)
	id := r.putApp("Hooli", "SWE", "interview")
	rec := r.handle(t, msg("m1", "Hooli Careers <careers@hooli.com>", "Your application to Hooli", "Thank you for applying. We regret to inform you we will not be progressing."))
	if rec.Status != "proposal" || rec.Reason != "outcome" || rec.ApplicationID != id {
		t.Fatalf("rejection %+v", rec)
	}
	if a := r.app(t, id); a.Outcome != nil || a.State != "interview" {
		t.Fatal("a rejection was applied without the owner")
	}
	w := r.do("GET", "/mail/proposals", nil, alice)
	var pv mail.ProposalsView
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &pv) != nil || len(pv.Proposals) != 1 || pv.Proposals[0].Label != "rejected" || *pv.Proposals[0].ApplicationID != id {
		t.Fatalf("proposals %d %s", w.Code, w.Body)
	}
	if w := r.do("POST", "/mail/proposals/"+rec.ID+"/confirm", nil, map[string]string{"X-Dev-User": "eve"}); w.Code != 403 {
		t.Errorf("not allowlisted: %d", w.Code)
	}
	if w := r.do("POST", "/mail/proposals/"+rec.ID+"/confirm", nil, alice); w.Code != 204 {
		t.Fatalf("confirm %d %s", w.Code, w.Body)
	}
	if a := r.app(t, id); a.Outcome == nil || *a.Outcome != "rejected" || a.State != "interview" {
		t.Fatalf("confirmed %+v", a)
	}
	if w := r.do("POST", "/mail/proposals/"+rec.ID+"/dismiss", nil, alice); w.Code != 409 {
		t.Errorf("decide twice: %d", w.Code)
	}
	// Dismiss leaves the application alone.
	rec = r.handle(t, msg("m2", "Hooli Careers <careers@hooli.com>", "Your offer letter", "We are delighted to offer you the role."))
	if w := r.do("POST", "/mail/proposals/"+rec.ID+"/dismiss", nil, alice); w.Code != 204 {
		t.Fatal(w.Code)
	}
	if a := r.app(t, id); *a.Outcome != "rejected" {
		t.Error("dismiss changed the application")
	}
	if w := r.do("POST", "/mail/proposals/nope/confirm", nil, alice); w.Code != 404 {
		t.Errorf("unknown proposal: %d", w.Code)
	}
}

func TestTheModelReadsWhatRulesCannotWithinItsOwnDailyCap(t *testing.T) {
	r := newRig(t)
	id := r.putApp("Wonka", "Analyst", "applied")
	text := "Hi Sam. Thanks for your time so far. We would love to chat on Tuesday 8 December at 2pm. SECRET-BODY"
	r.model.a = mail.Answer{Label: "interview", Company: "Wonka", Sentence: "We would love to chat on Tuesday 8 December at 2pm", EventStart: "2026-12-08T14:00:00",
		EventStartSentence: "We would love to chat on Tuesday 8 December at 2pm", Confidence: "high"}
	rec := r.handle(t, msg("m1", "Wonka <careers@wonka.com>", "Next steps", text))
	if rec.Status != "proposal" || rec.Reason != "model" || rec.Verdict.By != "model" || r.app(t, id).State != "applied" {
		t.Fatalf("model verdict %+v", rec)
	}
	if w := r.do("POST", "/mail/proposals/"+rec.ID+"/confirm", nil, alice); w.Code != 204 || r.app(t, id).State != "interview" {
		t.Fatalf("confirm %d %s", w.Code, w.Body)
	}
	if es := r.app(t, id).Mail.EventStart; es == nil || !es.Equal(time.Date(2026, 12, 8, 14, 0, 0, 0, time.UTC)) {
		t.Errorf("event start %v", es)
	}
	if r.budget.Calls["mail_2026-12-03"] != 1 || r.budget.Spent["gemini_month_2026-12"] <= 0 {
		t.Errorf("budget %+v %+v", r.budget.Calls, r.budget.Spent)
	}
	// Invented sentences make it a proposal; a label outside the enum is dropped.
	r.model.a = mail.Answer{Label: "interview", Company: "Wonka", Sentence: "You are hired!", Confidence: "high"}
	if rec := r.handle(t, msg("m2", "Wonka <careers@wonka.com>", "Next steps", text)); rec.Status != "proposal" || rec.Verdict.Confidence != "low" {
		t.Errorf("unquoted sentence %+v", rec)
	}
	// The daily cap (2) is spent: no third call, the mail waits as unsettled.
	if rec := r.handle(t, msg("m3", "Wonka <careers@wonka.com>", "Next steps", text)); rec.Status != "unsettled" || rec.Reason != "daily_budget" || r.model.calls != 2 {
		t.Errorf("over cap %+v calls %d", rec, r.model.calls)
	}
	r.budget.Calls["mail_2026-12-03"] = 0
	r.model.a = mail.Answer{Label: "hired", Company: "Wonka", Sentence: "We would love to chat", Confidence: "high"}
	if rec := r.handle(t, msg("m4", "Wonka <careers@wonka.com>", "Next steps", text)); rec.Status != "unsettled" || rec.Reason != "model_invalid" {
		t.Errorf("bad enum %+v", rec)
	}
	r.model.err = errors.New("boom")
	if rec := r.handle(t, msg("m5", "Wonka <careers@wonka.com>", "Next steps", text)); rec.Status != "unsettled" || rec.Reason != "model_failed" {
		t.Errorf("model error %+v", rec)
	}
	// A monthly ceiling already spent refuses too.
	r.budget.Calls["mail_2026-12-03"] = 0
	r.budget.Spent["gemini_month_2026-12"] = 5_000_000
	if rec := r.handle(t, msg("m6", "Wonka <careers@wonka.com>", "Next steps", text)); rec.Reason != "monthly_budget" {
		t.Errorf("ceiling %+v", rec)
	}
	w := r.do("GET", "/mail/proposals", nil, alice)
	var pv mail.ProposalsView
	_ = json.Unmarshal(w.Body.Bytes(), &pv)
	if len(pv.Unsettled) != 4 {
		t.Errorf("unsettled listed %d", len(pv.Unsettled))
	}
}

func TestLiveMailGoesThroughTheTopicAndNothingKeepsTheText(t *testing.T) {
	r := newRig(t)
	acct := r.add(t, "uni")
	post := func(m map[string]string) int {
		b, _ := json.Marshal(m)
		return r.do("POST", "/mail/events", b, map[string]string{mail.TokenHeader: acct.Token}).Code
	}
	if c := post(map[string]string{"message_id": "m0", "from": "Mum <mum@example.org>", "subject": "Sunday lunch", "text": "SECRET-BODY"}); c != 200 || len(r.topic.msgs) != 0 {
		t.Fatalf("non-recruiting mail: %d, published %d", c, len(r.topic.msgs))
	}
	if c := post(map[string]string{"message_id": "m1", "from": "Acme <careers@acme.com>", "subject": "Application received", "text": "Thank you for applying. SECRET-BODY"}); c != 202 || len(r.topic.msgs) != 1 {
		t.Fatalf("live post: %d", c)
	}
	// The push endpoint settles it.
	env, _ := json.Marshal(map[string]any{"message": map[string]any{"data": base64.StdEncoding.EncodeToString(r.topic.msgs[0]), "messageId": "p1"}})
	if w := r.do("POST", "/push/mail", env, nil); w.Code != 204 {
		t.Fatalf("push %d", w.Code)
	}
	if w := r.do("POST", "/push/mail", []byte(`{"message":{"data":"!!"}}`), nil); w.Code != 204 {
		t.Errorf("malformed push %d", w.Code)
	}
	all := r.recs.All()
	if len(all) != 1 || all[0].AccountID != acct.Account.ID || all[0].Status != "proposal" || all[0].SenderDomain != "acme.com" {
		t.Fatalf("records %+v", all)
	}
	apps, _ := r.e.Store.ListApplications(context.Background(), "alice")
	if strings.Contains(fmt.Sprintf("%+v %+v", all, apps), "SECRET") || strings.Contains(fmt.Sprintf("%+v", all), "Application received") {
		t.Fatal("mail text or subject kept")
	}
	// DELETE /profile removes the records.
	if w := r.do("DELETE", "/profile", nil, alice); w.Code != 204 {
		t.Fatal(w.Code)
	}
	if len(r.recs.All()) != 0 {
		t.Error("records outlived the profile")
	}
}

// "Start reading": a copy still in counting mode sends the dry-run header,
// and once the owner sets its account live the api reads those posts. A
// repeated post or a push redelivery makes one record, and the resend list
// still names what the model could not read.
func TestALiveAccountReadsItsDryRunPostsOnce(t *testing.T) {
	r := newRig(t)
	acct := r.add(t, "uni")
	dry := map[string]string{mail.TokenHeader: acct.Token, mail.DryRunHeader: "1"}
	post := func(id string) *httptest.ResponseRecorder {
		b, _ := json.Marshal(map[string]string{"message_id": id, "from": "Wonka <careers@wonka.com>", "subject": "Next steps", "text": wonkaText})
		return r.do("POST", "/mail/events", b, dry)
	}
	if w := post("m1"); w.Code != 200 || len(r.topic.msgs) != 0 {
		t.Fatalf("counting only: %d, published %d", w.Code, len(r.topic.msgs))
	}
	live := func(on bool) {
		b, _ := json.Marshal(map[string]bool{"live": on})
		if w := r.do("PATCH", "/email-ingest/accounts/"+acct.Account.ID, b, alice); w.Code != 200 || strings.Contains(w.Body.String(), `"live":true`) != on {
			t.Fatalf("live %v: %d %s", on, w.Code, w.Body)
		}
	}
	live(true)
	for range 2 {
		if w := post("m2"); w.Code != 202 {
			t.Fatalf("live dry post: %d %s", w.Code, w.Body)
		}
	}
	if len(r.topic.msgs) != 2 {
		t.Fatalf("published %d", len(r.topic.msgs))
	}
	r.model.err = errors.New("boom")
	for i, b := range r.topic.msgs {
		env, _ := json.Marshal(map[string]any{"message": map[string]any{"data": base64.StdEncoding.EncodeToString(b), "messageId": fmt.Sprint("p", i)}})
		if w := r.do("POST", "/push/mail", env, nil); w.Code != 204 {
			t.Fatalf("push %d", w.Code)
		}
	}
	if all := r.recs.All(); len(all) != 1 || all[0].MessageID != "m2" || all[0].AccountID != acct.Account.ID {
		t.Fatalf("records %+v", all)
	}
	var out struct {
		MessageIDs []string `json:"message_ids"`
	}
	if w := r.do("GET", "/mail/retry", nil, map[string]string{mail.TokenHeader: acct.Token}); json.Unmarshal(w.Body.Bytes(), &out) != nil || len(out.MessageIDs) != 1 {
		t.Fatalf("retry %d %s", w.Code, w.Body)
	}
	for _, a := range r.list(t).Accounts {
		if a.ID == acct.Account.ID && (a.DryRun == nil || a.DryRun.Received != 1) {
			t.Errorf("live posts changed the dry count: %+v", a.DryRun)
		}
	}
	live(false)
	if w := post("m3"); w.Code != 200 || len(r.topic.msgs) != 2 {
		t.Errorf("back to counting: %d, published %d", w.Code, len(r.topic.msgs))
	}
}
