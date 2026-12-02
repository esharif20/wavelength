package httpapi_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/auth"
	"github.com/esharif20/wavelength/services/api/internal/core"
	"github.com/esharif20/wavelength/services/api/internal/httpapi"
	"github.com/esharif20/wavelength/services/api/internal/store"
	"github.com/esharif20/wavelength/services/api/internal/testutil"
	"github.com/esharif20/wavelength/services/api/internal/vec"
)

var ctx = context.Background()

type fakeTokens map[string]string // token → uid

func (f fakeTokens) Verify(_ context.Context, tok string) (string, string, error) {
	if uid, ok := f[tok]; ok {
		return uid, uid + "@example.org", nil
	}
	return "", "", errors.New("bad token")
}

type harness struct {
	t   *testing.T
	e   *testutil.Env
	srv *httpapi.Server
	h   http.Handler
}

func newHarness(t *testing.T, mode string) *harness {
	e := testutil.New()
	signer := &auth.Signer{Key: []byte("0123456789abcdef0123456789abcdef")}
	a := &auth.Authenticator{Mode: mode, Users: e.Store, Sandbox: signer, Now: e.Clock.Now,
		Tokens: fakeTokens{"tok-alice": "alice", "tok-bob": "bob", "tok-eve": "eve"}}
	dir := t.TempDir()
	ids, _ := json.Marshal([]map[string]any{{"sub_id": "1", "threshold": 0.7}, {"sub_id": "2", "threshold": 0.7}})
	_ = os.WriteFile(filepath.Join(dir, "synthetic-subs.ids.json"), ids, 0o644)
	_ = os.WriteFile(filepath.Join(dir, "synthetic-subs.f32"), vec.EncodeF32(testutil.RandUnit(1), testutil.RandUnit(2)), 0o644)
	srv := &httpapi.Server{Core: e.Core, Lab: e.Lab, Faults: e.Faults, Auth: a, Sandbox: signer,
		Limits: &auth.Limiter{Now: e.Clock.Now}, SyntheticDir: dir, Origins: []string{"*"}}
	// Users: in dev mode everyone is allowlisted unless a doc says no; in
	// firebase mode only docs with allowlisted=true are.
	_ = e.Store.PutUser(ctx, "alice", store.User{Allowlisted: true})
	_ = e.Store.PutUser(ctx, "bob", store.User{Allowlisted: true})
	_ = e.Store.PutUser(ctx, "eve", store.User{Allowlisted: false})
	return &harness{t: t, e: e, srv: srv, h: srv.Handler()}
}

type creds struct {
	user, bearer, sandbox, ip string
}

func (h *harness) do(method, path string, body any, c creds) *httptest.ResponseRecorder {
	var rd *bytes.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	} else {
		rd = bytes.NewReader(nil)
	}
	r := httptest.NewRequest(method, path, rd)
	if c.user != "" {
		r.Header.Set("X-Dev-User", c.user)
	}
	if c.bearer != "" {
		r.Header.Set("Authorization", "Bearer "+c.bearer)
	}
	if c.sandbox != "" {
		r.Header.Set("X-Sandbox-Token", c.sandbox)
	}
	if c.ip != "" {
		r.Header.Set("X-Forwarded-For", c.ip)
	}
	w := httptest.NewRecorder()
	h.h.ServeHTTP(w, r)
	return w
}

func (h *harness) mustJSON(w *httptest.ResponseRecorder, code int, v any) {
	h.t.Helper()
	if w.Code != code {
		h.t.Fatalf("status %d, want %d: %s", w.Code, code, w.Body.String())
	}
	if v != nil {
		if err := json.Unmarshal(w.Body.Bytes(), v); err != nil {
			h.t.Fatal(err)
		}
	}
}

func errCode(w *httptest.ResponseRecorder) string {
	var e struct{ Code string }
	_ = json.Unmarshal(w.Body.Bytes(), &e)
	return e.Code
}

