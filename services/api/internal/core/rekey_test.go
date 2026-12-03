package core_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/core"
	"github.com/esharif20/wavelength/services/api/internal/store"
	"github.com/esharif20/wavelength/services/api/internal/testutil"
)

// 2026-12-03 re-key: the same posting again as 'opened' under a new id is a
// refresh of the owner's existing card, never a new delivery; the old id's
// 'closed' is ignored while ingest has the posting open under the new id.
func TestRekeyedPostingReachesNoOne(t *testing.T) {
	e := testutil.New()
	c := cvVector(e)
	p, err := e.Core.UploadCV(ctx, "alice", cvTex)
	if err != nil {
		t.Fatal(err)
	}
	const url = "https://apply.workable.com/j/85A14A8F39"
	job := func(id, lifecycle, published, u string) core.Matches {
		m := e.Matches(id, testutil.Toward(c, 0.95, 3), e.Clock.Now(), nil)
		m.Event.URL, m.Event.PublishedAt = u, published
		m.Event.JobInfo = core.JobInfo{Kind: "job", Lifecycle: lifecycle}
		return m
	}
	if err := e.Core.HandleMatches(ctx, job("old1", "opened", "", "\n  "+url+"\n ")); err != nil {
		t.Fatal(err)
	}
	e.Core.LiveByURL = func(_ context.Context, u string) (string, bool, error) {
		return "old1", u == url || u == "\n  "+url+"\n ", nil
	}
	e.Clock.Add(time.Hour)
	if err := e.Core.HandleMatches(ctx, job("new1", "opened", "2026-12-01T09:12:00Z", url)); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Store.GetDelivery(ctx, store.DeliveryID(p.SubID, "new1")); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("re-keyed posting delivered: %v", err)
	}
	d, _ := e.Store.GetDelivery(ctx, store.DeliveryID(p.SubID, "old1"))
	if d.Event.PublishedAt != "2026-12-01T09:12:00Z" {
		t.Fatalf("card not refreshed: %+v", d.Event)
	}
	e.Store.IngestEvent("new1", url, "opened")
	if err := e.Core.HandleMatches(ctx, job("old1", "closed", "", "\n  "+url+"\n ")); err != nil {
		t.Fatal(err)
	}
	if d, _ := e.Store.GetDelivery(ctx, store.DeliveryID(p.SubID, "old1")); d.ClosedAt != nil {
		t.Fatal("closed while open under its new id")
	}
	// With no open twin, a closing closes.
	e.Store.IngestEvent("new1", url, "closed")
	if err := e.Core.HandleMatches(ctx, job("old1", "closed", "", url)); err != nil {
		t.Fatal(err)
	}
	if d, _ := e.Store.GetDelivery(ctx, store.DeliveryID(p.SubID, "old1")); d.ClosedAt == nil {
		t.Fatal("real close ignored")
	}
}
