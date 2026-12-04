package mail_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/esharif20/wavelength/services/api/internal/auth"
	"github.com/esharif20/wavelength/services/api/internal/emailingest"
	"github.com/esharif20/wavelength/services/api/internal/httpapi"
	"github.com/esharif20/wavelength/services/api/internal/mail"
	"github.com/esharif20/wavelength/services/api/internal/store"
	"github.com/esharif20/wavelength/services/api/internal/testutil"
)

type env struct {
	e *testutil.Env
	h http.Handler
}

var alice = map[string]string{"X-Dev-User": "alice"}

func newEnv(t *testing.T, cv bool) env { return newEnvWith(t, cv, nil) }

func newEnvWith(t *testing.T, cv bool, wire func(*mail.Routes)) env {
	t.Helper()
	e := testutil.New()
	signer := &auth.Signer{Key: []byte("0123456789abcdef0123456789abcdef")}
	srv := &httpapi.Server{Core: e.Core, Lab: e.Lab, Faults: e.Faults, Sandbox: signer, Limits: &auth.Limiter{Now: e.Clock.Now},
		Auth: &auth.Authenticator{Mode: "dev", Users: e.Store, Sandbox: signer, Now: e.Clock.Now}, Origins: []string{"*"}}
	_ = e.Store.PutUser(context.Background(), "alice", store.User{Allowlisted: true})
	_ = e.Store.PutUser(context.Background(), "eve", store.User{Allowlisted: false})
	rt := &mail.Routes{Accounts: e.Core, Now: e.Clock.Now}
	if wire != nil {
		wire(rt)
	}
	srv.Extra = append(srv.Extra,
		(&emailingest.Routes{Svc: &emailingest.Service{Events: e.Events, Now: e.Clock.Now}, Tokens: e.Core}).Register,
		rt.Register)
	v := env{e, srv.Handler()}
	if cv {
		b, _ := json.Marshal(map[string]string{"tex": "\\documentclass{article}"})
		if w := v.do("POST", "/profile/cv", b, alice); w.Code != 200 {
			t.Fatalf("cv: %d %s", w.Code, w.Body)
		}
	}
	return v
}

func (v env) do(method, path string, body []byte, hdr map[string]string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, bytes.NewReader(body))
	for k, x := range hdr {
		r.Header.Set(k, x)
	}
	w := httptest.NewRecorder()
	v.h.ServeHTTP(w, r)
	return w
}

type added struct {
	Account store.EmailAccount
	Token   string
}

func (v env) add(t *testing.T, label string) added {
	t.Helper()
	b, _ := json.Marshal(map[string]string{"label": label})
	w := v.do("POST", "/email-ingest/accounts", b, alice)
	var a added
	if w.Code != 201 || json.Unmarshal(w.Body.Bytes(), &a) != nil || len(a.Token) < 40 {
		t.Fatalf("add %q: %d %s", label, w.Code, w.Body)
	}
	return a
}

func (v env) list(t *testing.T) mail.AccountsView {
	t.Helper()
	w := v.do("GET", "/email-ingest/accounts", nil, alice)
	var l mail.AccountsView
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &l) != nil {
		t.Fatalf("list: %d %s", w.Code, w.Body)
	}
	return l
}

func TestAccountsNeedAnAllowlistedOwnerWithAProfile(t *testing.T) {
	v := newEnv(t, false)
	for _, c := range []struct {
		hdr  map[string]string
		want int
	}{{nil, 401}, {map[string]string{"X-Dev-User": "eve"}, 403}, {alice, 404}} {
		if w := v.do("GET", "/email-ingest/accounts", nil, c.hdr); w.Code != c.want {
			t.Errorf("%v: %d", c.hdr, w.Code)
		}
		if w := v.do("POST", "/email-ingest/accounts", []byte(`{}`), c.hdr); w.Code != c.want {
			t.Errorf("POST %v: %d", c.hdr, w.Code)
		}
	}
}