// setup gives alice a subscription with one delivery, and a sandbox with its token.
func (h *harness) setup(c creds) (subID, deliveryID, sbxID, sbxToken string) {
	var sub store.Subscription
	h.mustJSON(h.do("POST", "/subscriptions", map[string]any{"text": "go tracing"}, c), 201, &sub)
	var sbx struct {
		Subscription store.Subscription
		Token        string
	}
	h.mustJSON(h.do("POST", "/sandbox", map[string]any{"text": "sandbox"}, creds{ip: "10.0.0." + c.user + c.bearer}), 201, &sbx)
	// Deliver one event to each by sending the router's view of a matching event.
	for _, id := range []string{sub.ID, sbx.Subscription.ID} {
		m := core.Matches{EventID: "ev-" + id[:4], Vector: testutil.RandUnit(9), Matches: []core.Match{{SubID: id, Score: 0.9, Threshold: 0.62}},
			Event: core.EventInfo{PublishedAt: h.e.Clock.Now().Format(time.RFC3339)}}
		if err := h.e.Core.HandleMatches(ctx, m); err != nil {
			h.t.Fatal(err)
		}
	}
	return sub.ID, store.DeliveryID(sub.ID, "ev-"+sub.ID[:4]), sbx.Subscription.ID, sbx.Token
}

type route struct {
	method, path string
	body         any
	ok           int  // status for an authorised caller
	sandboxOK    bool // the sub's own sandbox token is accepted
	subScoped    bool // owned by a subscription: other users get 403
	allowlisted  bool // lab/admin: allowlisted users only
}

func routes(sub, del string) []route {
	return []route{
		{"GET", "/subscriptions", nil, 200, false, false, true},
		{"POST", "/subscriptions", map[string]any{"text": "new"}, 201, false, false, true},
		{"GET", "/subscriptions/" + sub, nil, 200, true, true, false},
		{"PATCH", "/subscriptions/" + sub, map[string]any{"threshold": 0.6}, 200, true, true, false},
		{"POST", "/subscriptions/" + sub + "/replay?days=7", nil, 200, true, true, false},
		{"GET", "/subscriptions/" + sub + "/deliveries", nil, 200, true, true, false},
		{"POST", "/deliveries/" + del + "/feedback", map[string]any{"value": 1}, 204, true, true, false},
		{"POST", "/lab/runs", map[string]any{"mode": "sharded", "rate_per_s": 5, "count": 3}, 201, false, false, true},
		{"POST", "/admin/faults", map[string]any{"worker": "matcher-1", "kind": "none"}, 204, false, false, true},
		{"POST", "/admin/load-synthetic", nil, 200, false, false, true},
		{"DELETE", "/subscriptions/" + sub, nil, 204, false, true, false}, // last: it removes the sub
	}
}

func TestAuthEveryRouteDevMode(t *testing.T) {
	h := newHarness(t, "dev")
	sub, del, _, _ := h.setup(creds{user: "alice"})
	_, _, _, otherTok := h.setup(creds{user: "bob"})
	for _, rt := range routes(sub, del) {
		name := rt.method + " " + rt.path
		if w := h.do(rt.method, rt.path, rt.body, creds{}); w.Code != 401 || errCode(w) != "unauthenticated" {
			t.Errorf("%s with no credentials: %d %s", name, w.Code, w.Body)
		}
		if w := h.do(rt.method, rt.path, rt.body, creds{user: "eve"}); w.Code != 403 || errCode(w) != "forbidden" {
			t.Errorf("%s as non-allowlisted user: %d", name, w.Code)
		}
		if w := h.do(rt.method, rt.path, rt.body, creds{sandbox: "garbage.token"}); w.Code != 401 {
			t.Errorf("%s with a forged sandbox token: %d", name, w.Code)
		}
		if rt.subScoped {
			if w := h.do(rt.method, rt.path, rt.body, creds{user: "bob"}); w.Code != 403 {
				t.Errorf("%s as another user: %d", name, w.Code)
			}
			if w := h.do(rt.method, rt.path, rt.body, creds{sandbox: otherTok}); w.Code != 403 {
				t.Errorf("%s with another sub's sandbox token: %d", name, w.Code)
			}
		}
		if w := h.do(rt.method, rt.path, rt.body, creds{user: "alice"}); w.Code != rt.ok {
			t.Errorf("%s as owner: %d, want %d: %s", name, w.Code, rt.ok, w.Body)
		}
	}
}

