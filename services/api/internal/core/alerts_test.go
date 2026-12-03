package core_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/core"
	"github.com/esharif20/wavelength/services/api/internal/store"
	"github.com/esharif20/wavelength/services/api/internal/testutil"
)

// alertJob is a LinkedIn alert Event for v, with the matches the index gives.
func alertJob(e *testutil.Env, id string, v []float64) core.Matches {
	m := e.Matches(id, v, e.Clock.Now(), nil)
	m.Event.JobInfo = job("grad")
	m.Event.Source = core.AlertSource
	m.Event.URL = "https://www.linkedin.com/jobs/view/" + id
	return m
}

func TestAlertJobBelowBarReachesOnlyTheAlertOwnersProfile(t *testing.T) {
	e := testutil.New()
	p, c := profileFor(t, e)
	if _, err := e.Core.NewEmailIngestToken(ctx, "alice"); err != nil {
		t.Fatal(err)
	}
	text := "unrelated watched search"
	e.Embed.Vectors[text] = testutil.RandUnit(99)
	watch, err := e.Core.CreateSubscription(ctx, "alice", core.Input{Radar: "job", Text: &text})
	if err != nil {
		t.Fatal(err)
	}
	_, f := withPush(t, e)

	m := alertJob(e, "li1", testutil.Toward(c, 0.5, 80))
	if len(m.Matches) != 0 {
		t.Fatalf("fixture should be below every bar, matched %+v", m.Matches)
	}
	if err := e.Core.HandleMatches(ctx, m); err != nil {
		t.Fatal(err)
	}
	d, err := e.Store.GetDelivery(ctx, store.DeliveryID(p.SubID, "li1"))
	if err != nil {
		t.Fatal(err)
	}
	if !d.BelowBar || d.Score > 0.6 || d.Score < 0.4 || len(d.Contributions) == 0 || d.Event.LinkedInURL == "" {
		t.Fatalf("alert delivery %+v", d)
	}
	if _, err := e.Store.GetDelivery(ctx, store.DeliveryID(watch.ID, "li1")); err == nil {
		t.Fatal("watched search got a below-bar alert job")
	}
	if g := f.take(); len(g) != 0 {
		t.Fatalf("below-bar alert pushed: %+v", g)
	}

	// A board job below the bar reaches nobody.
	deliverJob(t, e, "board-low", testutil.Toward(c, 0.5, 81), job("grad"))
	if _, err := e.Store.GetDelivery(ctx, store.DeliveryID(p.SubID, "board-low")); err == nil {
		t.Fatal("a below-bar board job was delivered")
	}

	in, err := e.Core.Inbox(ctx, "alice", "24h")
	if err != nil {
		t.Fatal(err)
	}
	if len(in.Top) != 0 || in.Below.Count != 0 || in.FromLinkedIn.Count != 1 || in.FromLinkedIn.Items[0].EventID != "li1" {
		t.Fatalf("inbox %+v", in)
	}
}

