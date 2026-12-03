package core_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/core"
	"github.com/esharif20/wavelength/services/api/internal/hiring"
	"github.com/esharif20/wavelength/services/api/internal/notify"
	"github.com/esharif20/wavelength/services/api/internal/store"
	"github.com/esharif20/wavelength/services/api/internal/testutil"
)

type sent struct {
	token string
	m     notify.Message
}

// fakeFCM records sends; tokens in dead answer as FCM does for an
// uninstalled app.
type fakeFCM struct {
	mu   sync.Mutex
	got  []sent
	dead map[string]bool
}

func (f *fakeFCM) Send(_ context.Context, token string, m notify.Message) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.dead[token] {
		return notify.ErrUnregistered
	}
	f.got = append(f.got, sent{token, m})
	return nil
}

func (f *fakeFCM) take() []sent {
	f.mu.Lock()
	defer f.mu.Unlock()
	g := f.got
	f.got = nil
	return g
}

// withPush wires the notifier as main.go does and registers one device.
func withPush(t *testing.T, e *testutil.Env) (*notify.Notifier, *fakeFCM) {
	t.Helper()
	f := &fakeFCM{dead: map[string]bool{}}
	n := &notify.Notifier{Store: e.Store, Sender: f, Now: e.Clock.Now}
	e.Core.Store = notify.Store{Store: e.Store, N: n}
	if err := e.Core.RegisterDevice(ctx, "alice", "tok-phone"); err != nil {
		t.Fatal(err)
	}
	return n, f
}

func TestPushOnlyForNewAboveBarJobsInsideTheCap(t *testing.T) {
	e := testutil.New()
	_, c := profileFor(t, e)
	if _, _, err := e.Core.PatchProfile(ctx, "alice", core.ProfileInput{DailyCap: ptr(2)}); err != nil {
		t.Fatal(err)
	}
	_, f := withPush(t, e)

	m := deliverJob(t, e, "j1", testutil.Toward(c, 0.9, 70), job("grad"))
	got := f.take()
	if len(got) != 1 || got[0].token != "tok-phone" || got[0].m.Kind != "job" || got[0].m.EventID != "j1" || got[0].m.Link != "/#/jobs" {
		t.Fatalf("first job: %+v", got)
	}
	if err := e.Core.HandleMatches(ctx, m); err != nil { // Pub/Sub redelivery
		t.Fatal(err)
	}
	deliverJob(t, e, "low", testutil.Toward(c, 0.5, 71), job("grad"))
	if g := f.take(); len(g) != 0 {
		t.Fatalf("redelivery or below the bar buzzed: %+v", g)
	}
	deliverJob(t, e, "j2", testutil.Toward(c, 0.9, 72), job("grad"))
	deliverJob(t, e, "j3", testutil.Toward(c, 0.9, 73), job("grad")) // third above the bar today, cap 2
	if g := f.take(); len(g) != 1 || g[0].m.EventID != "j2" {
		t.Fatalf("cap: %+v", g)
	}
	e.Clock.Add(24 * time.Hour)
	deliverJob(t, e, "j4", testutil.Toward(c, 0.9, 74), job("grad"))
	if g := f.take(); len(g) != 1 {
		t.Fatalf("a new day has room again: %+v", g)
	}
}

func TestPushCarriesNoCVText(t *testing.T) {
	e := testutil.New()
	_, c := profileFor(t, e)
	_, f := withPush(t, e)
	deliverJob(t, e, "j1", testutil.Toward(c, 0.9, 80), job("grad"))
	b, _ := json.Marshal(f.take())
	for _, bl := range testutil.CVBullets {
		if strings.Contains(string(b), bl.Text) {
			t.Fatalf("CV text in push: %s", b)
		}
	}
}

func TestPushDropsUnregisteredTokens(t *testing.T) {
	e := testutil.New()
	_, c := profileFor(t, e)
	_, f := withPush(t, e)
	if err := e.Core.RegisterDevice(ctx, "alice", "tok-old-laptop"); err != nil {
		t.Fatal(err)
	}
	f.dead["tok-old-laptop"] = true
	deliverJob(t, e, "j1", testutil.Toward(c, 0.9, 81), job("grad"))
	if g := f.take(); len(g) != 1 || g[0].token != "tok-phone" {
		t.Fatalf("sent: %+v", g)
	}
	if toks, _ := e.Store.ListDevices(ctx, "alice"); len(toks) != 1 || toks[0] != "tok-phone" {
		t.Fatalf("devices: %v", toks)
	}
}

func TestPushHiringSoonOnce(t *testing.T) {
	e := testutil.New()
	profileFor(t, e)
	_, f := withPush(t, e)
	e.Store.PutCompany("acme")
	if err := e.Core.WatchCompany(ctx, "alice", "acme", true); err != nil {
		t.Fatal(err)
	}
	h := &hiring.Service{Store: e.Core.Store, Watchers: watchers{e.Store}, Now: e.Clock.Now}
	msg := []byte(`{"event_id":"h1","kind":"hiring_soon","title":"Acme may be hiring","company":{"id":"acme","name":"Acme"},
		"signals":[{"kind":"funding"},{"kind":"exec_hire"}]}`)
	for range 2 {
		if _, err := h.Handle(ctx, msg); err != nil {
			t.Fatal(err)
		}
	}
	if g := f.take(); len(g) != 1 || g[0].m.Kind != "hiring_soon" || g[0].m.Title != "Acme may be hiring soon" {
		t.Fatalf("hiring_soon: %+v", g)
	}
}