func TestAuthFirebaseMode(t *testing.T) {
	h := newHarness(t, "firebase")
	// X-Dev-User means nothing in firebase mode.
	if w := h.do("GET", "/subscriptions", nil, creds{user: "alice"}); w.Code != 401 {
		t.Fatalf("dev header accepted in firebase mode: %d", w.Code)
	}
	if w := h.do("GET", "/subscriptions", nil, creds{bearer: "expired-or-forged"}); w.Code != 401 || errCode(w) != "unauthenticated" {
		t.Fatalf("bad ID token: %d", w.Code)
	}
	if w := h.do("GET", "/subscriptions", nil, creds{bearer: "tok-eve"}); w.Code != 403 {
		t.Fatalf("non-allowlisted: %d", w.Code)
	}
	// A first sign-in creates users/{uid}, not allowlisted.
	h.srv.Auth.Tokens = fakeTokens{"tok-new": "newcomer"}
	if w := h.do("POST", "/subscriptions", map[string]any{"text": "x"}, creds{bearer: "tok-new"}); w.Code != 403 {
		t.Fatalf("new user: %d", w.Code)
	}
	if u, err := h.e.Store.GetUser(ctx, "newcomer"); err != nil || u.Allowlisted || u.Email != "newcomer@example.org" {
		t.Fatalf("user doc %+v %v", u, err)
	}
	h.srv.Auth.Tokens = fakeTokens{"tok-alice": "alice", "tok-bob": "bob"}
	var sub store.Subscription
	h.mustJSON(h.do("POST", "/subscriptions", map[string]any{"text": "x"}, creds{bearer: "tok-alice"}), 201, &sub)
	if w := h.do("GET", "/subscriptions/"+sub.ID, nil, creds{bearer: "tok-bob"}); w.Code != 403 {
		t.Fatalf("other user read: %d", w.Code)
	}
	if w := h.do("GET", "/subscriptions/"+sub.ID, nil, creds{bearer: "tok-alice"}); w.Code != 200 {
		t.Fatalf("owner read: %d", w.Code)
	}
}

func TestAuthPublicRoutes(t *testing.T) {
	h := newHarness(t, "firebase")
	for _, p := range []string{"/healthz", "/concepts", "/lab/runs"} {
		if w := h.do("GET", p, nil, creds{}); w.Code != 200 {
			t.Errorf("GET %s: %d", p, w.Code)
		}
	}
	if w := h.do("POST", "/wake", nil, creds{}); w.Code != 204 {
		t.Errorf("POST /wake: %d", w.Code)
	}
}