func TestAlertJobFailingHardRulesIsNotDelivered(t *testing.T) {
	e := testutil.New()
	p, c := profileFor(t, e)
	if _, err := e.Core.NewEmailIngestToken(ctx, "alice"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.Core.PatchProfile(ctx, "alice", core.ProfileInput{Rules: &store.Rules{SeniorityMax: "grad"}}); err != nil {
		t.Fatal(err)
	}
	m := alertJob(e, "li-senior", testutil.Toward(c, 0.5, 82))
	m.Event.JobInfo = job("senior")
	if err := e.Core.HandleMatches(ctx, m); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Store.GetDelivery(ctx, store.DeliveryID(p.SubID, "li-senior")); err == nil {
		t.Fatal("alert job outside the hard rules was delivered")
	}
}

func TestBoardUpgradeRefreshesTheAlertDeliveryAndPushesOnce(t *testing.T) {
	e := testutil.New()
	p, c := profileFor(t, e)
	if _, err := e.Core.NewEmailIngestToken(ctx, "alice"); err != nil {
		t.Fatal(err)
	}
	_, f := withPush(t, e)
	if err := e.Core.HandleMatches(ctx, alertJob(e, "li2", testutil.Toward(c, 0.5, 83))); err != nil {
		t.Fatal(err)
	}
	id := store.DeliveryID(p.SubID, "li2")

	// Still below the bar: the score is refreshed, nothing moves or buzzes.
	deliverJob(t, e, "li2", testutil.Toward(c, 0.55, 84), job("grad"))
	d, _ := e.Store.GetDelivery(ctx, id)
	if !d.BelowBar || d.Score < 0.5 || d.Event.Source != "arxiv" || d.Event.LinkedInURL == "" {
		t.Fatalf("below-bar refresh %+v", d)
	}
	if g := f.take(); len(g) != 0 {
		t.Fatalf("below-bar refresh pushed: %+v", g)
	}

	// The full ad clears the bar: normal pick, one push, LinkedIn link kept.
	up := deliverJob(t, e, "li2", testutil.Toward(c, 0.9, 85), job("grad"))
	if len(up.Matches) == 0 {
		t.Fatal("fixture should clear the bar")
	}
	d, _ = e.Store.GetDelivery(ctx, id)
	if d.BelowBar || d.Score < 0.85 || d.Event.LinkedInURL != "https://www.linkedin.com/jobs/view/li2" {
		t.Fatalf("upgraded delivery %+v", d)
	}
	if g := f.take(); len(g) != 1 || g[0].m.EventID != "li2" {
		t.Fatalf("upgrade push %+v", g)
	}
	if err := e.Core.HandleMatches(ctx, up); err != nil { // redelivery
		t.Fatal(err)
	}
	if g := f.take(); len(g) != 0 {
		t.Fatalf("second push %+v", g)
	}
	in, _ := e.Core.Inbox(ctx, "alice", "24h")
	if len(in.Top) != 1 || in.Top[0].EventID != "li2" || in.FromLinkedIn.Count != 0 {
		t.Fatalf("inbox %+v", in)
	}
}

// TestAlertReplayDiff is JR-37's replay diff: one fictional profile, the same
// 30 board jobs and 10 alert jobs, with the alert path off (no email-ingest
// token) and on. The picks must not change; only from_linkedin fills.
func TestAlertReplayDiff(t *testing.T) {
	run := func(alerts bool) core.Inbox {
		e := testutil.New()
		_, c := profileFor(t, e)
		if _, _, err := e.Core.PatchProfile(ctx, "alice", core.ProfileInput{DailyCap: ptr(20)}); err != nil {
			t.Fatal(err)
		}
		if alerts {
			if _, err := e.Core.NewEmailIngestToken(ctx, "alice"); err != nil {
				t.Fatal(err)
			}
		}
		for i := 0; i < 30; i++ {
			deliverJob(t, e, fmt.Sprintf("board%02d", i), testutil.Toward(c, 0.4+float64(i)*0.02, uint64(200+i)), job("grad"))
		}
		for i := 0; i < 10; i++ {
			if err := e.Core.HandleMatches(ctx, alertJob(e, fmt.Sprintf("li%02d", i), testutil.Toward(c, 0.3+float64(i)*0.06, uint64(300+i)))); err != nil {
				t.Fatal(err)
			}
		}
		in, err := e.Core.Inbox(ctx, "alice", "24h")
		if err != nil {
			t.Fatal(err)
		}
		return in
	}
	off, on := run(false), run(true)
	t.Logf("off: top=%d below=%d from_linkedin=%d; on: top=%d below=%d from_linkedin=%d",
		len(off.Top), off.Below.Count, off.FromLinkedIn.Count, len(on.Top), on.Below.Count, on.FromLinkedIn.Count)
	t.Logf("top20 off: %v", ids(off.Top))
	t.Logf("top20 on:  %v", ids(on.Top))
	if !eq(ids(off.Top), ids(on.Top)) || off.FromLinkedIn.Count != 0 || on.FromLinkedIn.Count == 0 {
		t.Fatal("alert path changed the picks or added no LinkedIn group")
	}
	for _, it := range on.FromLinkedIn.Items {
		if it.Score >= it.Threshold || !it.BelowBar {
			t.Fatalf("above-bar item in from_linkedin: %+v", it)
		}
	}
}

func TestDeleteProfileRemovesBaselineSightings(t *testing.T) {
	e := testutil.New()
	profileFor(t, e)
	now := e.Clock.Now()
	for _, uid := range []string{"alice", "bob"} {
		if err := e.Store.CreateSighting(ctx, store.NewSighting(uid, "j1", "linkedin_alert", now, time.Time{})); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.Core.DeleteProfile(ctx, "alice"); err != nil {
		t.Fatal(err)
	}
	if n := len(e.Store.Sightings("alice")); n != 0 {
		t.Fatalf("%d sightings left after DELETE /profile", n)
	}
	if n := len(e.Store.Sightings("bob")); n != 1 {
		t.Fatalf("bob's sightings touched: %d", n)
	}
}
