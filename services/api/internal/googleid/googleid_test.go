package googleid_test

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
)

const aud = "1234-script.apps.googleusercontent.com"

var now = time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)

type issuer struct {
	key, other *rsa.PrivateKey
	srv        *httptest.Server
	fetches    int
}

func newIssuer(t *testing.T) *issuer {
	t.Helper()
	k, _ := rsa.GenerateKey(rand.Reader, 2048)
	o, _ := rsa.GenerateKey(rand.Reader, 2048)
	is := &issuer{key: k, other: o}
	is.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		is.fetches++
		b64 := func(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }
		w.Header().Set("Cache-Control", "public, max-age=3600")
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []any{map[string]any{
			"kty": "RSA", "alg": "RS256", "use": "sig", "kid": "k1",
			"n": b64(k.N.Bytes()), "e": b64(big.NewInt(int64(k.E)).Bytes()),
		}}})
	}))
	t.Cleanup(is.srv.Close)
	return is
}

func (is *issuer) verifier() *googleid.Verifier {
	return &googleid.Verifier{Audiences: []string{aud}, CertsURL: is.srv.URL, HTTP: is.srv.Client(), Now: func() time.Time { return now }}
}

func claims(mod func(map[string]any)) map[string]any {
	c := map[string]any{
		"iss": "https://accounts.google.com", "aud": aud, "sub": "1088", "email": "owner@gmail.com",
		"email_verified": true, "iat": now.Add(-time.Minute).Unix(), "exp": now.Add(59 * time.Minute).Unix(),
	}
	if mod != nil {
		mod(c)
	}
	return c
}

func sign(k *rsa.PrivateKey, kid, alg string, c map[string]any) string {
	h, _ := json.Marshal(map[string]string{"alg": alg, "kid": kid, "typ": "JWT"})
	p, _ := json.Marshal(c)
	in := base64.RawURLEncoding.EncodeToString(h) + "." + base64.RawURLEncoding.EncodeToString(p)
	sum := sha256.Sum256([]byte(in))
	sig, _ := rsa.SignPKCS1v15(rand.Reader, k, crypto.SHA256, sum[:])
	return in + "." + base64.RawURLEncoding.EncodeToString(sig)
}

func TestValidTokenGivesTheEmail(t *testing.T) {
	is := newIssuer(t)
	c, err := is.verifier().Verify(context.Background(), sign(is.key, "k1", "RS256", claims(nil)))
	if err != nil || c.Email != "owner@gmail.com" || c.Subject != "1088" {
		t.Fatalf("%+v %v", c, err)
	}
	// The bare issuer form Google also uses is accepted.
	if _, err := is.verifier().Verify(context.Background(), sign(is.key, "k1", "RS256", claims(func(c map[string]any) { c["iss"] = "accounts.google.com" }))); err != nil {
		t.Fatal(err)
	}
}

func TestRefused(t *testing.T) {
	is := newIssuer(t)
	cases := []struct {
		name string
		tok  string
		want error
	}{
		{"wrong audience", sign(is.key, "k1", "RS256", claims(func(c map[string]any) { c["aud"] = "other.apps.googleusercontent.com" })), googleid.ErrAudience},
		{"expired", sign(is.key, "k1", "RS256", claims(func(c map[string]any) { c["exp"] = now.Add(-2 * time.Minute).Unix() })), googleid.ErrExpired},
		{"issued in the future", sign(is.key, "k1", "RS256", claims(func(c map[string]any) { c["iat"] = now.Add(10 * time.Minute).Unix() })), googleid.ErrExpired},
		{"email not verified", sign(is.key, "k1", "RS256", claims(func(c map[string]any) { c["email_verified"] = false })), googleid.ErrUnverified},
		{"no email", sign(is.key, "k1", "RS256", claims(func(c map[string]any) { delete(c, "email") })), googleid.ErrUnverified},
		{"wrong issuer", sign(is.key, "k1", "RS256", claims(func(c map[string]any) { c["iss"] = "https://evil.example" })), googleid.ErrIssuer},
		{"another key", sign(is.other, "k1", "RS256", claims(nil)), googleid.ErrSignature},
		{"unknown kid", sign(is.key, "k9", "RS256", claims(nil)), googleid.ErrSignature},
		{"alg none", strings.Join(strings.Split(sign(is.key, "k1", "none", claims(nil)), ".")[:2], ".") + ".", googleid.ErrSignature},
		{"HS256", sign(is.key, "k1", "HS256", claims(nil)), googleid.ErrSignature},
		{"garbage", "not.a.jwt", googleid.ErrMalformed},
		{"empty", "", googleid.ErrMalformed},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if _, err := is.verifier().Verify(context.Background(), c.tok); !errors.Is(err, c.want) {
				t.Fatalf("got %v, want %v", err, c.want)
			}
		})
	}
}

func TestTamperedPayloadIsRefused(t *testing.T) {
	is := newIssuer(t)
	parts := strings.Split(sign(is.key, "k1", "RS256", claims(nil)), ".")
	p, _ := json.Marshal(claims(func(c map[string]any) { c["email"] = "attacker@gmail.com" }))
	parts[1] = base64.RawURLEncoding.EncodeToString(p)
	if _, err := is.verifier().Verify(context.Background(), strings.Join(parts, ".")); !errors.Is(err, googleid.ErrSignature) {
		t.Fatal(err)
	}
}

