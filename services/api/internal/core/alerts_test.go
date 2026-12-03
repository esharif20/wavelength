package core_test

import (
	"testing"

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
