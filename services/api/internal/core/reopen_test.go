package core_test

import (
	"testing"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/core"
	"github.com/esharif20/wavelength/services/api/internal/store"
	"github.com/esharif20/wavelength/services/api/internal/testutil"
)

// A close is reversible: an 'opened' for a closed id (ingest reopens a
// job it had closed, or a wrong close is undone) clears closed_at on the
// owner's delivery and application. On 2026-12-03 four wrong closes had
// to be cleared by hand.
func TestOpenedClearsAClose(t *testing.T) {
	e := testutil.New()
	c := cvVector(e)
	p, err := e.Core.UploadCV(ctx, "alice", cvTex)
	if err != nil {
		t.Fatal(err)
	}
	msg := func(lifecycle string) core.Matches {
		m := e.Matches("j1", testutil.Toward(c, 0.95, 3), e.Clock.Now(), nil)
		m.Event.URL = "https://apply.workable.com/j/AB12"
		m.Event.JobInfo = core.JobInfo{Kind: "job", Lifecycle: lifecycle}
		return m
	}
	if err := e.Core.HandleMatches(ctx, msg("opened")); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Core.SetApplication(ctx, "alice", "j1", "shortlist", nil); err != nil {
		t.Fatal(err)
	}
	e.Clock.Add(time.Hour)
	if err := e.Core.HandleMatches(ctx, msg("closed")); err != nil {
		t.Fatal(err)
	}
	d, _ := e.Store.GetDelivery(ctx, store.DeliveryID(p.SubID, "j1"))
	if d.ClosedAt == nil {
		t.Fatal("not closed")
	}
	e.Clock.Add(time.Hour)
	if err := e.Core.HandleMatches(ctx, msg("opened")); err != nil {
		t.Fatal(err)
	}
	d, _ = e.Store.GetDelivery(ctx, store.DeliveryID(p.SubID, "j1"))
	apps, _ := e.Store.ListApplications(ctx, "alice")
	if d.ClosedAt != nil || len(apps) != 1 || apps[0].ClosedAt != nil {
		t.Fatalf("still closed: delivery %v, apps %+v", d.ClosedAt, apps)
	}
}