func TestKeysAreCached(t *testing.T) {
	is := newIssuer(t)
	v := is.verifier()
	for range 3 {
		if _, err := v.Verify(context.Background(), sign(is.key, "k1", "RS256", claims(nil))); err != nil {
			t.Fatal(err)
		}
	}
	if is.fetches != 1 {
		t.Fatalf("fetched keys %d times", is.fetches)
	}
}

func TestNoAllowlistAcceptsAnyAudienceAndReturnsIt(t *testing.T) {
	is := newIssuer(t)
	v := is.verifier()
	v.Audiences = nil
	c, err := v.Verify(context.Background(), sign(is.key, "k1", "RS256", claims(func(c map[string]any) { c["aud"] = "copy-42.apps.googleusercontent.com" })))
	if err != nil || c.Audience != "copy-42.apps.googleusercontent.com" {
		t.Fatalf("%+v %v", c, err)
	}
	// An empty or missing aud is still refused.
	for _, a := range []any{"", nil} {
		if _, err := v.Verify(context.Background(), sign(is.key, "k1", "RS256", claims(func(c map[string]any) { c["aud"] = a }))); !errors.Is(err, googleid.ErrAudience) {
			t.Fatalf("aud %v: %v", a, err)
		}
	}
	// With an allowlist, only its ids pass.
	v.Audiences = []string{aud}
	if _, err := v.Verify(context.Background(), sign(is.key, "k1", "RS256", claims(func(c map[string]any) { c["aud"] = "copy-42.apps.googleusercontent.com" }))); !errors.Is(err, googleid.ErrAudience) {
		t.Fatal(err)
	}
}

func TestAttackerAlgIsNotInTheError(t *testing.T) {
	is := newIssuer(t)
	alg := strings.Repeat("A", 500)
	_, err := is.verifier().Verify(context.Background(), sign(is.key, "k1", alg, claims(nil)))
	if !errors.Is(err, googleid.ErrSignature) || strings.Contains(err.Error(), "AAAA") {
		t.Fatalf("%v", err)
	}
}

// flaky serves the key set, or fails while down is set; it counts fetches.
type flaky struct {
	is    *issuer
	down  bool
	hits  int
	srv   *httptest.Server
	delay time.Duration
}

func newFlaky(t *testing.T) *flaky {
	f := &flaky{is: newIssuer(t)}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.hits++
		time.Sleep(f.delay)
		if f.down {
			w.WriteHeader(500)
			return
		}
		b64 := func(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }
		w.Header().Set("Cache-Control", "max-age=60")
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []any{map[string]any{"kty": "RSA", "kid": "k1", "n": b64(f.is.key.N.Bytes()), "e": b64(big.NewInt(int64(f.is.key.E)).Bytes())}}})
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func TestKeysDownIsUnavailableAndBacksOff(t *testing.T) {
	f := newFlaky(t)
	f.down = true
	clock := now
	v := &googleid.Verifier{CertsURL: f.srv.URL, HTTP: f.srv.Client(), Now: func() time.Time { return clock }}
	tok := sign(f.is.key, "k1", "RS256", claims(nil))
	for range 5 {
		if _, err := v.Verify(context.Background(), tok); !errors.Is(err, googleid.ErrUnavailable) {
			t.Fatalf("keys down: %v", err)
		}
	}
	if f.hits != 1 {
		t.Fatalf("no backoff: %d fetches", f.hits)
	}
	f.down = false
	clock = clock.Add(10 * time.Minute)
	if _, err := v.Verify(context.Background(), tok); err != nil {
		t.Fatalf("after backoff: %v", err)
	}
}

func TestLastGoodKeysServeWhileGoogleIsDown(t *testing.T) {
	f := newFlaky(t)
	clock := now
	v := &googleid.Verifier{CertsURL: f.srv.URL, HTTP: f.srv.Client(), Now: func() time.Time { return clock }}
	mk := func() string {
		return sign(f.is.key, "k1", "RS256", claims(func(c map[string]any) {
			c["iat"], c["exp"] = clock.Add(-time.Minute).Unix(), clock.Add(time.Hour).Unix()
		}))
	}
	if _, err := v.Verify(context.Background(), mk()); err != nil {
		t.Fatal(err)
	}
	f.down = true
	clock = clock.Add(2 * time.Hour) // past max-age, inside the grace period
	if _, err := v.Verify(context.Background(), mk()); err != nil {
		t.Fatalf("last-good keys not served: %v", err)
	}
}

func TestConcurrentCallsShareOneFetch(t *testing.T) {
	f := newFlaky(t)
	f.delay = 50 * time.Millisecond
	v := &googleid.Verifier{CertsURL: f.srv.URL, HTTP: f.srv.Client(), Now: func() time.Time { return now }}
	tok := sign(f.is.key, "k1", "RS256", claims(nil))
	done := make(chan error, 8)
	for range 8 {
		go func() { _, err := v.Verify(context.Background(), tok); done <- err }()
	}
	for range 8 {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	if f.hits != 1 {
		t.Fatalf("%d fetches", f.hits)
	}
}

// R2-5: a caller that goes away does not fail the shared fetch (and so put
// every caller into backoff).
func TestCancelledCallerDoesNotFailTheFetch(t *testing.T) {
	f := newFlaky(t)
	f.delay = 30 * time.Millisecond
	v := &googleid.Verifier{CertsURL: f.srv.URL, HTTP: f.srv.Client(), Now: func() time.Time { return now }}
	tok := sign(f.is.key, "k1", "RS256", claims(nil))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, _ = v.Verify(ctx, tok)
	if _, err := v.Verify(context.Background(), tok); err != nil {
		t.Fatalf("after a cancelled caller: %v", err)
	}
}
