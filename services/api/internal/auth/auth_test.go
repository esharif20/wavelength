package auth

import (
	"fmt"
	"net/http/httptest"
	"testing"
	"time"
)

func envOf(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

// Review GH-20 M1: a missing AUTH_MODE must not fall back to dev, and dev
// mode must refuse to start on Cloud Run (K_SERVICE is always set there).
func TestAuthModeFailsClosed(t *testing.T) {
	cases := []struct {
		env  map[string]string
		want string
		ok   bool
	}{
		{map[string]string{}, "", false},
		{map[string]string{"AUTH_MODE": "dev"}, "dev", true},
		{map[string]string{"AUTH_MODE": "firebase"}, "firebase", true},
		{map[string]string{"AUTH_MODE": "firebase", "K_SERVICE": "api"}, "firebase", true},
		{map[string]string{"AUTH_MODE": "dev", "K_SERVICE": "api"}, "", false},
		{map[string]string{"AUTH_MODE": "none"}, "", false},
	}
	for _, c := range cases {
		got, err := ModeFromEnv(envOf(c.env))
		if (err == nil) != c.ok || got != c.want {
			t.Errorf("env %v: got %q, err %v", c.env, got, err)
		}
	}
}

// Review GH-20 M2: one IPv6 client owns a whole /64, so limits key on the
// /64; IPv4 keys on the address.
func TestAuthClientKeyGroupsIPv6By64(t *testing.T) {
	key := func(xff string) string {
		r := httptest.NewRequest("POST", "/sandbox", nil)
		r.Header.Set("X-Forwarded-For", xff)
		return ClientKey(r)
	}
	if key("2001:db8:1:2::1") != key("2001:db8:1:2:ffff:ffff:ffff:fffe") {
		t.Fatal("two addresses in one /64 got different keys")
	}
	if key("2001:db8:1:2::1") == key("2001:db8:1:3::1") {
		t.Fatal("different /64s share a key")
	}
	if key("203.0.113.7") == key("203.0.113.8") {
		t.Fatal("IPv4 addresses share a key")
	}
	if key("::ffff:203.0.113.7") != key("203.0.113.7") {
		t.Fatal("IPv4-mapped IPv6 keyed differently from IPv4")
	}
	r := httptest.NewRequest("POST", "/sandbox", nil)
	r.RemoteAddr = "[2001:db8:9:9::5]:4242"
	if ClientKey(r) != key("2001:db8:9:9::1") {
		t.Fatal("RemoteAddr fallback not grouped by /64")
	}
}

// Review GH-20 M2: keys whose window has passed are evicted, so a stream of
// one-off keys cannot grow memory without bound.
func TestAuthLimiterEvictsEmptyWindows(t *testing.T) {
	now := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	l := &Limiter{Now: func() time.Time { return now }}
	for i := 0; i < 1000; i++ {
		l.Allow(fmt.Sprint("ip-", i), 1, 10*time.Minute)
	}
	if l.Len() != 1000 {
		t.Fatalf("len %d", l.Len())
	}
	now = now.Add(11 * time.Minute)
	l.Allow("fresh", 1, 10*time.Minute)
	if l.Len() != 1 {
		t.Fatalf("after the window passed, %d keys remain", l.Len())
	}
}

// Review GH-20 m2: a reservation that is released gives the slot back.
func TestAuthLimiterReserveRelease(t *testing.T) {
	l := &Limiter{}
	release, ok := l.Reserve("k", 1, time.Minute)
	if !ok {
		t.Fatal("first reserve refused")
	}
	if _, ok := l.Reserve("k", 1, time.Minute); ok {
		t.Fatal("second reserve allowed while the first is held")
	}
	release()
	release() // idempotent
	if _, ok := l.Reserve("k", 1, time.Minute); !ok {
		t.Fatal("slot not given back")
	}
}
