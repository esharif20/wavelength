package mail_test

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/googleid"
	"github.com/esharif20/wavelength/services/api/internal/mail"
	"github.com/esharif20/wavelength/services/api/internal/store"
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
	v.e.Core.IDTokens = &googleid.Verifier{CertsURL: srv.URL, HTTP: srv.Client(), Now: v.e.Clock.Now}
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

func bearer(tok string) map[string]string { return map[string]string{"Authorization": "Bearer " + tok} }

// pair is the script's setup call: its ID token and the code it logged.
func (v env) pair(tok, code string) int {
	b, _ := json.Marshal(map[string]string{"code": code})
	return v.do("POST", "/email-ingest/pair", b, bearer(tok)).Code
}

// approve is the owner entering the code in Connections.
func (v env) approve(id, code string) int {
	b, _ := json.Marshal(map[string]string{"code": code})
	return v.do("POST", "/email-ingest/accounts/"+id+"/pair", b, alice).Code
}

func (v env) dry(hdr map[string]string) int {
	b, _ := json.Marshal(mail.Mail{MessageID: "m1", From: "HackerRank <support@hackerrank.com>", Subject: "Globex invited you to a test", Text: "Complete the assessment within 7 days.", Date: sent})
	h := map[string]string{mail.DryRunHeader: "1"}
	for k, x := range hdr {
		h[k] = x
	}
	return v.do("POST", "/mail/events", b, h).Code
}

const audA, audB = "copy-a.apps.googleusercontent.com", "copy-b.apps.googleusercontent.com"

func withAud(a string) func(map[string]any) { return func(c map[string]any) { c["aud"] = a } }

// Pair by approval: the script asks with its ID token and a code it logs;
// the owner types that code in Connections; only then does that script's
// aud (its Cloud project's client) work, together with the address.
func TestPairByApproval(t *testing.T) {
	v := newRig(t).env // the rig's first account is a token account; ours is second
	is := newIDIssuer(t, v)
	a, code := v.addAddress(t, "Personal", " alice.owner@GMAIL.com ")
	if code != 201 || a.Token != "" || a.Account.Address != "alice.owner@gmail.com" {
		t.Fatalf("keyless add: %d %+v", code, a)
	}
	id := a.Account.ID
	tokA := is.token(withAud(audA))

	// Not paired yet: refused, and nothing is counted.
	if c := v.dry(bearer(tokA)); c != 401 {
		t.Fatalf("before pairing: %d", c)
	}
	if c := v.approve(id, "482193"); c != 404 {
		t.Fatalf("approve with nothing pending: %d", c)
	}
	if c := v.pair(tokA, "48219"); c != 400 {
		t.Fatalf("5-digit code: %d", c)
	}
	if c := v.pair(tokA, "482193"); c != 202 {
		t.Fatalf("pair: %d", c)
	}
	l := v.list(t)
	if l.Accounts[1].Pairing == nil || l.Accounts[1].PairedAt != nil {
		t.Fatalf("pending not shown: %+v", l.Accounts[1])
	}
	if raw := v.do("GET", "/email-ingest/accounts", nil, alice).Body.String(); strings.Contains(raw, audA) || strings.Contains(raw, "482193") {
		t.Fatalf("aud or code leaked to the page: %s", raw)
	}
	if c := v.dry(bearer(tokA)); c != 401 {
		t.Fatalf("pending is not paired: %d", c)
	}
	if c := v.approve(id, "111111"); c != 400 {
		t.Fatalf("wrong code: %d", c)
	}
	if c := v.approve(id, "482193"); c != 200 {
		t.Fatalf("approve: %d", c)
	}

	if c := v.dry(bearer(tokA)); c != 200 {
		t.Fatalf("paired: %d", c)
	}
	if l := v.list(t); l.Accounts[1].DryRun == nil || l.Accounts[1].DryRun.Received != 1 || l.Accounts[1].LastReceivedAt == nil || l.Accounts[1].PairedAt == nil {
		t.Fatalf("not counted against the account: %+v", l.Accounts[1])
	}
	refused := map[string]string{
		"another copy's aud": is.token(withAud(audB)),
		"wrong email":        is.token(func(c map[string]any) { c["aud"] = audA; c["email"] = "someone.else@gmail.com" }),
		"expired":            is.token(func(c map[string]any) { c["aud"] = audA; c["exp"] = is.now().Add(-time.Hour).Unix() }),
		"unverified":         is.token(func(c map[string]any) { c["aud"] = audA; c["email_verified"] = false }),
		"not a token":        "abc.def.ghi",
	}
	for name, tok := range refused {
		if c := v.dry(bearer(tok)); c != 401 {
			t.Errorf("%s: %d, want 401", name, c)
		}
	}
	if c := v.do("GET", "/mail/retry", nil, bearer(tokA)).Code; c != 200 {
		t.Errorf("retry: %d", c)
	}

	// Re-pair from another copy replaces the bound aud once approved.
	tokB := is.token(withAud(audB))
	if c := v.pair(tokB, "777001"); c != 202 {
		t.Fatal(c)
	}
	if c := v.dry(bearer(tokA)); c != 200 {
		t.Fatalf("old copy stops before approval: %d", c)
	}
	if c := v.approve(id, "777001"); c != 200 {
		t.Fatal(c)
	}
	if c, d := v.dry(bearer(tokA)), v.dry(bearer(tokB)); c != 401 || d != 200 {
		t.Fatalf("after re-pair: old %d new %d", c, d)
	}
}