func TestUpToThreeLabelledAccountsEachWithItsOwnToken(t *testing.T) {
	v := newEnv(t, true)
	if l := v.list(t); len(l.Accounts) != 0 || l.Max != 3 {
		t.Fatalf("empty list %+v", l)
	}
	uni := v.add(t, "  uni  ")
	personal := v.add(t, "personal")
	third := v.add(t, "")
	if uni.Account.Label != "uni" || third.Account.Label != "Gmail 3" {
		t.Errorf("labels %q %q", uni.Account.Label, third.Account.Label)
	}
	if !uni.Account.Calendar || personal.Account.Calendar {
		t.Error("the first account should make calendar events, the others not")
	}
	b, _ := json.Marshal(map[string]string{"label": "fourth"})
	if w := v.do("POST", "/email-ingest/accounts", b, alice); w.Code != 409 || !strings.Contains(w.Body.String(), `"limit"`) {
		t.Fatalf("fourth account: %d %s", w.Code, w.Body)
	}
	long, _ := json.Marshal(map[string]string{"label": strings.Repeat("x", 41)})
	if w := v.do("PATCH", "/email-ingest/accounts/"+uni.Account.ID, long, alice); w.Code != 400 {
		t.Errorf("long label: %d", w.Code)
	}

	// Each token names its own account; none is stored in the clear or shown.
	p, _ := v.e.Store.GetProfile(context.Background(), "alice")
	if len(p.EmailIngestTokenHashes) != 3 || !p.EmailIngestOn {
		t.Fatalf("index fields %+v", p.EmailIngestTokenHashes)
	}
	list := v.do("GET", "/email-ingest/accounts", nil, alice).Body.String()
	for _, a := range []added{uni, personal, third} {
		if strings.Contains(list, a.Token) {
			t.Fatal("token in the list")
		}
		for _, h := range p.EmailIngestTokenHashes {
			if strings.Contains(list, h) || h == a.Token {
				t.Fatal("hash in the list, or a token stored in the clear")
			}
		}
		uid, id, err := v.e.Core.EmailIngestAccount(context.Background(), a.Token)
		if err != nil || uid != "alice" || id != a.Account.ID {
			t.Errorf("token for %s gave %s %s %v", a.Account.Label, uid, id, err)
		}
	}

	// Calendar moves to one chosen account; it cannot be switched off alone.
	if w := v.do("PATCH", "/email-ingest/accounts/"+personal.Account.ID, []byte(`{"calendar":true,"label":"home"}`), alice); w.Code != 200 {
		t.Fatalf("patch: %d %s", w.Code, w.Body)
	}
	if w := v.do("PATCH", "/email-ingest/accounts/"+personal.Account.ID, []byte(`{"calendar":false}`), alice); w.Code != 400 {
		t.Errorf("calendar off: %d", w.Code)
	}
	cal := func() []string {
		var out []string
		for _, a := range v.list(t).Accounts {
			if a.Calendar {
				out = append(out, a.Label)
			}
		}
		return out
	}
	if c := cal(); len(c) != 1 || c[0] != "home" {
		t.Fatalf("calendar accounts %v", c)
	}

	// Rotate one: only its old token stops working.
	w := v.do("POST", "/email-ingest/accounts/"+uni.Account.ID+"/token", nil, alice)
	var rot struct{ Token string }
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &rot) != nil || rot.Token == uni.Token {
		t.Fatalf("rotate: %d %s", w.Code, w.Body)
	}
	if _, _, err := v.e.Core.EmailIngestAccount(context.Background(), uni.Token); err == nil {
		t.Error("old token still works")
	}
	if _, _, err := v.e.Core.EmailIngestAccount(context.Background(), personal.Token); err != nil {
		t.Error("rotating one account broke another")
	}

	// Deleting the calendar account hands the role to the oldest left.
	if w := v.do("DELETE", "/email-ingest/accounts/"+personal.Account.ID, nil, alice); w.Code != 204 {
		t.Fatalf("delete: %d", w.Code)
	}
	if w := v.do("DELETE", "/email-ingest/accounts/"+personal.Account.ID, nil, alice); w.Code != 404 {
		t.Errorf("delete twice: %d", w.Code)
	}
	if _, _, err := v.e.Core.EmailIngestAccount(context.Background(), personal.Token); err == nil {
		t.Error("deleted account's token still works")
	}
	if c := cal(); len(c) != 1 || c[0] != "uni" {
		t.Fatalf("calendar after delete %v", c)
	}

	// DELETE /profile leaves no working token.
	if w := v.do("DELETE", "/profile", nil, alice); w.Code != 204 {
		t.Fatalf("delete profile: %d", w.Code)
	}
	if _, _, err := v.e.Core.EmailIngestAccount(context.Background(), third.Token); err == nil {
		t.Error("token works after DELETE /profile")
	}
}

func TestAJR34TokenBecomesTheFirstAccountAndKeepsWorking(t *testing.T) {
	v := newEnv(t, true)
	// A profile from before JR-70: one token hash, no account list.
	tok, err := v.e.Core.NewEmailIngestToken(context.Background(), "alice")
	if err != nil {
		t.Fatal(err)
	}
	p, _ := v.e.Store.GetProfile(context.Background(), "alice")
	p.EmailIngestTokenHash, p.EmailAccounts, p.EmailIngestTokenHashes, p.EmailIngestOn = p.EmailAccounts[0].TokenHash, nil, nil, false
	_ = v.e.Store.PutProfile(context.Background(), p)

	l := v.list(t)
	if len(l.Accounts) != 1 || l.Accounts[0].Label != "Gmail" || !l.Accounts[0].Calendar {
		t.Fatalf("legacy shown as %+v", l.Accounts)
	}
	uid, id, err := v.e.Core.EmailIngestAccount(context.Background(), tok)
	if err != nil || uid != "alice" || id != "jr34" {
		t.Fatalf("legacy token: %s %s %v", uid, id, err)
	}
	p, _ = v.e.Store.GetProfile(context.Background(), "alice")
	if p.EmailIngestTokenHash != "" || len(p.EmailAccounts) != 1 || p.EmailAccounts[0].LastReceivedAt == nil {
		t.Fatalf("not folded: %+v", p.EmailAccounts)
	}
	v.add(t, "second")
	v.add(t, "third")
	if _, _, err := v.e.Core.EmailIngestAccount(context.Background(), tok); err != nil {
		t.Error("legacy token stopped working once more accounts were added")
	}
}

