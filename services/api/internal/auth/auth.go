// Package auth identifies callers: Firebase ID tokens (AUTH_MODE=firebase) or
// X-Dev-User (AUTH_MODE=dev), the users/{uid}.allowlisted flag, signed sandbox
// tokens, in-memory rate limits, and Pub/Sub push OIDC tokens.
package auth

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/store"
)

var (
	// ErrUnauthenticated: credentials were sent but are invalid or expired.
	ErrUnauthenticated = errors.New("invalid or expired credentials")
)

// Identity is who is calling. A request may carry a user, a sandbox token,
// both, or neither (nil Identity fields).
type Identity struct {
	UID         string
	Email       string
	Allowlisted bool
	SandboxSub  string // the one sandbox subscription this caller may use
}

func (id Identity) User() bool { return id.UID != "" }

// TokenVerifier checks a Firebase ID token and returns its uid and email.
type TokenVerifier interface {
	Verify(ctx context.Context, idToken string) (uid, email string, err error)
}

type Authenticator struct {
	Mode    string // "dev" or "firebase"
	Tokens  TokenVerifier
	Users   store.Store
	Sandbox *Signer
	Now     func() time.Time
}

func (a *Authenticator) now() time.Time {
	if a.Now != nil {
		return a.Now()
	}
	return time.Now()
}

// Identify reads the request's credentials. Missing credentials give an
// empty Identity; present but invalid ones give ErrUnauthenticated, so a
// client with an expired token learns to refresh it instead of seeing 403.
func (a *Authenticator) Identify(r *http.Request) (Identity, error) {
	var id Identity
	ctx := r.Context()
	switch a.Mode {
	case "firebase":
		if h := r.Header.Get("Authorization"); h != "" {
			tok, ok := strings.CutPrefix(h, "Bearer ")
			if !ok || a.Tokens == nil {
				return id, ErrUnauthenticated
			}
			uid, email, err := a.Tokens.Verify(ctx, tok)
			if err != nil {
				return id, ErrUnauthenticated
			}
			id.UID, id.Email = uid, email
			u, err := a.Users.GetUser(ctx, uid)
			switch {
			case errors.Is(err, store.ErrNotFound):
				// First sign-in: record the user, not allowlisted. The owner
				// flips allowlisted by hand in the console.
				_ = a.Users.PutUser(ctx, uid, store.User{Email: email, CreatedAt: a.now().UTC()})
			case err != nil:
				return id, err
			default:
				id.Allowlisted = u.Allowlisted
			}
		}
	case "dev":
		if uid := r.Header.Get("X-Dev-User"); uid != "" {
			id.UID = uid
			// Local development: every dev user is allowlisted unless a users
			// doc says otherwise (which is how tests exercise 403s).
			u, err := a.Users.GetUser(ctx, uid)
			switch {
			case errors.Is(err, store.ErrNotFound):
				id.Allowlisted = true
			case err != nil:
				return id, err
			default:
				id.Allowlisted = u.Allowlisted
			}
		}
	default:
		return id, fmt.Errorf("unknown AUTH_MODE %q", a.Mode)
	}
	if t := r.Header.Get("X-Sandbox-Token"); t != "" {
		sub, err := a.Sandbox.Verify(t, a.now())
		if err != nil {
			return id, ErrUnauthenticated
		}
		id.SandboxSub = sub
	}
	return id, nil
}

// Signer issues and checks sandbox tokens: base64url(payload).base64url(HMAC-SHA256).
type Signer struct{ Key []byte }

type sandboxClaims struct {
	Sub string `json:"sub"`
	Exp int64  `json:"exp"`
}

func (s *Signer) mac(payload string) string {
	m := hmac.New(sha256.New, s.Key)
	m.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

func (s *Signer) Sign(subID string, exp time.Time) string {
	b, _ := json.Marshal(sandboxClaims{subID, exp.Unix()})
	p := base64.RawURLEncoding.EncodeToString(b)
	return p + "." + s.mac(p)
}

// Verify returns the subscription id bound to a valid, unexpired token.
func (s *Signer) Verify(token string, now time.Time) (string, error) {
	p, sig, ok := strings.Cut(token, ".")
	if !ok || !hmac.Equal([]byte(sig), []byte(s.mac(p))) {
		return "", ErrUnauthenticated
	}
	b, err := base64.RawURLEncoding.DecodeString(p)
	if err != nil {
		return "", ErrUnauthenticated
	}
	var c sandboxClaims
	if json.Unmarshal(b, &c) != nil || c.Sub == "" || now.Unix() >= c.Exp {
		return "", ErrUnauthenticated
	}
	return c.Sub, nil
}

// Limiter is a sliding-window rate limiter kept in memory. The api runs as a
// single Cloud Run instance, so one process sees every request.
type Limiter struct {
	mu   sync.Mutex
	hits map[string][]time.Time
	Now  func() time.Time
}

// Allow records a hit for key and reports whether it is within n per window.
func (l *Limiter) Allow(key string, n int, window time.Duration) bool {
	now := time.Now()
	if l.Now != nil {
		now = l.Now()
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.hits == nil {
		l.hits = map[string][]time.Time{}
	}
	h := l.hits[key]
	i := 0
	for i < len(h) && now.Sub(h[i]) >= window {
		i++
	}
	h = h[i:]
	if len(h) >= n {
		l.hits[key] = h
		return false
	}
	l.hits[key] = append(h, now)
	return true
}

// ClientIP is the last X-Forwarded-For entry, else the TCP peer. Google's
// front end appends the peer it saw; earlier entries are whatever the client
// sent, so trusting the first one would let anyone dodge the sandbox limit.
func ClientIP(r *http.Request) string {
	if f := r.Header.Get("X-Forwarded-For"); f != "" {
		parts := strings.Split(f, ",")
		return strings.TrimSpace(parts[len(parts)-1])
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
