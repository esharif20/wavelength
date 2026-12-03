package core_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/store"
	"github.com/esharif20/wavelength/services/api/internal/testutil"
)

// hookStore injects the failures and concurrent writes from review JR-5.
type hookStore struct {
	*store.Mem
	mu              sync.Mutex
	afterGetProfile func(uid string) // runs once, right after a profile is read
	failPutProfile  map[int]bool     // fail the nth PutProfile call (1-based)
	puts            int
	failDeleteApps  map[string]int // uid → remaining failures of DeleteApplications
	afterList       func()
}

func (h *hookStore) GetProfile(ctx context.Context, uid string) (store.Profile, error) {
	p, err := h.Mem.GetProfile(ctx, uid)
	h.mu.Lock()
	f := h.afterGetProfile
	h.afterGetProfile = nil
	h.mu.Unlock()
	if f != nil {
		f(uid)
	}
	return p, err
}

func (h *hookStore) PutProfile(ctx context.Context, p store.Profile) error {
	h.mu.Lock()
	h.puts++
	fail := h.failPutProfile[h.puts]
	h.mu.Unlock()
	if fail {
		return errors.New("firestore unavailable")
	}
	return h.Mem.PutProfile(ctx, p)
}

func (h *hookStore) DeleteApplications(ctx context.Context, uid string) error {
	h.mu.Lock()
	n := h.failDeleteApps[uid]
	if n > 0 {
		h.failDeleteApps[uid] = n - 1
	}
	h.mu.Unlock()
	if n > 0 {
		return errors.New("firestore unavailable")
	}
	return h.Mem.DeleteApplications(ctx, uid)
}

func (h *hookStore) ListInactiveProfiles(ctx context.Context, before time.Time) ([]string, error) {
	out, err := h.Mem.ListInactiveProfiles(ctx, before)
	if h.afterList != nil {
		h.afterList()
	}
	return out, err
}

func hooked(e *testutil.Env) *hookStore {
	h := &hookStore{Mem: e.Store, failPutProfile: map[int]bool{}, failDeleteApps: map[string]int{}}
	e.Core.Store = h
	return h
}

func profileSubs(t *testing.T, e *testutil.Env, uid string) []store.Subscription {
	t.Helper()
	subs, err := e.Store.ListSubscriptions(ctx, uid)
	if err != nil {
		t.Fatal(err)
	}
	var out []store.Subscription
	for _, s := range subs {
		if s.Kind == store.KindProfile {
			out = append(out, s)
		}
	}
	return out
}

// Review JR-5 #1: a re-upload after a failed DELETE must get deliveries.
func TestReuploadAfterFailedDeleteGetsDeliveries(t *testing.T) {
	for name, fail := range map[string]func(e *testutil.Env, h *hookStore){
		"base vector delete fails (sub doc kept)":  func(e *testutil.Env, h *hookStore) { e.Blob.FailDelete = errors.New("gcs down") },
		"applications delete fails (sub doc gone)": func(e *testutil.Env, h *hookStore) { h.failDeleteApps["alice"] = 1 },
	} {
		t.Run(name, func(t *testing.T) {
			e := testutil.New()
			h := hooked(e)
			c := cvVector(e)
			if _, err := e.Core.UploadCV(ctx, "alice", cvTex); err != nil {
				t.Fatal(err)
			}
			fail(e, h)
			if err := e.Core.DeleteProfile(ctx, "alice"); err == nil {
				t.Fatal("want the delete to fail")
			}
			p, err := e.Core.UploadCV(ctx, "alice", cvTex)
			if err != nil {
				t.Fatal(err)
			}
			deliverJob(t, e, "j1", testutil.Toward(c, 0.9, 120), job("junior"))
			if _, err := e.Store.GetDelivery(ctx, store.DeliveryID(p.SubID, "j1")); err != nil {
				t.Fatalf("no delivery after re-upload: %v", err)
			}
			if subs := profileSubs(t, e, "alice"); len(subs) != 1 || subs[0].ID != p.SubID {
				t.Fatalf("profile subscriptions %v, want just %s", subs, p.SubID)
			}
		})
	}
}

// Review JR-5 #2: GET /profile's activity touch must not resurrect a
// deleted profile or overwrite bullets written meanwhile.
func TestGetProfileTouchNeverResurrects(t *testing.T) {
	e := testutil.New()
	h := hooked(e)
	if _, err := e.Core.UploadCV(ctx, "alice", cvTex); err != nil {
		t.Fatal(err)
	}
	e.Clock.Add(2 * time.Hour)                                                   // due a last_active_at touch
	h.afterGetProfile = func(uid string) { _ = e.Store.DeleteProfile(ctx, uid) } // a DELETE lands here
	_, _ = e.Core.GetProfile(ctx, "alice")
	if _, err := e.Store.GetProfile(ctx, "alice"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("deleted profile came back: %v", err)
	}
}

