package core_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/esharif20/wavelength/services/api/internal/core"
	"github.com/esharif20/wavelength/services/api/internal/testutil"
)

func withCompany(info core.JobInfo, id string) core.JobInfo {
	info.Company = &struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}{ID: id, Name: "Acme"}
	return info
}

func TestKeepingAJobWatchesItsCompany(t *testing.T) {
	e := testutil.New()
	_, c := profileFor(t, e)
	e.Store.PutCompany("acme")
	e.Store.PutCompany("beta")
	deliverJob(t, e, "j1", testutil.Toward(c, 0.9, 80), withCompany(job("junior"), "acme"))
	deliverJob(t, e, "j2", testutil.Toward(c, 0.9, 81), withCompany(job("junior"), "beta"))
	deliverJob(t, e, "j3", testutil.Toward(c, 0.9, 82), withCompany(job("junior"), "gone"))
	if _, err := e.Core.SetApplication(ctx, "alice", "j2", "skipped", ptr("other")); err != nil {
		t.Fatal(err)
	}
	if w := e.Store.Watchers("beta"); len(w) != 0 {
		t.Fatalf("a skip watched: %v", w)
	}
	if _, err := e.Core.SetApplication(ctx, "alice", "j1", "shortlist", nil); err != nil {
		t.Fatal(err)
	}
	if w := e.Store.Watchers("acme"); !slices.Equal(w, []string{"alice"}) {
		t.Fatalf("shortlist did not watch: %v", w)
	}
	// An unwatch is the owner's choice: moving on to applied does not re-watch.
	if err := e.Core.WatchCompany(ctx, "alice", "acme", false); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Core.SetApplication(ctx, "alice", "j1", "applied", nil); err != nil {
		t.Fatal(err)
	}
	if w := e.Store.Watchers("acme"); len(w) != 0 {
		t.Fatalf("re-watched after unwatch: %v", w)
	}
	// A company ingest does not know never blocks the shortlist.
	if _, err := e.Core.SetApplication(ctx, "alice", "j3", "shortlist", nil); err != nil {
		t.Fatal(err)
	}
}

func TestWatchFailureLeavesStateForRetry(t *testing.T) {
	e := testutil.New()
	_, c := profileFor(t, e)
	e.Store.PutCompany("acme")
	deliverJob(t, e, "j1", testutil.Toward(c, 0.9, 80), withCompany(job("junior"), "acme"))
	e.Store.Fail = errors.New("firestore down")
	if _, err := e.Core.SetApplication(ctx, "alice", "j1", "shortlist", nil); err == nil {
		t.Fatal("want the store failure")
	}
	e.Store.Fail = nil
	if _, err := e.Core.SetApplication(ctx, "alice", "j1", "shortlist", nil); err != nil {
		t.Fatal(err)
	}
	if w := e.Store.Watchers("acme"); len(w) != 1 {
		t.Fatalf("retry did not watch: %v", w)
	}
}

func TestWatchCompanyChecksAndDeleteUnwatches(t *testing.T) {
	e := testutil.New()
	e.Store.PutCompany("acme")
	if err := e.Core.WatchCompany(ctx, "alice", "acme", true); code(err) != "not_found" {
		t.Fatalf("no profile: %v", err)
	}
	profileFor(t, e)
	for _, bad := range []string{"", "a/b"} {
		if err := e.Core.WatchCompany(ctx, "alice", bad, true); code(err) != "invalid" {
			t.Errorf("%q: %v", bad, err)
		}
	}
	if err := e.Core.WatchCompany(ctx, "alice", "nope", true); code(err) != "not_found" {
		t.Fatalf("unknown company: %v", err)
	}
	if err := e.Core.WatchCompany(ctx, "alice", "acme", true); err != nil {
		t.Fatal(err)
	}
	if err := e.Core.WatchCompany(ctx, "alice", "acme", true); err != nil {
		t.Fatal("watching twice must be fine")
	}
	if err := e.Core.DeleteProfile(ctx, "alice"); err != nil {
		t.Fatal(err)
	}
	if w := e.Store.Watchers("acme"); len(w) != 0 {
		t.Fatalf("DELETE /profile left the uid in watched_by: %v", w)
	}
}

// Live deploy: companies outside the seeded list (Workable, HN) 404ed on
// watch. A company on one of the owner's own jobs is created on watch,
// named from that job; an id the owner has never seen stays not_found.
func TestWatchCreatesACompanyFromTheOwnersJob(t *testing.T) {
	e := testutil.New()
	_, c := profileFor(t, e)
	deliverJob(t, e, "j1", testutil.Toward(c, 0.9, 80), withCompany(job("junior"), "wk-newco"))
	deliverJob(t, e, "j2", testutil.Toward(c, 0.9, 81), withCompany(job("junior"), "hn-other"))
	if err := e.Core.WatchCompany(ctx, "alice", "wk-newco", true); err != nil {
		t.Fatal(err)
	}
	if w := e.Store.Watchers("wk-newco"); !slices.Equal(w, []string{"alice"}) || e.Store.CompanyName("wk-newco") != "Acme" {
		t.Fatalf("watchers %v name %q", w, e.Store.CompanyName("wk-newco"))
	}
	if err := e.Core.WatchCompany(ctx, "alice", "made-up", true); code(err) != "not_found" {
		t.Fatalf("an id from no job of hers: %v", err)
	}
	if err := e.Core.WatchCompany(ctx, "bob", "wk-newco", true); code(err) != "not_found" {
		t.Fatalf("bob has no profile: %v", err)
	}
	// Auto-watch on shortlist creates it too.
	if _, err := e.Core.SetApplication(ctx, "alice", "j2", "shortlist", nil); err != nil {
		t.Fatal(err)
	}
	if w := e.Store.Watchers("hn-other"); !slices.Equal(w, []string{"alice"}) {
		t.Fatalf("auto-watch: %v", w)
	}
	// Unwatching a company with no doc is a no-op.
	if err := e.Core.WatchCompany(ctx, "alice", "made-up", false); err != nil {
		t.Fatal(err)
	}
}
