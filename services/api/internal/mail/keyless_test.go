package mail_test

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/googleid"
	"github.com/esharif20/wavelength/services/api/internal/mail"
)

// Option A (keyless setup): the script sends its Google ID token as Bearer;
// the api maps the token's verified email to a registered account.

const scriptAud = "1234-script.apps.googleusercontent.com"

type idIssuer struct {
	key *rsa.PrivateKey
	now func() time.Time
}

func newIDIssuer(t *testing.T, v env) idIssuer {
	t.Helper()
	k, _ := rsa.GenerateKey(rand.Reader, 2048)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b64 := func(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []any{map[string]any{"kty": "RSA", "kid": "k1", "n": b64(k.N.Bytes()), "e": b64(big.NewInt(int64(k.E)).Bytes())}}})
	}))
	t.Cleanup(srv.Close)
	v.e.Core.IDTokens = &googleid.Verifier{Audiences: []string{scriptAud}, CertsURL: srv.URL, HTTP: srv.Client(), Now: v.e.Clock.Now}
	return idIssuer{k, v.e.Clock.Now}
}

func (is idIssuer) token(mod func(map[string]any)) string {
	now := is.now()
	c := map[string]any{"iss": "https://accounts.google.com", "aud": scriptAud, "sub": "1088", "email": "Alice.Owner@gmail.com",
		"email_verified": true, "iat": now.Add(-time.Minute).Unix(), "exp": now.Add(59 * time.Minute).Unix()}
	if mod != nil {
		mod(c)
	}
	h, _ := json.Marshal(map[string]string{"alg": "RS256", "kid": "k1"})
	p, _ := json.Marshal(c)
	in := base64.RawURLEncoding.EncodeToString(h) + "." + base64.RawURLEncoding.EncodeToString(p)
	sum := sha256.Sum256([]byte(in))
	sig, _ := rsa.SignPKCS1v15(rand.Reader, is.key, crypto.SHA256, sum[:])
	return in + "." + base64.RawURLEncoding.EncodeToString(sig)
}

func (v env) addAddress(t *testing.T, label, address string) (added, int) {
	t.Helper()
	b, _ := json.Marshal(map[string]string{"label": label, "address": address})
	w := v.do("POST", "/email-ingest/accounts", b, alice)
	var a added
	_ = json.Unmarshal(w.Body.Bytes(), &a)
	return a, w.Code
}

func TestKeylessAccountTakesAGoogleIDToken(t *testing.T) {
	v := newRig(t).env // the rig's first account is a token account; ours is second
	is := newIDIssuer(t, v)
	a, code := v.addAddress(t, "Personal", " alice.owner@GMAIL.com ")
	if code != 201 || a.Token != "" || a.Account.Address != "alice.owner@gmail.com" {
		t.Fatalf("keyless add: %d %+v", code, a)
	}
	if _, code := v.addAddress(t, "Again", "alice.owner@gmail.com"); code != 409 {
		t.Fatalf("same address twice: %d", code)
	}
	if _, code := v.addAddress(t, "Bad", "not an address"); code != 400 {
		t.Fatalf("bad address: %d", code)
	}

	post := func(tok string) int {
		t.Helper()
		b, _ := json.Marshal(mail.Mail{MessageID: "m1", From: "HackerRank <support@hackerrank.com>", Subject: "Globex invited you to a test", Text: "Complete the assessment within 7 days.", Date: sent})
		return v.do("POST", "/mail/events", b, map[string]string{"Authorization": "Bearer " + tok, mail.DryRunHeader: "1"}).Code
	}
	if c := post(is.token(nil)); c != 200 {
		t.Fatalf("valid token: %d", c)
	}
	l := v.list(t)
	if l.Accounts[1].DryRun == nil || l.Accounts[1].DryRun.Received != 1 || l.Accounts[1].LastReceivedAt == nil {
		t.Fatalf("not counted against the account: %+v", l.Accounts[1])
	}

	refused := map[string]string{
		"wrong audience": is.token(func(c map[string]any) { c["aud"] = "other.apps.googleusercontent.com" }),
		"wrong email":    is.token(func(c map[string]any) { c["email"] = "someone.else@gmail.com" }),
		"expired":        is.token(func(c map[string]any) { c["exp"] = is.now().Add(-time.Hour).Unix() }),
		"unverified":     is.token(func(c map[string]any) { c["email_verified"] = false }),
		"not a token":    "abc.def.ghi",
	}
	for name, tok := range refused {
		if c := post(tok); c != 401 {
			t.Errorf("%s: %d, want 401", name, c)
		}
	}
	if l := v.list(t); l.Accounts[1].DryRun.Received != 1 {
		t.Fatalf("a refused post was counted: %+v", l.Accounts[1].DryRun)
	}

	// The other script endpoints take the same Bearer.
	if c := v.do("GET", "/mail/retry", nil, map[string]string{"Authorization": "Bearer " + is.token(nil)}).Code; c != 200 {
		t.Errorf("retry: %d", c)
	}
	if c := v.do("GET", "/mail/retry", nil, map[string]string{"Authorization": "Bearer " + is.token(func(c map[string]any) { c["aud"] = "x" })}).Code; c != 401 {
		t.Errorf("retry wrong aud: %d", c)
	}
}

func TestTokenAccountsStillWorkAndBearerNeedsAVerifier(t *testing.T) {
	v := newEnvWith(t, true, nil)
	tokAcct := v.add(t, "Old script")
	b, _ := json.Marshal(mail.Mail{MessageID: "m1", From: "a@b.com", Subject: "hi", Text: "x", Date: sent})
	if c := v.do("POST", "/mail/events", b, map[string]string{mail.TokenHeader: tokAcct.Token, mail.DryRunHeader: "1"}).Code; c != 200 {
		t.Fatalf("token fallback: %d", c)
	}
	// No verifier configured (no client id): a Bearer is refused, never trusted.
	if c := v.do("POST", "/mail/events", b, map[string]string{"Authorization": "Bearer abc.def.ghi", mail.DryRunHeader: "1"}).Code; c != 401 {
		t.Fatalf("bearer without verifier: %d", c)
	}
	// A token account has no address, so no ID token can ever map to it.
	is := newIDIssuer(t, v)
	if c := v.do("POST", "/mail/events", b, map[string]string{"Authorization": "Bearer " + is.token(func(c map[string]any) { c["email"] = "" })}).Code; c != 401 {
		t.Fatalf("empty email: %d", c)
	}
	_ = context.Background()
}
