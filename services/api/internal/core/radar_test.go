package core_test

import (
	"testing"

	"github.com/esharif20/wavelength/services/api/internal/core"
	"github.com/esharif20/wavelength/services/api/internal/store"
	"github.com/esharif20/wavelength/services/api/internal/testutil"
)

// A job Event never becomes a Delivery on a research or sandbox
// subscription, even when a router (an older snapshot, a deploy in flight)
// names it: the matcher's radar check is backed up where Deliveries are written.
func TestJobEventNeverDeliveredToResearchSub(t *testing.T) {
	e := testutil.New()
	sub, ev := deliverable(t, e)
	m := e.Matches("job1", ev, e.Clock.Now(), nil)
	m.Event.JobInfo = core.JobInfo{Kind: "job", Lifecycle: "opened"}
	m.Matches = []core.Match{{SubID: sub.ID, Score: 0.8, Threshold: 0.5}}
	if err := e.Core.HandleMatches(ctx, m); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Store.GetDelivery(ctx, store.DeliveryID(sub.ID, "job1")); err == nil {
		t.Fatal("job delivered to a research subscription")
	}
	// A research Event still is.
	if err := e.Core.HandleMatches(ctx, e.Matches("paper1", ev, e.Clock.Now(), nil)); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Store.GetDelivery(ctx, store.DeliveryID(sub.ID, "paper1")); err != nil {
		t.Fatalf("research delivery: %v", err)
	}
}

// Replay (the sandbox and research preview) scores only Events of the
// subscription's radar.
func TestReplaySkipsJobsForResearchSub(t *testing.T) {
	e := testutil.New()
	sub, ev := deliverable(t, e)
	job := e.Matches("job1", ev, e.Clock.Now(), nil)
	job.Event.JobInfo = core.JobInfo{Kind: "job", Lifecycle: "opened"}
	job.Matches = nil
	if err := e.Core.HandleMatches(ctx, job); err != nil {
		t.Fatal(err)
	}
	paper := e.Matches("paper1", ev, e.Clock.Now(), nil)
	paper.Matches = nil
	if err := e.Core.HandleMatches(ctx, paper); err != nil {
		t.Fatal(err)
	}
	got, err := e.Core.Replay(ctx, sub, 7)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Event.ID != "paper1" {
		t.Fatalf("replay %+v", got)
	}
	// After a restart the archive is reloaded from Firestore: still no job.
	fresh := &core.Service{Store: e.Store, Blob: e.Blob, Index: e.Core.Index, Concepts: testutil.Concepts(), Embed: e.Embed, Now: e.Clock.Now}
	got, err = fresh.Replay(ctx, sub, 7)
	if err != nil || len(got) != 1 || got[0].Event.ID != "paper1" {
		t.Fatalf("replay after reload %+v %v", got, err)
	}
}
