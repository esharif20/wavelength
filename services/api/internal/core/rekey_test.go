package core_test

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
	e.Core.LiveTwin = func(_ context.Context, u, _ string) (string, bool, error) {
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

// A real pair from the 2026-12-03 burst: ingest stored the old id with the
// Workable feed's padded URL and the new id with it trimmed. A 'closed' for
// either id is ignored while the other is open, whichever side is padded.
// The Mem store matches URLs exactly, as Firestore's equality query does.
func TestRekeyPaddedPair(t *testing.T) {
	const (
		trimmed = "https://apply.workable.com/j/85A14A8F39"
		padded  = "\n      https://apply.workable.com/j/85A14A8F39\n    "
		oldID   = "40f8da884be4cb48"
		newID   = "c79f1ba6b6532fa1"
	)
	e := testutil.New()
	e.Store.IngestEvent(oldID, padded, "opened")
	e.Store.IngestEvent(newID, trimmed, "opened")
	for _, c := range []struct{ id, url string }{{newID, trimmed}, {oldID, padded}} {
		_, _, drop, err := e.Core.Rekey(ctx, c.id, "closed", c.url)
		if err != nil || !drop {
			t.Errorf("closing %s (%q) while its twin is open: drop %v, %v", c.id, c.url, drop, err)
		}
	}
	// Other padding ingest's query cannot guess: the api's own archive
	// index, normalised on both sides, still knows the open twin.
	e.Store.IngestEvent(oldID, " \t"+trimmed+"  ", "opened")
	e.Core.OpenByURL = func(_ context.Context, url, except string) (bool, error) {
		return except == newID && url == trimmed, nil
	}
	if _, _, drop, _ := e.Core.Rekey(ctx, newID, "closed", trimmed); !drop {
		t.Error("archive twin not consulted")
	}
}

// Order independence: Pub/Sub does not keep order, so a twin pair's
// 'opened' (new id) and 'closed' (old id) may arrive either way round.
// Both orders leave the owner one open card under the old id and none for
// the new one (2026-12-03: closes that arrived first erased the twin and
// let the opened through as new).
func TestTwinPairOrderIndependent(t *testing.T) {
	const (
		trimmed = "https://apply.workable.com/j/85A14A8F39"
		padded  = "\n      " + trimmed + "\n    "
	)
	state := func(order []string) (bool, bool) {
		e := testutil.New()
		c := cvVector(e)
		p, err := e.Core.UploadCV(ctx, "alice", cvTex)
		if err != nil {
			t.Fatal(err)
		}
		a := &search.Archive{Blob: e.Blob, Lister: search.MemLister{Mem: e.Blob}, Now: e.Clock.Now}
		e.Core.LiveTwin, e.Core.OpenByURL = a.LiveTwin, a.OpenTwin
		v := testutil.Toward(c, 0.95, 3)
		msg := func(id, life, url string) core.Matches {
			m := e.Matches(id, v, e.Clock.Now(), nil)
			m.Event.URL = url
			m.Event.JobInfo = core.JobInfo{Kind: "job", Lifecycle: life}
			return m
		}
		// The old id is live and delivered; ingest then holds both docs.
		if err := a.Put(ctx, search.Job{EventID: "old", Lifecycle: "opened", URL: padded, Vector: v}); err != nil {
			t.Fatal(err)
		}
		if err := a.WarmURLs(ctx); err != nil {
			t.Fatal(err)
		}
		if err := e.Core.HandleMatches(ctx, msg("old", "opened", padded)); err != nil {
			t.Fatal(err)
		}
		e.Store.IngestEvent("old", padded, "closed")
		e.Store.IngestEvent("new", trimmed, "opened")
		for _, step := range order {
			e.Clock.Add(time.Minute)
			m := msg("new", "opened", trimmed)
			if step == "close-old" {
				m = msg("old", "closed", padded)
			}
			if err := e.Core.HandleMatches(ctx, m); err != nil {
				t.Fatal(err)
			}
		}
		old, err := e.Store.GetDelivery(ctx, store.DeliveryID(p.SubID, "old"))
		_, nerr := e.Store.GetDelivery(ctx, store.DeliveryID(p.SubID, "new"))
		return err == nil && old.ClosedAt == nil, errors.Is(nerr, store.ErrNotFound)
	}
	for _, order := range [][]string{{"open-new", "close-old"}, {"close-old", "open-new"}} {
		if oldOpen, noNew := state(order); !oldOpen || !noNew {
			t.Errorf("%v: old card open %v, no new card %v", order, oldOpen, noNew)
		}
	}
}
