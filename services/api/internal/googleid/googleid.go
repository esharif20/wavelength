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
)

// GoogleCerts is where Google publishes its ID-token signing keys (JWKS).
const GoogleCerts = "https://www.googleapis.com/oauth2/v3/certs"

// skew allows for clocks a little apart.
const skew = 30 * time.Second

// Claims are the parts of a verified token the api uses.
type Claims struct {
	Email   string
	Subject string
}

// Verifier checks tokens against Google's published keys. Audiences are
// the OAuth client ids of the owner's script projects; with none, every
// token is refused.
type Verifier struct {
	Audiences []string
	CertsURL  string // GoogleCerts when empty
	HTTP      *http.Client
	Now       func() time.Time

	mu      sync.Mutex
	keys    map[string]*rsa.PublicKey
	until   time.Time // the keys' cache lifetime
	fetched time.Time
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
		return Claims{}, fmt.Errorf("%w: alg %q", ErrSignature, head.Alg)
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
	if !v.audienceOK(c.Aud) {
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
	return Claims{Email: strings.ToLower(c.Email), Subject: c.Sub}, nil
}

// audienceOK accepts aud as a string or a list holding one configured id.
func (v *Verifier) audienceOK(raw json.RawMessage) bool {
	var one string
	var many []string
	if json.Unmarshal(raw, &one) == nil {
		many = []string{one}
	} else if json.Unmarshal(raw, &many) != nil {
		return false
	}
	for _, a := range many {
		for _, want := range v.Audiences {
			if a != "" && a == want {
				return true
			}
		}
	}
	return false
}

func (v *Verifier) now() time.Time {
	if v.Now != nil {
		return v.Now()
	}
	return time.Now()
}

// key is the public key for kid. The key set is cached for its max-age; an
// unknown kid refetches it at most once a minute (Google rotates keys).
func (v *Verifier) key(ctx context.Context, kid string) (*rsa.PublicKey, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	now := v.now()
	if k, ok := v.keys[kid]; ok && now.Before(v.until) {
		return k, nil
	}
	if v.keys == nil || now.After(v.until) || now.Sub(v.fetched) > time.Minute {
		if err := v.fetch(ctx, now); err != nil {
			return nil, err
		}
	}
	if k, ok := v.keys[kid]; ok {
		return k, nil
	}
	return nil, fmt.Errorf("%w: unknown key", ErrSignature)
}

var maxAge = regexp.MustCompile(`max-age=(\d+)`)

func (v *Verifier) fetch(ctx context.Context, now time.Time) error {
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
		return err
	}
	res, err := hc.Do(req)
	if err != nil {
		return fmt.Errorf("googleid: fetch keys: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return fmt.Errorf("googleid: fetch keys: HTTP %d", res.StatusCode)
	}
	var set struct {
		Keys []struct {
			Kty, Kid, N, E string
		} `json:"keys"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&set); err != nil {
		return fmt.Errorf("googleid: keys: %w", err)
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
	life := time.Hour
	if m := maxAge.FindStringSubmatch(res.Header.Get("Cache-Control")); m != nil {
		if s, err := strconv.Atoi(m[1]); err == nil {
			life = time.Duration(s) * time.Second
		}
	}
	v.keys, v.until, v.fetched = keys, now.Add(life), now
	return nil
}

func decodePart(s string, v any) error {
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}
