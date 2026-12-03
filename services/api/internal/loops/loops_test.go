package loops

import (
	"context"
	"testing"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/store"
)

var now = time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)

type sightings []Sighting

func (s sightings) Sightings(_ context.Context, _ string, since time.Time) ([]Sighting, error) {
	var out []Sighting
	for _, x := range s {
		if !x.BaselineAt.Before(since) {
			out = append(out, x)
		}
	}
	return out, nil
}

func had(leadH float64, postedBeforeSeen time.Duration) Sighting {
	alert := now.Add(-time.Hour)
	seen := alert.Add(-time.Duration(leadH * float64(time.Hour)))
	lead := int64(alert.Sub(seen) / time.Second)
	return Sighting{Source: "linkedin_alert", BaselineAt: alert, OursFirst: &seen, LeadS: &lead,
		PostedAt: seen.Add(-postedBeforeSeen).Format(time.RFC3339)}
}

func missed() Sighting { return Sighting{Source: "linkedin_alert", BaselineAt: now.Add(-time.Hour)} }

func TestFirstToKnowCountsOnlyJobsPostedWhileWeSwept(t *testing.T) {
	sg := []Sighting{had(2, time.Hour), had(10, time.Hour), had(6, 0), missed(), missed(),
		had(50, 10*24*time.Hour), // backlog from a new source: left out
		{Source: "capture", BaselineAt: now},
		{Source: "linkedin_alert", BaselineAt: now.Add(-40 * 24 * time.Hour)}} // outside 30 d
	s := &Service{Store: store.NewMem(), Sightings: sightings(sg), Now: func() time.Time { return now }}
	got, err := s.Loops(context.Background(), "alice")
	if err != nil {
		t.Fatal(err)
	}
	f := got.First
	if f.N != 6 || f.Counted != 5 || f.HadFirst != 3 || f.Missed != 2 || f.Backlog != 1 || f.Share != 0.6 || f.LeadMedH != 6 || !f.Enough {
		t.Fatalf("%+v", f)
	}
}

func TestNotEnoughDataBelowFive(t *testing.T) {
	s := &Service{Store: store.NewMem(), Sightings: sightings{had(3, 0), missed()}, Now: func() time.Time { return now }}
	got, _ := s.Loops(context.Background(), "alice")
	if got.First.Enough || got.Right.Enough || got.Honest.Enough || got.MinN != 5 || got.Days != 30 {
		t.Fatalf("%+v", got)
	}
}

func TestRightForYouAndNeverInvents(t *testing.T) {
	ctx := context.Background()
	m := store.NewMem()
	if err := m.PutProfile(ctx, store.Profile{UID: "alice", SubID: "sub", Threshold: 0.6}); err != nil {
		t.Fatal(err)
	}
	at := now.Add(-time.Hour).Format(time.RFC3339Nano)
	for i, sc := range []float64{0.7, 0.7, 0.7, 0.7, 0.7, 0.7, 0.5} {
		id := string(rune('a' + i))
		d := store.Delivery{ID: store.DeliveryID("sub", id), SubID: "sub", OwnerUID: "alice", EventID: id, Kind: "job", Score: sc, Hops: store.Hops{Delivered: at}}
		if sc < 0.6 {
			d.BelowBar = true
		}
		if err := m.CreateDelivery(ctx, d); err != nil {
			t.Fatal(err)
		}
	}
	senior, stack := "too_senior", "wrong_stack"
	for _, a := range []store.Application{
		{EventID: "a", State: "applied"}, {EventID: "b", State: "shortlist"},
		{EventID: "c", State: "skipped", SkipReason: &senior}, {EventID: "d", State: "skipped", SkipReason: &stack},
		{EventID: "e", State: "skipped", SkipReason: &senior},
	} {
		a.UID, a.ID, a.UpdatedAt = "alice", store.UserDocID("alice", a.EventID), now
		if err := m.PutApplication(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	refused := store.Rung{Guard: store.Guard{OK: false, Reasons: []string{"adds_facts"}}}
	ok := store.Rung{Guard: store.Guard{OK: true, ClaimOK: true}}
	tl := store.Tailoring{ID: store.UserDocID("alice", "a"), UID: "alice", EventID: "a", CreatedAt: now,
		Bullets: []store.TailoredBullet{{Ladder: []store.Rung{ok, refused, ok}}, {Ladder: []store.Rung{ok, ok}}},
		Cover:   &store.CoverNote{Checks: []store.SentenceCheck{{Supported: true}, {Supported: false}, {Supported: true}}}}
	if err := m.CreateTailoring(ctx, tl); err != nil {
		t.Fatal(err)
	}
	s := &Service{Store: m, Sightings: sightings{}, Now: func() time.Time { return now }}
	got, err := s.Loops(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	r := got.Right
	if r.Shown != 6 || r.Kept != 2 || r.KeptShare != 0.33 || r.Skips != 3 || r.WrongLevel != 2 || r.WrongShare != 0.67 || !r.Enough {
		t.Fatalf("right %+v", r)
	}
	h := got.Honest
	if h.Versions != 5 || h.Refused != 1 || h.Sentences != 3 || h.Flagged != 1 || !h.Enough {
		t.Fatalf("honest %+v", h)
	}
}
