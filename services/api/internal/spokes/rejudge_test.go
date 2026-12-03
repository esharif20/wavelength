package spokes_test

import (
	"testing"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/core"
	"github.com/esharif20/wavelength/services/api/internal/search"
	"github.com/esharif20/wavelength/services/api/internal/store"
	"github.com/esharif20/wavelength/services/api/internal/testutil"
	"github.com/esharif20/wavelength/services/api/internal/verdict"
)

// JR-59: the inbox re-judges deliveries already made. An avoid phrase
// added after a job was delivered hides it (counted in hidden_by), its
// removal brings the job back, and a facts change re-bands it, with no
// new delivery.
func TestInboxRejudgesListedDeliveries(t *testing.T) {
	f := newFixture(t)
	v, err := f.ps.Load(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	betting := testutil.RandUnit(77)
	now := f.e.Clock.Now().Format(time.RFC3339)
	phd := verdict.Stated{Kind: "degree", Value: "phd", Essential: true, Quote: "You hold a PhD."}
	job := search.Job{EventID: "bet", Title: "Graduate Software Engineer, Sportsbook", Lifecycle: "opened", PublishedAt: now,
		Vector: testutil.Toward(betting, 0.97, 78), Stated: []verdict.Stated{phd}}
	if err := f.a.Put(ctx, job); err != nil {
		t.Fatal(err)
	}
	d := store.Delivery{ID: store.DeliveryID(v.Profile.SubID, "bet"), SubID: v.Profile.SubID, OwnerUID: "alice", EventID: "bet", Kind: "job",
		Score: 0.99, Threshold: 0.5, Hops: store.Hops{Delivered: f.e.Clock.Now().UTC().Format(time.RFC3339Nano)},
		Event: store.DeliveryEvent{Title: job.Title, PublishedAt: now}, Verdict: &store.Verdict{Show: true}}
	if err := f.e.Store.CreateDelivery(ctx, d); err != nil {
		t.Fatal(err)
	}
	listed := func() (core.InboxItem, bool, core.Inbox) {
		in, err := f.e.Core.Inbox(ctx, "alice", "")
		if err != nil {
			t.Fatal(err)
		}
		if err := f.sp.Dots(ctx, "alice", &in); err != nil {
			t.Fatal(err)
		}
		for _, it := range append(append(append([]core.InboxItem{}, in.Top...), in.Below.Items...), in.Older.Items...) {
			if it.EventID == "bet" {
				return it, true, in
			}
		}
		return core.InboxItem{}, false, in
	}
	if it, ok, _ := listed(); !ok || it.Verdict.Eligibility.Band != verdict.Eligible {
		t.Fatalf("before: listed %v %+v", ok, it.Verdict)
	}

	a, err := f.e.Core.AddAvoid(ctx, "alice", "betting firms", betting)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, in := listed(); ok || in.HiddenBy[verdict.RuleAvoid] != 1 {
		t.Fatalf("after avoid: listed %v, hidden_by %v", ok, in.HiddenBy)
	}
	if err := f.e.Core.DeleteAvoid(ctx, "alice", a.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := listed(); !ok {
		t.Fatal("removing the avoid phrase did not bring the job back")
	}

	if _, err := f.e.Core.SetFacts(ctx, "alice", store.Facts{DegreeLevel: "bachelor"}); err != nil {
		t.Fatal(err)
	}
	it, ok, _ := listed()
	if !ok || it.Verdict.Eligibility.Band != verdict.Blocked || it.Verdict.Eligibility.Blocker.Quote != phd.Quote {
		t.Fatalf("after facts: listed %v %+v", ok, it.Verdict)
	}
}