func TestGetProfileTouchKeepsNewBullets(t *testing.T) {
	e := testutil.New()
	h := hooked(e)
	if _, err := e.Core.UploadCV(ctx, "alice", cvTex); err != nil {
		t.Fatal(err)
	}
	e.Clock.Add(2 * time.Hour)
	fresh := []store.Bullet{{ID: "ffffffffffff", Section: "New", Text: "Written by a concurrent upload"}}
	h.afterGetProfile = func(uid string) {
		p, _ := e.Store.GetProfile(ctx, uid)
		p.Bullets = fresh
		_ = e.Store.PutProfile(ctx, p)
	}
	_, _ = e.Core.GetProfile(ctx, "alice")
	p, _ := e.Store.GetProfile(ctx, "alice")
	if len(p.Bullets) != 1 || p.Bullets[0].ID != "ffffffffffff" {
		t.Fatalf("touch overwrote bullets: %+v", p.Bullets)
	}
	if !p.LastActiveAt.Equal(e.Clock.Now()) {
		t.Fatalf("last_active_at %v, want %v", p.LastActiveAt, e.Clock.Now())
	}
}

// Review JR-5 #3: a failed first upload must stay reachable by expiry, and
// a retry must not create a second subscription.
func TestFailedFirstUploadIsExpirable(t *testing.T) {
	e := testutil.New()
	e.Embed.Err = errors.New("embedder down")
	if _, err := e.Core.UploadCV(ctx, "alice", cvTex); err == nil {
		t.Fatal("want the upload to fail")
	}
	if len(e.Blob.Keys("private/alice/")) == 0 {
		t.Fatal("setup: expected cv.tex to be written before the embedder")
	}
	e.Clock.Add(91 * 24 * time.Hour)
	if n, err := e.Core.ExpireProfiles(ctx); err != nil || n != 1 {
		t.Fatalf("expire: n=%d err=%v", n, err)
	}
	if keys := e.Blob.Keys("private/alice/"); len(keys) != 0 {
		t.Fatalf("CV left behind: %v", keys)
	}
}

func TestRetryAfterLateFailureMakesOneSubscription(t *testing.T) {
	e := testutil.New()
	h := hooked(e)
	h.failPutProfile[2] = true // the final profile write of the first upload
	if _, err := e.Core.UploadCV(ctx, "alice", cvTex); err == nil {
		t.Fatal("want the upload to fail")
	}
	p, err := e.Core.UploadCV(ctx, "alice", cvTex)
	if err != nil {
		t.Fatal(err)
	}
	if subs := profileSubs(t, e, "alice"); len(subs) != 1 || subs[0].ID != p.SubID {
		t.Fatalf("profile subscriptions %v, want just %s", subs, p.SubID)
	}
}

// Review JR-5 #4: one failing profile must not block expiry of the others,
// and a profile used after the list is kept.
func TestExpireContinuesPastFailures(t *testing.T) {
	e := testutil.New()
	h := hooked(e)
	for _, uid := range []string{"a", "b", "c"} {
		if _, err := e.Core.UploadCV(ctx, uid, cvTex); err != nil {
			t.Fatal(err)
		}
	}
	e.Clock.Add(91 * 24 * time.Hour)
	h.failDeleteApps["a"] = 100
	h.afterList = func() { // c comes back between the list and its delete
		p, _ := e.Store.GetProfile(ctx, "c")
		p.LastActiveAt = e.Clock.Now()
		_ = e.Store.PutProfile(ctx, p)
	}
	n, err := e.Core.ExpireProfiles(ctx)
	if err == nil || n != 1 {
		t.Fatalf("n=%d err=%v, want 1 deleted and an error for a", n, err)
	}
	if _, err := e.Store.GetProfile(ctx, "b"); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("b was not expired")
	}
	if _, err := e.Store.GetProfile(ctx, "c"); err != nil {
		t.Fatal("c was active again and must be kept")
	}
}

// The tailor service refuses to write a tailoring for a profile marked
// deleting, so DELETE must mark it before the cascade removes tailorings: a
// DELETE that fails part-way leaves the mark in place.
func TestDeleteMarksProfileBeforeCascade(t *testing.T) {
	e := testutil.New()
	h := hooked(e)
	if _, err := e.Core.UploadCV(ctx, "alice", cvTex); err != nil {
		t.Fatal(err)
	}
	h.failDeleteApps["alice"] = 1
	if err := e.Core.DeleteProfile(ctx, "alice"); err == nil {
		t.Fatal("want the injected failure")
	}
	p, err := e.Store.GetProfile(ctx, "alice")
	if err != nil || p.Status != store.ProfileDeleting {
		t.Fatalf("status = %q err=%v, want deleting", p.Status, err)
	}
}
