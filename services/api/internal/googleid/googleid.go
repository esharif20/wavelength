// Package googleid verifies Google-signed OpenID Connect ID tokens, as
// ScriptApp.getIdentityToken() mints them for an owner's Gmail script. It
// takes RS256 only, checks the signature against Google's published keys,
// then the issuer, the audience, the times and that the email is verified.
package googleid

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base32"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Reasons a token is refused; callers report all of them as unauthenticated.
var (
	ErrMalformed  = errors.New("googleid: malformed token")
	ErrSignature  = errors.New("googleid: bad signature")
	ErrIssuer     = errors.New("googleid: wrong issuer")
	ErrAudience   = errors.New("googleid: wrong audience")
	ErrExpired    = errors.New("googleid: expired")
	ErrUnverified = errors.New("googleid: email not verified")
	// ErrUnavailable: Google's keys could not be had; the caller says 503.
	ErrUnavailable = errors.New("googleid: signing keys unavailable")
)

// GoogleCerts is where Google publishes its ID-token signing keys (JWKS).
const GoogleCerts = "https://www.googleapis.com/oauth2/v3/certs"

// skew allows for clocks a little apart.
const skew = 30 * time.Second

// Claims are the parts of a verified token the api uses.
type Claims struct {
	Email   string
	Subject string
	// Audience is the token's aud: the OAuth client of the script's project.
	Audience string
}

// Verifier checks tokens against Google's published keys. Audiences is an
// optional allowlist of OAuth client ids; empty, any non-empty aud passes
// and the caller binds the one it approved (Claims.Audience).
type Verifier struct {
	Audiences []string
	CertsURL  string // GoogleCerts when empty
	HTTP      *http.Client
	Now       func() time.Time

	mu       sync.Mutex
	keys     map[string]*rsa.PublicKey
	until    time.Time     // the keys' max-age
	nextTry  time.Time     // no fetch before this (backoff, unknown-kid gate)
	backoff  time.Duration // after a failed fetch
	inflight chan struct{} // closed when the running fetch ends
}

// Key-cache tuning: keys are served this long past their max-age while
// Google cannot be reached; failed fetches back off from minBackoff to
// maxBackoff; an unknown kid refetches at most once per kidGate.
const (
	grace      = 24 * time.Hour
	minBackoff = 5 * time.Second
	maxBackoff = 5 * time.Minute
	kidGate    = time.Minute
	// fetchTimeout bounds one key fetch, whatever the caller's deadline.
	fetchTimeout = 10 * time.Second
)

// Fingerprint names a script copy by its aud: the first 8 base32 characters
// of sha256(aud), as XXXX-XXXX. The script logs the same beside its pair
// code, so the owner can match a pending request to the script they ran.
func Fingerprint(aud string) string {
	sum := sha256.Sum256([]byte(aud))
	f := base32.StdEncoding.EncodeToString(sum[:])[:8]
	return f[:4] + "-" + f[4:]
}

// Verify returns the token's claims, or an error wrapping one of the Err
// values above.
func (v *Verifier) Verify(ctx context.Context, raw string) (Claims, error) {
	parts := strings.Split(raw, ".")
	if len(parts) != 3 || len(raw) > 8<<10 {
		return Claims{}, ErrMalformed
	}
	var head struct {
		Alg string `json:"alg"`
		Kid string `json:"kid"`
	}
	if err := decodePart(parts[0], &head); err != nil {
		return Claims{}, ErrMalformed
	}
	if head.Alg != "RS256" {
		// Never echo alg: it is the caller's text.
		return Claims{}, ErrSignature
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return Claims{}, ErrMalformed
	}
	key, err := v.key(ctx, head.Kid)
	if err != nil {
		return Claims{}, err
	}
	sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if rsa.VerifyPKCS1v15(key, crypto.SHA256, sum[:], sig) != nil {
		return Claims{}, ErrSignature
	}
	// Only a signed payload is read.
	var c struct {
		Iss           string          `json:"iss"`
		Aud           json.RawMessage `json:"aud"`
		Sub           string          `json:"sub"`
		Email         string          `json:"email"`
		EmailVerified any             `json:"email_verified"`
		Exp           int64           `json:"exp"`
		Iat           int64           `json:"iat"`
	}
	if err := decodePart(parts[1], &c); err != nil {
		return Claims{}, ErrMalformed
	}
	if c.Iss != "https://accounts.google.com" && c.Iss != "accounts.google.com" {
		return Claims{}, ErrIssuer
	}
	aud, ok := v.audience(c.Aud)
	if !ok {
		return Claims{}, ErrAudience
	}
	now := v.now()
	if c.Exp == 0 || now.After(time.Unix(c.Exp, 0).Add(skew)) || time.Unix(c.Iat, 0).After(now.Add(skew)) {
		return Claims{}, ErrExpired
	}
	// Google sends email_verified as a bool, and in some tokens as "true".
	verified := c.EmailVerified == true || c.EmailVerified == "true"
	if c.Email == "" || !verified {
		return Claims{}, ErrUnverified
	}
	return Claims{Email: strings.ToLower(c.Email), Subject: c.Sub, Audience: aud}, nil
}

