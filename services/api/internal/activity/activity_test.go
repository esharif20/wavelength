package activity

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/core"
	"github.com/esharif20/wavelength/services/api/internal/search"
	"github.com/esharif20/wavelength/services/api/internal/store"
	"github.com/esharif20/wavelength/services/api/internal/testutil"
)

type memSources []Source

func (m memSources) List(context.Context) ([]Source, error) { return m, nil }

func setup(t *testing.T) (*Service, *testutil.Env, store.Profile) {
	t.Helper()
	e := testutil.New()
	p, err := e.Core.UploadCV(context.Background(), "alice", "\\begin{document}x\\end{document}")
	if err != nil {
		t.Fatal(err)
	}
	ps := &search.Profiles{Store: e.Store, Blob: e.Blob, Concepts: testutil.Concepts()}
	s := &Service{
		Profiles: ps,
		Archive:  &search.Archive{Blob: e.Blob, Lister: search.MemLister{Mem: e.Blob}, Now: e.Clock.Now},
		Store:    e.Store,
		Sources: memSources{
			{ID: "lever:palantir", Outcome: "unchanged"},
			{ID: "greenhouse:monzo", Outcome: "published", Published: 3},
		},
		Now: e.Clock.Now,
	}
	return s, e, p
}

func TestActivityOutcomes(t *testing.T) {
	ctx := context.Background()
	s, e, p := setup(t)
	v, err := s.Profiles.Load(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	put := func(j search.Job) {
		t.Helper()
		if err := s.Archive.Put(ctx, j); err != nil {
			t.Fatal(err)
		}
		e.Clock.Add(time.Minute)
	}
	embed := 357
	put(search.Job{EventID: "del", Vector: testutil.Toward(v.Vector, 0.95, 1)})
	put(search.Job{EventID: "below", Vector: testutil.RandUnit(2)})
	put(search.Job{EventID: "senior", Vector: testutil.Toward(v.Vector, 0.95, 3), Attrs: map[string]string{"seniority": "senior"}})
	put(search.Job{EventID: "abroad", Vector: testutil.Toward(v.Vector, 0.95, 4), Attrs: map[string]string{"country": "US"}, EmbedMs: &embed})
	at := func(ms int) string {
		return time.Date(2026, 12, 4, 9, 0, 0, ms*int(time.Millisecond), time.UTC).Format(time.RFC3339Nano)
	}
	stamps := store.Hops{Published: at(0), Embedded: at(300), Routed: at(390), Matched: at(475)}
	for _, id := range []string{"del", "below"} {
		if err := e.Store.PutEvent(ctx, store.Event{ID: id, Hops: stamps}); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.Store.CreateDelivery(ctx, store.Delivery{ID: store.DeliveryID(p.SubID, "del"), SubID: p.SubID, OwnerUID: "alice",
		EventID: "del", Score: 0.81, Threshold: 0.69, IndexVersion: 7, Route: store.Route{Mode: "sharded"}, Hops: store.Hops{Delivered: at(1400)}}); err != nil {
		t.Fatal(err)
	}

	resp, err := s.Activity(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]Item{}
	for _, it := range resp.Events {
		got[it.EventID] = it
	}
	if d := got["del"]; d.Outcome != OutcomeDelivered || d.Score != 0.81 || d.IndexVersion != 7 {
		t.Errorf("delivered: %+v", d)
	}
	if b := got["below"]; b.Outcome != search.OutcomeBelow || b.Gap >= 0 {
		t.Errorf("below: %+v", b)
	}
	// Every hop from the router's stamps, for a job that was not delivered
	// too; the delivery hop only for the routed delivery.
	ms := func(p *int) int {
		if p == nil {
			return -1
		}
		return *p
	}
	if d := got["del"]; ms(d.EmbedMs) != 300 || ms(d.RouteMs) != 90 || ms(d.MatchMs) != 85 || ms(d.DeliverMs) != 925 {
		t.Errorf("delivered hops %v %v %v %v", ms(d.EmbedMs), ms(d.RouteMs), ms(d.MatchMs), ms(d.DeliverMs))
	}
	if b := got["below"]; ms(b.EmbedMs) != 300 || ms(b.RouteMs) != 90 || ms(b.MatchMs) != 85 || b.DeliverMs != nil {
		t.Errorf("below hops %v %v %v %v", ms(b.EmbedMs), ms(b.RouteMs), ms(b.MatchMs), ms(b.DeliverMs))
	}
	if r := got["senior"]; r.RouteMs != nil {
		t.Errorf("unstamped job got a route hop %v", *r.RouteMs)
	}
	// With no stamps on its event, the archive's embed hop stands.
	if a := got["abroad"]; ms(a.EmbedMs) != 357 || a.RouteMs != nil {
		t.Errorf("abroad hops %v %v", ms(a.EmbedMs), ms(a.RouteMs))
	}
	// The fake CV parses as grad in London, so seniority_max is junior
	// and country GB.
	if r := got["senior"]; r.Outcome != search.OutcomeRemoved || r.Rule != search.RuleSeniority {
		t.Errorf("senior: %+v", r)
	}
	if r := got["abroad"]; r.Outcome != search.OutcomeRemoved || r.Rule != search.RuleCountry {
		t.Errorf("abroad: %+v", r)
	}
	if resp.Events[0].EventID != "abroad" {
		t.Error("feed not newest first")
	}
	if len(resp.Sources) != 2 || resp.Sources[0].ID != "greenhouse:monzo" || resp.Sources[0].Published != 3 {
		t.Errorf("sources %+v", resp.Sources)
	}
	if len(resp.Deliveries) != 1 {
		t.Errorf("deliveries %+v", resp.Deliveries)
	}
}

func TestActivityFeedCapped(t *testing.T) {
	ctx := context.Background()
	s, e, _ := setup(t)
	for i := 0; i < FeedSize+5; i++ {
		s.Archive.Put(ctx, search.Job{EventID: string(rune('a'+i%26)) + string(rune('a'+i/26)), Vector: testutil.RandUnit(uint64(i))})
		e.Clock.Add(time.Second)
	}
	resp, err := s.Activity(ctx, "alice")
	if err != nil || len(resp.Events) != FeedSize {
		t.Fatalf("%d events, %v", len(resp.Events), err)
	}
}

func TestCheckNowLimitedPerOwner(t *testing.T) {
	ctx := context.Background()
	s, e, _ := setup(t)
	calls := 0
	s.Trigger = func(context.Context) error { calls++; return nil }
	if err := s.CheckNow(ctx, "alice"); err != nil {
		t.Fatal(err)
	}
	var ce *core.Error
	if err := s.CheckNow(ctx, "alice"); !errors.As(err, &ce) || ce.Code != "rate_limited" {
		t.Fatalf("second check: %v", err)
	}
	e.Clock.Add(CheckEvery)
	if err := s.CheckNow(ctx, "alice"); err != nil || calls != 2 {
		t.Fatalf("after window: %v calls=%d", err, calls)
	}
	// No profile: not found, and no sweep.
	if err := s.CheckNow(ctx, "bob"); !errors.As(err, &ce) || ce.Code != "not_found" || calls != 2 {
		t.Fatalf("no profile: %v", err)
	}
	// A failed trigger does not use up the window.
	e.Clock.Add(CheckEvery)
	s.Trigger = func(context.Context) error { return errors.New("down") }
	if err := s.CheckNow(ctx, "alice"); err == nil {
		t.Fatal("trigger error swallowed")
	}
	s.Trigger = func(context.Context) error { calls++; return nil }
	if err := s.CheckNow(ctx, "alice"); err != nil {
		t.Fatalf("retry after failed trigger: %v", err)
	}
}