func TestDryRunCountsPerAccountAndKeepsNothingElse(t *testing.T) {
	var logs bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	defer slog.SetDefault(old)

	v := newEnv(t, true)
	uni, home := v.add(t, "uni"), v.add(t, "home")
	post := func(tok string, m map[string]string, dry bool) *httptest.ResponseRecorder {
		b, _ := json.Marshal(m)
		h := map[string]string{mail.TokenHeader: tok}
		if dry {
			h[mail.DryRunHeader] = "1"
		}
		return v.do("POST", "/mail/events", b, h)
	}
	synthetic := []map[string]string{
		{"message_id": "m1", "from": "Acme Recruiting <no-reply@greenhouse.io>", "subject": "Thank you for applying to Acme", "text": "We received your application. SECRET-BODY"},
		{"message_id": "m2", "from": "HackerRank <support-noreply@hackerrank.com>", "subject": "Acme invited you to an assessment", "text": "Acme has invited you to complete the assessment. SECRET-BODY"},
		{"message_id": "m3", "from": "Jo Bloggs <jo@acme.io>", "subject": "Quick question about your interview", "text": "Could you send your availability? SECRET-BODY"},
		{"message_id": "m4", "from": "Mum <mum@example.org>", "subject": "Sunday lunch", "text": "SECRET-BODY"},
		{"message_id": "m5", "from": "Globex <careers@globex.com>", "subject": "Your application", "text": "Thank you for applying. We regret to inform you that the slot moved, but we invite you to interview next week. SECRET-BODY"},
	}
	var last mail.EventResult
	for _, m := range synthetic {
		w := post(uni.Token, m, true)
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &last) != nil {
			t.Fatalf("%s: %d %s", m["message_id"], w.Code, w.Body)
		}
	}
	c := last.DryRun
	if c == nil || c.Received != 5 || c.ByRules+c.NeedsModel != 5 || c.ByRules < 3 {
		t.Fatalf("counts %+v", c)
	}
	if c.ByLabel["applied"] != 1 || c.ByLabel["assessment"] != 1 || c.ByLabel["ignore"] != 1 {
		t.Errorf("by label %+v", c.ByLabel)
	}
	if w := post(home.Token, synthetic[0], true); w.Code != 200 {
		t.Fatal(w.Code)
	}
	l := v.list(t)
	if l.Accounts[0].DryRun.Received != 5 || l.Accounts[1].DryRun.Received != 1 || l.Accounts[0].LastReceivedAt == nil {
		t.Fatalf("per-account %+v / %+v", l.Accounts[0].DryRun, l.Accounts[1].DryRun)
	}

	// Outside a dry run nothing is accepted until the consumer is wired.
	if w := post(uni.Token, synthetic[0], false); w.Code != 409 {
		t.Errorf("live before wiring: %d", w.Code)
	}
	// A live account still only counts while there is nowhere to read mail.
	if w := v.do("PATCH", "/email-ingest/accounts/"+home.Account.ID, []byte(`{"live":true}`), alice); w.Code != 200 {
		t.Fatal(w.Code)
	}
	if w := post(home.Token, synthetic[1], true); w.Code != 200 || v.list(t).Accounts[1].DryRun.Received != 2 {
		t.Errorf("live without a topic: %d", w.Code)
	}
	// Bad input never echoes the mail.
	if w := v.do("POST", "/mail/events", []byte(`{"text": "SECRET-BODY", "message_id": 7}`), map[string]string{mail.TokenHeader: uni.Token, mail.DryRunHeader: "1"}); w.Code != 400 || strings.Contains(w.Body.String(), "SECRET") {
		t.Errorf("bad json: %d %s", w.Code, w.Body)
	}
	if w := post("x", synthetic[0], true); w.Code != 401 {
		t.Errorf("bad token: %d", w.Code)
	}
	if w := v.do("DELETE", "/email-ingest/accounts/"+uni.Account.ID+"/dry-run", nil, alice); w.Code != 204 {
		t.Fatal(w.Code)
	}
	if v.list(t).Accounts[0].DryRun != nil {
		t.Error("reset kept counts")
	}

	p, _ := v.e.Store.GetProfile(context.Background(), "alice")
	if strings.Contains(fmt.Sprintf("%+v", p), "SECRET") || strings.Contains(logs.String(), "SECRET") || strings.Contains(logs.String(), uni.Token) {
		t.Fatal("mail text or token kept or logged")
	}
}
