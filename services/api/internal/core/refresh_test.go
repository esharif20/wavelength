package core_test

import (
	"errors"
	"testing"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/core"
	"github.com/esharif20/wavelength/services/api/internal/store"
	"github.com/esharif20/wavelength/services/api/internal/testutil"
)

// e2e F9: a "refreshed" job (same ad, card fixed: posted date, company
// name) updates the owner's existing cards and is never a new delivery,
// so it is not new to recent searches, pushes or alerts.
func TestRefreshedFixesCardsAndDeliversNothing(t *testing.T) {
	e := testutil.New()
	c := cvVector(e)
	p, err := e.Core.UploadCV(ctx, "alice", cvTex)
	if err != nil {
		t.Fatal(err)
	}
	job := func(id, lifecycle, published, company string) core.Matches {
		m := e.Matches(id, testutil.Toward(c, 0.95, 3), e.Clock.Now(), nil)
		m.Event.PublishedAt = published
		m.Event.JobInfo = core.JobInfo{Kind: "job", Lifecycle: lifecycle}
		m.Event.JobInfo.Company = &struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		}{"acme", company}
		return m
	}
	if err := e.Core.HandleMatches(ctx, job("job1", "opened", "", "\n   Acme\n  ")); err != nil {
		t.Fatal(err)
	}
	id := store.DeliveryID(p.SubID, "job1")
	before, err := e.Store.GetDelivery(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	e.Clock.Add(time.Hour)
	if err := e.Core.HandleMatches(ctx, job("job1", "refreshed", "2026-12-01T09:12:00Z", "Acme")); err != nil {
		t.Fatal(err)
	}
	after, _ := e.Store.GetDelivery(ctx, id)
	if after.Event.PublishedAt != "2026-12-01T09:12:00Z" || after.Event.Company != "Acme" {
		t.Fatalf("card not fixed: %+v", after.Event)
	}
	if after.Hops.Delivered != before.Hops.Delivered || after.Score != before.Score {
		t.Fatalf("refresh redelivered: %+v -> %+v", before.Hops, after.Hops)
	}
	// A job the owner never had: matched, but refreshed is never delivered.
	if err := e.Core.HandleMatches(ctx, job("job2", "refreshed", "2026-12-01T09:12:00Z", "Acme")); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Store.GetDelivery(ctx, store.DeliveryID(p.SubID, "job2")); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("refreshed job delivered: %v", err)
	}
}