func TestPairingExpiresAndLimitsTries(t *testing.T) {
	v := newEnvWith(t, true, nil)
	is := newIDIssuer(t, v)
	a, _ := v.addAddress(t, "Personal", "alice.owner@gmail.com")
	tok := is.token(withAud(audA))
	if c := v.pair(tok, "123456"); c != 202 {
		t.Fatal(c)
	}
	v.e.Clock.Add(16 * time.Minute)
	if c := v.approve(a.Account.ID, "123456"); c != 404 {
		t.Fatalf("expired pairing approved: %d", c)
	}
	tok = is.token(withAud(audA))
	if c := v.pair(tok, "123456"); c != 202 {
		t.Fatal(c)
	}
	for i := range 5 {
		if c := v.approve(a.Account.ID, "000000"); c != 400 && !(i == 4 && c == 409) {
			t.Fatalf("try %d: %d", i, c)
		}
	}
	if c := v.approve(a.Account.ID, "123456"); c != 404 {
		t.Fatalf("right code after 5 wrong tries: %d", c)
	}
	// A script can ask at most 5 times in 15 minutes per address.
	codes := []int{}
	for range 6 {
		codes = append(codes, v.pair(tok, "123456"))
	}
	if codes[len(codes)-1] != 429 {
		t.Fatalf("pair requests not limited: %v", codes)
	}
}

func TestPairNeedsARegisteredAddressOnOneProfile(t *testing.T) {
	v := newEnvWith(t, true, nil)
	is := newIDIssuer(t, v)
	if c := v.pair(is.token(withAud(audA)), "123456"); c != 401 {
		t.Fatalf("unregistered address: %d", c)
	}
	v.addAddress(t, "Personal", "alice.owner@gmail.com")
	// Another profile also lists the address (the race the claim doc stops):
	// a token for it is refused rather than routed to either.
	ctx := context.Background()
	_ = v.e.Store.PutProfile(ctx, store.Profile{UID: "bob", EmailIngestAddresses: []string{"alice.owner@gmail.com"},
		EmailAccounts: []store.EmailAccount{{ID: "b1", Address: "alice.owner@gmail.com"}}})
	if c := v.pair(is.token(withAud(audA)), "123456"); c != 401 {
		t.Fatalf("two profiles match: %d", c)
	}
}

func TestKeysUnavailableIs503(t *testing.T) {
	v := newEnvWith(t, true, nil)
	is := newIDIssuer(t, v)
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(500) }))
	t.Cleanup(down.Close)
	v.e.Core.IDTokens = &googleid.Verifier{CertsURL: down.URL, HTTP: down.Client(), Now: v.e.Clock.Now}
	if c := v.dry(bearer(is.token(withAud(audA)))); c != 503 {
		t.Fatalf("keys down: %d", c)
	}
}

func TestScriptRoutesAreRateLimited(t *testing.T) {
	v := newEnvWith(t, true, nil)
	last := 0
	for range 400 {
		last = v.dry(bearer("abc.def.ghi"))
	}
	if last != 429 {
		t.Fatalf("script route not limited: %d", last)
	}
}

func TestAddressClaimIsReleasedOnDelete(t *testing.T) {
	v := newEnvWith(t, true, nil)
	a, _ := v.addAddress(t, "Personal", "alice.owner@gmail.com")
	ctx := context.Background()
	if owner, err := v.e.Store.EmailAddressOwner(ctx, "alice.owner@gmail.com"); err != nil || owner != "alice" {
		t.Fatalf("claim: %q %v", owner, err)
	}
	if w := v.do("DELETE", "/email-ingest/accounts/"+a.Account.ID, nil, alice); w.Code != 204 {
		t.Fatal(w.Code)
	}
	if _, err := v.e.Store.EmailAddressOwner(ctx, "alice.owner@gmail.com"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("claim kept after delete: %v", err)
	}
	// Adding it twice keeps the claim; deleting the profile frees it.
	v.addAddress(t, "Personal", "alice.owner@gmail.com")
	if _, c := v.addAddress(t, "Again", "alice.owner@gmail.com"); c != 409 {
		t.Fatal(c)
	}
	if owner, _ := v.e.Store.EmailAddressOwner(ctx, "alice.owner@gmail.com"); owner != "alice" {
		t.Fatalf("duplicate add dropped the claim: %q", owner)
	}
	if err := v.e.Core.DeleteProfile(ctx, "alice"); err != nil {
		t.Fatal(err)
	}
	if _, err := v.e.Store.EmailAddressOwner(ctx, "alice.owner@gmail.com"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("claim kept after profile delete: %v", err)
	}
}

func TestTokenAccountsStillWorkAndBearerNeedsAVerifier(t *testing.T) {
	v := newEnvWith(t, true, nil)
	tokAcct := v.add(t, "Old script")
	if c := v.dry(map[string]string{mail.TokenHeader: tokAcct.Token}); c != 200 {
		t.Fatalf("token fallback: %d", c)
	}
	v.e.Core.IDTokens = nil
	if c := v.dry(bearer("abc.def.ghi")); c != 401 {
		t.Fatalf("bearer without verifier: %d", c)
	}
}