func TestAuthUnknownSubscriptionIs404ForOwnerNot401(t *testing.T) {
	h := newHarness(t, "dev")
	if w := h.do("GET", "/subscriptions/nope", nil, creds{user: "alice"}); w.Code != 404 || errCode(w) != "not_found" {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if w := h.do("GET", "/subscriptions/nope", nil, creds{}); w.Code != 401 {
		t.Fatalf("anonymous probe: %d", w.Code)
	}
}

func TestAuthCORSPreflight(t *testing.T) {
	h := newHarness(t, "dev")
	r := httptest.NewRequest("OPTIONS", "/subscriptions", nil)
	r.Header.Set("Origin", "https://wavelength.web.app")
	w := httptest.NewRecorder()
	h.h.ServeHTTP(w, r)
	if w.Code != 204 || w.Header().Get("Access-Control-Allow-Origin") != "https://wavelength.web.app" ||
		!strings.Contains(w.Header().Get("Access-Control-Allow-Headers"), "X-Sandbox-Token") {
		t.Fatalf("%d %v", w.Code, w.Header())
	}
}

func TestSandboxTokenScopesOneSubscription(t *testing.T) {
	h := newHarness(t, "dev")
	_, _, sbx, tok := h.setup(creds{user: "alice"})
	sc := creds{sandbox: tok}
	if w := h.do("GET", "/subscriptions/"+sbx, nil, sc); w.Code != 200 {
		t.Fatalf("GET own sandbox: %d", w.Code)
	}
	var patched struct {
		Subscription store.Subscription `json:"subscription"`
		IndexVersion int                `json:"index_version"`
	}
	h.mustJSON(h.do("PATCH", "/subscriptions/"+sbx, map[string]any{"weights": map[string]float64{"practical": 0.3}}, sc), 200, &patched)
	if patched.Subscription.Weights["practical"] != 0.3 || patched.IndexVersion != patched.Subscription.IndexVersion {
		t.Fatalf("%+v", patched)
	}
	var ds []store.Delivery
	h.mustJSON(h.do("GET", "/subscriptions/"+sbx+"/deliveries", nil, sc), 200, &ds)
	if len(ds) != 1 || !ds[0].Sandbox {
		t.Fatalf("deliveries %+v", ds)
	}
	if w := h.do("POST", "/deliveries/"+ds[0].ID+"/feedback", map[string]any{"value": -1}, sc); w.Code != 204 {
		t.Fatalf("feedback on own sandbox delivery: %d", w.Code)
	}
	if w := h.do("DELETE", "/subscriptions/"+sbx, nil, sc); w.Code != 403 {
		t.Fatalf("sandbox DELETE: %d", w.Code)
	}
	// Sandbox subscriptions are not visible to signed-in users either.
	if w := h.do("GET", "/subscriptions/"+sbx, nil, creds{user: "alice"}); w.Code != 403 {
		t.Fatalf("user reading a sandbox: %d", w.Code)
	}
	// Tampered and expired tokens are rejected.
	if w := h.do("GET", "/subscriptions/"+sbx, nil, creds{sandbox: tok[:len(tok)-2] + "xx"}); w.Code != 401 {
		t.Fatalf("tampered token: %d", w.Code)
	}
	h.e.Clock.Add(time.Hour)
	if w := h.do("GET", "/subscriptions/"+sbx, nil, sc); w.Code != 401 {
		t.Fatalf("expired token: %d", w.Code)
	}
}

func TestSandboxPatchRateLimit(t *testing.T) {
	h := newHarness(t, "dev")
	var sbx struct {
		Subscription store.Subscription
		Token        string
	}
	h.mustJSON(h.do("POST", "/sandbox", map[string]any{"text": "x"}, creds{ip: "10.0.0.9"}), 201, &sbx)
	path, sc := "/subscriptions/"+sbx.Subscription.ID, creds{sandbox: sbx.Token}
	for i := 0; i < 10; i++ {
		if w := h.do("PATCH", path, map[string]any{"threshold": 0.6}, sc); w.Code != 200 {
			t.Fatalf("PATCH %d: %d", i+1, w.Code)
		}
	}
	if w := h.do("PATCH", path, map[string]any{"threshold": 0.6}, sc); w.Code != 429 || errCode(w) != "rate_limited" {
		t.Fatalf("11th PATCH in a minute: %d", w.Code)
	}
	h.e.Clock.Add(time.Minute)
	if w := h.do("PATCH", path, map[string]any{"threshold": 0.6}, sc); w.Code != 200 {
		t.Fatalf("PATCH after a minute: %d", w.Code)
	}
	// Signed-in owners are not limited.
	var sub store.Subscription
	h.mustJSON(h.do("POST", "/subscriptions", map[string]any{"text": "y"}, creds{user: "alice"}), 201, &sub)
	for i := 0; i < 12; i++ {
		if w := h.do("PATCH", "/subscriptions/"+sub.ID, map[string]any{"threshold": 0.6}, creds{user: "alice"}); w.Code != 200 {
			t.Fatalf("owner PATCH %d: %d", i+1, w.Code)
		}
	}
}

func TestSandboxOnePerIPPerTenMinutes(t *testing.T) {
	h := newHarness(t, "dev")
	body := map[string]any{"text": "x"}
	if w := h.do("POST", "/sandbox", body, creds{ip: "1.2.3.4"}); w.Code != 201 {
		t.Fatalf("first: %d", w.Code)
	}
	if w := h.do("POST", "/sandbox", body, creds{ip: "1.2.3.4"}); w.Code != 429 {
		t.Fatalf("second from same IP: %d", w.Code)
	}
	// A spoofed leading X-Forwarded-For entry does not get around the limit.
	if w := h.do("POST", "/sandbox", body, creds{ip: "9.9.9.9, 1.2.3.4"}); w.Code != 429 {
		t.Fatalf("spoofed XFF: %d", w.Code)
	}
	if w := h.do("POST", "/sandbox", body, creds{ip: "5.6.7.8"}); w.Code != 201 {
		t.Fatalf("other IP: %d", w.Code)
	}
	h.e.Clock.Add(10 * time.Minute)
	if w := h.do("POST", "/sandbox", body, creds{ip: "1.2.3.4"}); w.Code != 201 {
		t.Fatalf("after 10 min: %d", w.Code)
	}
	if w := h.do("POST", "/sandbox", map[string]any{"text": ""}, creds{ip: "7.7.7.7"}); w.Code != 400 {
		t.Fatalf("empty text: %d", w.Code)
	}
}

func pushBody(t *testing.T, v any) map[string]any {
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return map[string]any{"message": map[string]any{"data": base64.StdEncoding.EncodeToString(b), "messageId": "m1"}, "subscription": "projects/p/subscriptions/api-matches"}
}

func TestPushMatchesAckAndRetry(t *testing.T) {
	h := newHarness(t, "dev")
	var sub store.Subscription
	h.mustJSON(h.do("POST", "/subscriptions", map[string]any{"text": "z"}, creds{user: "alice"}), 201, &sub)
	m := core.Matches{EventID: "e1", Vector: testutil.RandUnit(4), Matches: []core.Match{{SubID: sub.ID, Score: 0.8, Threshold: 0.62}},
		Event: core.EventInfo{PublishedAt: "2026-12-01T00:00:00Z"}}
	for i := 0; i < 2; i++ { // redelivery acks too
		if w := h.do("POST", "/push/matches", pushBody(t, m), creds{}); w.Code != 204 {
			t.Fatalf("push %d: %d", i, w.Code)
		}
	}
	if ds, _ := h.e.Store.ListDeliveries(ctx, sub.ID, 10); len(ds) != 1 {
		t.Fatalf("%d deliveries", len(ds))
	}
	// Malformed messages are acked so they do not burn 5 retries into the DLQ.
	bad := map[string]any{"message": map[string]any{"data": "!!!not base64"}}
	if w := h.do("POST", "/push/matches", bad, creds{}); w.Code != 204 {
		t.Fatalf("malformed: %d", w.Code)
	}
	if w := h.do("POST", "/push/matches", pushBody(t, map[string]any{"event_id": 5}), creds{}); w.Code != 204 {
		t.Fatalf("wrong types: %d", w.Code)
	}
	// A transient store error is a 5xx, so Pub/Sub retries with backoff.
	m.EventID = "e2"
	h.e.Store.Fail = errors.New("deadline exceeded")
	if w := h.do("POST", "/push/matches", pushBody(t, m), creds{}); w.Code != 503 {
		t.Fatalf("transient: %d", w.Code)
	}
	h.e.Store.Fail = nil
	if w := h.do("POST", "/push/matches", pushBody(t, m), creds{}); w.Code != 204 {
		t.Fatalf("retry: %d", w.Code)
	}
}

func TestAuthPushRequiresOIDCWhenConfigured(t *testing.T) {
	h := newHarness(t, "firebase")
	h.srv.Push = auth.PushVerifier{Audience: "https://api.example.run.app/push/matches"}
	if w := h.do("POST", "/push/matches", pushBody(t, core.Matches{EventID: "x"}), creds{}); w.Code != 401 {
		t.Fatalf("no OIDC token: %d", w.Code)
	}
	if w := h.do("POST", "/push/matches", pushBody(t, core.Matches{EventID: "x"}), creds{bearer: "not-a-jwt"}); w.Code != 401 {
		t.Fatalf("bad OIDC token: %d", w.Code)
	}
}

func TestAuthLabRunPublicRead(t *testing.T) {
	h := newHarness(t, "dev")
	var run store.Run
	h.mustJSON(h.do("POST", "/lab/runs", map[string]any{"mode": "exact", "rate_per_s": 5, "count": 2}, creds{user: "alice"}), 201, &run)
	if w := h.do("GET", fmt.Sprintf("/lab/runs/%s", run.ID), nil, creds{}); w.Code != 200 {
		t.Fatalf("public run read: %d", w.Code)
	}
	if w := h.do("GET", "/lab/runs/nope", nil, creds{}); w.Code != 404 {
		t.Fatalf("missing run: %d", w.Code)
	}
}

// Review GH-20 m2: a failed POST /sandbox does not use up the visitor's slot.
func TestSandboxFailedCreateKeepsSlot(t *testing.T) {
	h := newHarness(t, "dev")
	ip := creds{ip: "198.51.100.4"}
	if w := h.do("POST", "/sandbox", map[string]any{"text": ""}, ip); w.Code != 400 {
		t.Fatalf("bad body: %d", w.Code)
	}
	if w := h.do("POST", "/sandbox", map[string]any{"text": "fixed"}, ip); w.Code != 201 {
		t.Fatalf("retry after a 400: %d %s", w.Code, w.Body)
	}
	if w := h.do("POST", "/sandbox", map[string]any{"text": "again"}, ip); w.Code != 429 {
		t.Fatalf("second success in the window: %d", w.Code)
	}
}

// Review GH-20 M2: addresses in one IPv6 /64 share the sandbox limit.
func TestSandboxIPv6SharesLimitPer64(t *testing.T) {
	h := newHarness(t, "dev")
	if w := h.do("POST", "/sandbox", map[string]any{"text": "a"}, creds{ip: "2001:db8:5:5::1"}); w.Code != 201 {
		t.Fatalf("first: %d", w.Code)
	}
	if w := h.do("POST", "/sandbox", map[string]any{"text": "b"}, creds{ip: "2001:db8:5:5::2"}); w.Code != 429 {
		t.Fatalf("same /64: %d", w.Code)
	}
}

// Review GH-20 m3: POST /wake is throttled per client, so a loop cannot keep
// every service warm.
func TestAuthWakeIsThrottled(t *testing.T) {
	h := newHarness(t, "dev")
	pings := 0
	h.srv.Wake = func(context.Context) { pings++ }
	h.h = h.srv.Handler()
	ip := creds{ip: "192.0.2.10"}
	if w := h.do("POST", "/wake", nil, ip); w.Code != 204 {
		t.Fatalf("first wake: %d", w.Code)
	}
	if w := h.do("POST", "/wake", nil, ip); w.Code != 429 {
		t.Fatalf("second wake within a minute: %d", w.Code)
	}
	// Another client inside the global cooldown is acked without new pings.
	if w := h.do("POST", "/wake", nil, creds{ip: "192.0.2.11"}); w.Code != 204 {
		t.Fatalf("other client: %d", w.Code)
	}
	if pings != 1 {
		t.Fatalf("%d pings, want 1", pings)
	}
	h.e.Clock.Add(time.Minute)
	if w := h.do("POST", "/wake", nil, ip); w.Code != 204 || pings != 2 {
		t.Fatalf("after a minute: %d, %d pings", w.Code, pings)
	}
}

// Review GH-9 M3: a DELETE that failed part-way can be retried.
func TestAuthDeleteIsRetryable(t *testing.T) {
	h := newHarness(t, "dev")
	sub, del, _, _ := h.setup(creds{user: "alice"})
	h.e.Blob.FailDelete = errors.New("gcs unavailable")
	if w := h.do("DELETE", "/subscriptions/"+sub, nil, creds{user: "alice"}); w.Code != 500 {
		t.Fatalf("failing delete: %d", w.Code)
	}
	if w := h.do("DELETE", "/subscriptions/"+sub, nil, creds{user: "alice"}); w.Code != 204 {
		t.Fatalf("retry: %d %s", w.Code, w.Body)
	}
	if _, err := h.e.Store.GetDelivery(ctx, del); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("delivery left after retried DELETE")
	}
	if len(h.e.Blob.Keys("subs/"+sub)) != 0 {
		t.Fatal("base vector left")
	}
}

// Review GH-9 M3: once the document is gone, DELETE still cleans up the
// caller's leftovers, and only the caller's.
func TestAuthDeleteOfMissingDocCleansOnlyCallersDeliveries(t *testing.T) {
	h := newHarness(t, "dev")
	for _, owner := range []string{"alice", "bob"} {
		_ = h.e.Store.CreateDelivery(ctx, store.Delivery{ID: store.DeliveryID("gone", owner), SubID: "gone", OwnerUID: owner, EventID: owner})
	}
	if w := h.do("DELETE", "/subscriptions/gone", nil, creds{user: "alice"}); w.Code != 204 {
		t.Fatalf("delete orphan: %d %s", w.Code, w.Body)
	}
	if _, err := h.e.Store.GetDelivery(ctx, store.DeliveryID("gone", "alice")); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("caller's orphan delivery left")
	}
	if _, err := h.e.Store.GetDelivery(ctx, store.DeliveryID("gone", "bob")); err != nil {
		t.Fatal("another user's delivery was deleted")
	}
}
