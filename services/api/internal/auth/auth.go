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
	"net/netip"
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

// ModeFromEnv reads AUTH_MODE and fails closed: there is no default, and dev
// mode (which trusts X-Dev-User) refuses to run on Cloud Run, which always
// sets K_SERVICE.
func ModeFromEnv(getenv func(string) string) (string, error) {
	switch m := getenv("AUTH_MODE"); m {
	case "firebase":
		return m, nil
	case "dev":
		if getenv("K_SERVICE") != "" {
			return "", errors.New("AUTH_MODE=dev is refused on Cloud Run (K_SERVICE is set)")
		}
		return m, nil
	case "":
		return "", errors.New("AUTH_MODE is required: dev or firebase")
	default:
		return "", fmt.Errorf("AUTH_MODE must be dev or firebase, not %q", m)
	}
}

// Limiter is a sliding-window rate limiter kept in memory, so limits are per
// process. The api is deployed with --max-instances 1, which makes them
// global; with N instances a client could get up to N times the rate.
type Limiter struct {
	mu        sync.Mutex
	keys      map[string]*window
	lastSweep time.Time
	Now       func() time.Time
}

type window struct {
	hits []time.Time
	span time.Duration
}

// sweepEvery bounds how often Allow scans for expired keys.
const sweepEvery = time.Minute

func (l *Limiter) now() time.Time {
	if l.Now != nil {
		return l.Now()
	}
	return time.Now()
}

// Allow records a hit for key and reports whether it is within n per window.
func (l *Limiter) Allow(key string, n int, span time.Duration) bool {
	_, ok := l.Reserve(key, n, span)
	return ok
}

// Reserve takes a slot for key if fewer than n were taken in the window. The
// returned release gives the slot back (for work that then failed); calling
// it more than once is harmless.
func (l *Limiter) Reserve(key string, n int, span time.Duration) (release func(), ok bool) {
	now := l.now()
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.keys == nil {
		l.keys = map[string]*window{}
	}
	l.sweep(now)
	w := l.keys[key]
	if w == nil {
		w = &window{span: span}
		l.keys[key] = w
	}
	w.span = max(w.span, span)
	w.trim(now)
	if len(w.hits) >= n {
		return func() {}, false
	}
	w.hits = append(w.hits, now)
	var once sync.Once
	return func() {
		once.Do(func() {
			l.mu.Lock()
			defer l.mu.Unlock()
			for i, t := range w.hits {
				if t.Equal(now) {
					w.hits = append(w.hits[:i], w.hits[i+1:]...)
					break
				}
			}
		})
	}, true
}

func (w *window) trim(now time.Time) {
	i := 0
	for i < len(w.hits) && now.Sub(w.hits[i]) >= w.span {
		i++
	}
	w.hits = w.hits[i:]
}

// sweep drops keys whose window is empty, so one-off clients do not stay in
// memory. Called with l.mu held.
func (l *Limiter) sweep(now time.Time) {
	if now.Sub(l.lastSweep) < sweepEvery {
		return
	}
	l.lastSweep = now
	for k, w := range l.keys {
		w.trim(now)
		if len(w.hits) == 0 {
			delete(l.keys, k)
		}
	}
}

// Len is the number of keys held (tests).
func (l *Limiter) Len() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.keys)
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

// ClientKey is the rate-limit key for a request: the IPv4 address, or the
// IPv6 /64, since one client is usually given a whole /64 and could
// otherwise use a fresh address per request.
func ClientKey(r *http.Request) string {
	ip := ClientIP(r)
	addr, err := netip.ParseAddr(ip)
	if err != nil {
		return ip
	}
	addr = addr.Unmap()
	if addr.Is4() {
		return addr.String()
	}
	p, _ := addr.Prefix(64)
	return p.String()
}