// audience is the token's single aud (Google ID tokens carry one), if it is
// non-empty and, when an allowlist is set, on it.
func (v *Verifier) audience(raw json.RawMessage) (string, bool) {
	var one string
	if json.Unmarshal(raw, &one) != nil {
		var many []string
		if json.Unmarshal(raw, &many) != nil || len(many) != 1 {
			return "", false
		}
		one = many[0]
	}
	if one == "" {
		return "", false
	}
	if len(v.Audiences) == 0 {
		return one, true
	}
	for _, want := range v.Audiences {
		if one == want {
			return one, true
		}
	}
	return "", false
}

func (v *Verifier) now() time.Time {
	if v.Now != nil {
		return v.Now()
	}
	return time.Now()
}

// key is the public key for kid. Keys are cached for their max-age and
// served up to grace longer while a refresh fails. One fetch runs at a time,
// outside the lock; others wait for it. Failures back off.
func (v *Verifier) key(ctx context.Context, kid string) (*rsa.PublicKey, error) {
	for {
		v.mu.Lock()
		now := v.now()
		k, have := v.keys[kid]
		if have && now.Before(v.until) {
			v.mu.Unlock()
			return k, nil
		}
		if wait := v.inflight; wait != nil {
			v.mu.Unlock()
			select {
			case <-wait:
				continue
			case <-ctx.Done():
				return nil, ErrUnavailable
			}
		}
		if now.Before(v.nextTry) {
			// No fetch now: serve last-good keys, or say why not.
			defer v.mu.Unlock()
			return v.fallback(kid, now)
		}
		done := make(chan struct{})
		v.inflight = done
		v.mu.Unlock()

		// The fetch is shared: one caller going away must not fail it.
		fctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), fetchTimeout)
		keys, life, err := v.fetch(fctx)
		cancel()

		v.mu.Lock()
		now = v.now()
		if err != nil {
			v.backoff = min(max(2*v.backoff, minBackoff), maxBackoff)
			v.nextTry = now.Add(v.backoff)
		} else {
			v.keys, v.until, v.backoff, v.nextTry = keys, now.Add(life), 0, now.Add(kidGate)
		}
		v.inflight = nil
		close(done)
		k, ok := v.fallback(kid, now)
		v.mu.Unlock()
		return k, ok
	}
}

// fallback is kid's key within the grace period; ErrSignature for a kid
// the current key set lacks; ErrUnavailable when there are no usable keys.
// Called with v.mu held.
func (v *Verifier) fallback(kid string, now time.Time) (*rsa.PublicKey, error) {
	if v.keys == nil || now.After(v.until.Add(grace)) {
		return nil, ErrUnavailable
	}
	if k, ok := v.keys[kid]; ok {
		return k, nil
	}
	return nil, fmt.Errorf("%w: unknown key", ErrSignature)
}

var maxAge = regexp.MustCompile(`max-age=(\d+)`)

func (v *Verifier) fetch(ctx context.Context) (map[string]*rsa.PublicKey, time.Duration, error) {
	url := v.CertsURL
	if url == "" {
		url = GoogleCerts
	}
	hc := v.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 10 * time.Second}
	}
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, 0, err
	}
	res, err := hc.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("googleid: fetch keys: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, 0, fmt.Errorf("googleid: fetch keys: HTTP %d", res.StatusCode)
	}
	var set struct {
		Keys []struct {
			Kty, Kid, N, E string
		} `json:"keys"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&set); err != nil {
		return nil, 0, fmt.Errorf("googleid: keys: %w", err)
	}
	keys := map[string]*rsa.PublicKey{}
	for _, k := range set.Keys {
		if k.Kty != "RSA" {
			continue
		}
		n, err1 := base64.RawURLEncoding.DecodeString(k.N)
		e, err2 := base64.RawURLEncoding.DecodeString(k.E)
		if err1 != nil || err2 != nil || len(e) > 4 {
			continue
		}
		keys[k.Kid] = &rsa.PublicKey{N: new(big.Int).SetBytes(n), E: int(new(big.Int).SetBytes(e).Int64())}
	}
	if len(keys) == 0 {
		return nil, 0, errors.New("googleid: no RSA keys")
	}
	life := time.Hour
	if m := maxAge.FindStringSubmatch(res.Header.Get("Cache-Control")); m != nil {
		if s, err := strconv.Atoi(m[1]); err == nil {
			life = time.Duration(s) * time.Second
		}
	}
	return keys, life, nil
}

func decodePart(s string, v any) error {
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}
