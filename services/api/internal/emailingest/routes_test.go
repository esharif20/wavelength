package emailingest_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/esharif20/wavelength/services/api/internal/auth"
	"github.com/esharif20/wavelength/services/api/internal/emailingest"
	"github.com/esharif20/wavelength/services/api/internal/httpapi"
	"github.com/esharif20/wavelength/services/api/internal/store"
	"github.com/esharif20/wavelength/services/api/internal/testutil"
)

const sender = "LinkedIn Job Alerts <jobalerts-noreply@linkedin.com>"

type env struct {
	e *testutil.Env
	h http.Handler
}

func newEnv(t *testing.T) env {
	e := testutil.New()
	signer := &auth.Signer{Key: []byte("0123456789abcdef0123456789abcdef")}
	srv := &httpapi.Server{Core: e.Core, Lab: e.Lab, Faults: e.Faults, Sandbox: signer, Limits: &auth.Limiter{Now: e.Clock.Now},
		Auth: &auth.Authenticator{Mode: "dev", Users: e.Store, Sandbox: signer, Now: e.Clock.Now}, Origins: []string{"*"}}
	_ = e.Store.PutUser(context.Background(), "alice", store.User{Allowlisted: true})
	_ = e.Store.PutUser(context.Background(), "eve", store.User{Allowlisted: false})
	svc := &emailingest.Service{Events: e.Events, Now: e.Clock.Now}
	srv.Extra = append(srv.Extra, (&emailingest.Routes{Svc: svc, Tokens: e.Core}).Register)
	return env{e, srv.Handler()}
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

func code(w *httptest.ResponseRecorder) string {
	var e struct{ Code string }
	_ = json.Unmarshal(w.Body.Bytes(), &e)
	return e.Code
}

func TestEmailIngestEndToEnd(t *testing.T) {
	var logs bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	defer slog.SetDefault(old)

	v := newEnv(t)
	alice := map[string]string{"X-Dev-User": "alice"}
	if w := v.do("POST", "/email-ingest/token", nil, alice); w.Code != 404 {
		t.Fatalf("before a CV: %d %s", w.Code, w.Body)
	}
	if w := v.do("POST", "/email-ingest/token", nil, map[string]string{"X-Dev-User": "eve"}); w.Code != 403 {
		t.Fatalf("not allowlisted: %d", w.Code)
	}
	if w := v.do("POST", "/email-ingest/token", nil, nil); w.Code != 401 {
		t.Fatalf("anonymous: %d", w.Code)
	}
	cv, _ := json.Marshal(map[string]string{"tex": "\\documentclass{article}"})
	if w := v.do("POST", "/profile/cv", cv, alice); w.Code != 200 {
		t.Fatalf("cv: %d %s", w.Code, w.Body)
	}
	w := v.do("POST", "/email-ingest/token", nil, alice)
	var tok struct{ Token string }
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &tok) != nil || len(tok.Token) < 40 {
		t.Fatalf("mint: %d %s", w.Code, w.Body)
	}
	p, _ := v.e.Store.GetProfile(context.Background(), "alice")
	if len(p.EmailAccounts) != 1 || p.EmailAccounts[0].TokenHash == "" || strings.Contains(p.EmailAccounts[0].TokenHash, tok.Token) {
		t.Fatal("token stored in the clear, or not at all")
	}
	if w := v.do("GET", "/profile", nil, alice); strings.Contains(w.Body.String(), p.EmailAccounts[0].TokenHash) {
		t.Fatal("hash leaked in GET /profile")
	}

	mail, _ := os.ReadFile("testdata/similar_divs.html")
	hdr := map[string]string{emailingest.TokenHeader: tok.Token, emailingest.FromHeader: sender, "Content-Type": "text/html"}
	w = v.do("POST", "/jobs/email", mail, hdr)
	var res emailingest.Result
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &res) != nil || len(res.Published) != 2 || len(v.e.Events.Msgs) != 2 {
		t.Fatalf("ingest: %d %s", w.Code, w.Body)
	}

	// Wrong sender and a non-alert body: 422 with a code, nothing published,
	// and the body never reaches the logs.
	secret := []byte("<p>Private note SECRET-MARKER from a friend</p>")
	for _, c := range []struct {
		from string
		body []byte
		want string
	}{
		{"Friend <friend@example.org>", mail, "sender_rejected"},
		{sender, secret, "format_unrecognised"},
		{sender, append(bytes.Repeat([]byte(" "), 1<<20), mail...), "too_large"},
	} {
		w := v.do("POST", "/jobs/email", c.body, map[string]string{emailingest.TokenHeader: tok.Token, emailingest.FromHeader: c.from})
		if w.Code != 422 || code(w) != c.want {
			t.Errorf("%s: %d %s", c.want, w.Code, w.Body)
		}
	}
	if len(v.e.Events.Msgs) != 2 {
		t.Fatalf("rejected mail published: %d", len(v.e.Events.Msgs))
	}
	if strings.Contains(logs.String(), "SECRET-MARKER") || strings.Contains(logs.String(), tok.Token) {
		t.Fatal("email body or token in logs")
	}

	// Bad tokens: 401, checked before the body is read.
	for _, bad := range []string{"", "short", strings.Repeat("A", 43)} {
		w := v.do("POST", "/jobs/email", mail, map[string]string{emailingest.TokenHeader: bad, emailingest.FromHeader: sender})
		if w.Code != 401 {
			t.Errorf("token %q: %d", bad, w.Code)
		}
	}
	// Sign-in alone is not enough: the script's token is the credential.
	if w := v.do("POST", "/jobs/email", mail, map[string]string{"X-Dev-User": "alice", emailingest.FromHeader: sender}); w.Code != 401 {
		t.Errorf("signed in, no token: %d", w.Code)
	}

	// Rotate: the old token stops working.
	var tok2 struct{ Token string }
	w = v.do("POST", "/email-ingest/token", nil, alice)
	_ = json.Unmarshal(w.Body.Bytes(), &tok2)
	if w := v.do("POST", "/jobs/email", mail, map[string]string{emailingest.TokenHeader: tok.Token, emailingest.FromHeader: sender}); w.Code != 401 {
		t.Errorf("old token after rotate: %d", w.Code)
	}
	if w := v.do("POST", "/jobs/email", mail, map[string]string{emailingest.TokenHeader: tok2.Token, emailingest.FromHeader: sender}); w.Code != 200 {
		t.Errorf("new token: %d", w.Code)
	}
	// Turn off, then DELETE /profile: both leave no working token.
	if w := v.do("DELETE", "/email-ingest/token", nil, alice); w.Code != 204 {
		t.Fatalf("drop: %d", w.Code)
	}
	if w := v.do("POST", "/jobs/email", mail, map[string]string{emailingest.TokenHeader: tok2.Token, emailingest.FromHeader: sender}); w.Code != 401 {
		t.Errorf("after turn off: %d", w.Code)
	}
	w = v.do("POST", "/email-ingest/token", nil, alice)
	_ = json.Unmarshal(w.Body.Bytes(), &tok2)
	if w := v.do("DELETE", "/profile", nil, alice); w.Code != 204 {
		t.Fatalf("delete profile: %d %s", w.Code, w.Body)
	}
	if w := v.do("POST", "/jobs/email", mail, map[string]string{emailingest.TokenHeader: tok2.Token, emailingest.FromHeader: sender}); w.Code != 401 {
		t.Errorf("after DELETE /profile: %d", w.Code)
	}
}