type watchers struct{ m *store.Mem }

func (w watchers) Watchers(_ context.Context, id string) ([]string, error) {
	return w.m.Watchers(id), nil
}

func keep(t *testing.T, e *testutil.Env, id, state string, closes *time.Time) {
	t.Helper()
	a := store.Application{ID: store.UserDocID("alice", id), UID: "alice", EventID: id, State: state, ClosesAt: closes,
		UpdatedAt: e.Clock.Now(), Event: store.DeliveryEvent{Title: "Engineer " + id, Company: "Acme"}}
	if err := e.Store.PutApplication(ctx, a); err != nil {
		t.Fatal(err)
	}
}

func TestTickPushesLadderReadyOnce(t *testing.T) {
	e := testutil.New()
	profileFor(t, e)
	n, f := withPush(t, e)
	keep(t, e, "done", "ready", nil)
	keep(t, e, "byhand", "ready", nil) // moved to ready without a finished ladder
	for id, status := range map[string]string{"done": "ready", "byhand": "pending"} {
		if err := e.Store.CreateTailoring(ctx, store.Tailoring{ID: store.UserDocID("alice", id), UID: "alice", EventID: id, Status: status}); err != nil {
			t.Fatal(err)
		}
	}
	for range 2 {
		if _, _, err := n.Tick(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if g := f.take(); len(g) != 1 || g[0].m.Kind != "ladder_ready" || g[0].m.Link != "/#/tailor/done" || g[0].m.Body != "Engineer done at Acme" {
		t.Fatalf("ladder: %+v", g)
	}
}

func TestTickPushesClosingWithin24hOnce(t *testing.T) {
	e := testutil.New()
	profileFor(t, e)
	n, f := withPush(t, e)
	at := func(h int) *time.Time { x := e.Clock.Now().Add(time.Duration(h) * time.Hour); return &x }
	keep(t, e, "soon", "shortlist", at(10))
	keep(t, e, "later", "applied", at(30))
	keep(t, e, "gone", "skipped", at(5))
	keep(t, e, "past", "applied", at(-1))
	for range 2 {
		if _, _, err := n.Tick(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if g := f.take(); len(g) != 1 || g[0].m.Kind != "closing" || g[0].m.EventID != "soon" {
		t.Fatalf("closing: %+v", g)
	}
	e.Clock.Add(8 * time.Hour) // "later" is now 22 h away
	if _, closing, _ := n.Tick(ctx); closing != 1 {
		t.Fatalf("later: %d", closing)
	}
}

func TestDeleteProfileRemovesDevicesAndMarkers(t *testing.T) {
	e := testutil.New()
	profileFor(t, e)
	n, _ := withPush(t, e)
	keep(t, e, "soon", "shortlist", func() *time.Time { x := e.Clock.Now().Add(time.Hour); return &x }())
	if _, _, err := n.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	if d, m := e.Store.PushState("alice"); d != 1 || m != 1 {
		t.Fatalf("before: %d devices %d markers", d, m)
	}
	if err := e.Core.DeleteProfile(ctx, "alice"); err != nil {
		t.Fatal(err)
	}
	if d, m := e.Store.PushState("alice"); d != 0 || m != 0 {
		t.Fatalf("after: %d devices %d markers", d, m)
	}
	if err := e.Core.RegisterDevice(ctx, "alice", "tok"); codeOf(err) != "not_found" {
		t.Fatalf("device without a profile: %v", err)
	}
	if err := e.Core.RegisterDevice(ctx, "bob", "has space"); codeOf(err) != "invalid" {
		t.Fatalf("bad token: %v", err)
	}
}

// Review JR-32a (b): a closing date only on the job card counts, as in the
// calendar feed.
func TestTickClosingFallsBackToTheCardDate(t *testing.T) {
	e := testutil.New()
	profileFor(t, e)
	n, f := withPush(t, e)
	a := store.Application{ID: store.UserDocID("alice", "card"), UID: "alice", EventID: "card", State: "applied",
		Event: store.DeliveryEvent{Title: "SRE", Company: "Acme", ClosesAt: e.Clock.Now().Add(6 * time.Hour).Format(time.RFC3339)}}
	if err := e.Store.PutApplication(ctx, a); err != nil {
		t.Fatal(err)
	}
	if _, _, err := n.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	if g := f.take(); len(g) != 1 || g[0].m.EventID != "card" {
		t.Fatalf("card date: %+v", g)
	}
}

// Review JR-32a #3: the marker write itself must refuse a user being
// deleted, so no tick can leave one behind the cascade.
func TestPushMarkerRefusedOnceDeleteBegins(t *testing.T) {
	e := testutil.New()
	p, _ := profileFor(t, e)
	p.Status = store.ProfileDeleting // what deleteProfileLocked writes first
	if err := e.Store.PutProfile(ctx, p); err != nil {
		t.Fatal(err)
	}
	if err := e.Store.CreatePushMarker(ctx, "alice", "closing__x", e.Clock.Now()); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("marker for a deleting user: %v", err)
	}
	if err := e.Store.CreatePushMarker(ctx, "nobody", "closing__x", e.Clock.Now()); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("marker without a profile: %v", err)
	}
	if _, m := e.Store.PushState("alice"); m != 0 {
		t.Fatalf("markers %d", m)
	}
}
