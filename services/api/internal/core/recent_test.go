package core_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/core"
	"github.com/esharif20/wavelength/services/api/internal/store"
	"github.com/esharif20/wavelength/services/api/internal/testutil"
)

// JR-66: each search is remembered as a lightweight job subscription
// (one per owner and normalised text, at most 5, 7 days) in the normal
// match path; GET /search/{id}/new lists what arrived since the owner last
// looked, once.
func TestRememberSearchAndNew(t *testing.T) {
	ctx := context.Background()
	e := testutil.New()
	if _, err := e.Core.UploadCV(ctx, "alice", "\\begin{document}x\\end{document}"); err != nil {
		t.Fatal(err)
	}
	base := testutil.RandUnit(9)
	id, err := e.Core.RememberSearch(ctx, "alice", "Rust  Compilers", nil, base)
	if err != nil {
		t.Fatal(err)
	}
	if again, err := e.Core.RememberSearch(ctx, "alice", " rust compilers", nil, base); err != nil || again != id {
		t.Fatalf("same text: %s %s %v", id, again, err)
	}
	sub, err := e.Store.GetSubscription(ctx, id)
	if err != nil || sub.Kind != store.KindSearch || !sub.Recent || sub.ExpiresAt == nil || sub.OwnerUID != "alice" {
		t.Fatalf("%+v %v", sub, err)
	}
	// It is in the index: an event near the query matches it.
	if _, ms := e.MatchIndex(base); !matched(ms, id) {
		t.Fatal("not in the index")
	}
	// Nothing new yet; then a delivery arrives.
	if n, err := e.Core.NewForSearch(ctx, "alice", id); err != nil || len(n.Jobs) != 0 {
		t.Fatalf("%+v %v", n, err)
	}
	e.Clock.Add(time.Minute)
	d := store.Delivery{ID: store.DeliveryID(id, "j1"), SubID: id, OwnerUID: "alice", EventID: "j1", Kind: "job", Score: 0.8,
		Event: store.DeliveryEvent{Title: "Compiler Engineer"}, Hops: store.Hops{Delivered: e.Clock.Now().UTC().Format(time.RFC3339Nano)}}
	if err := e.Store.CreateDelivery(ctx, d); err != nil {
		t.Fatal(err)
	}
	e.Clock.Add(time.Minute)
	n, err := e.Core.NewForSearch(ctx, "alice", id)
	if err != nil || len(n.Jobs) != 1 || n.Jobs[0].Title != "Compiler Engineer" {
		t.Fatalf("%+v %v", n, err)
	}
	if n, _ := e.Core.NewForSearch(ctx, "alice", id); len(n.Jobs) != 0 {
		t.Fatal("seen twice")
	}
	if _, err := e.Core.NewForSearch(ctx, "bob", id); err == nil {
		t.Fatal("bob read alice's search")
	}
	// At most 5: the oldest goes.
	for i := range 5 {
		e.Clock.Add(time.Minute)
		if _, err := e.Core.RememberSearch(ctx, "alice", fmt.Sprintf("query %d", i), nil, testutil.RandUnit(uint64(20+i))); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.Store.GetSubscription(ctx, id); err == nil {
		t.Fatal("oldest kept")
	}
	subs, _ := e.Store.ListSubscriptions(ctx, "alice")
	recent := 0
	for _, s := range subs {
		if s.Recent {
			recent++
		}
	}
	if recent != core.MaxRecentSearches {
		t.Fatalf("%d recent", recent)
	}
	// After 7 days unused it expires.
	e.Clock.Add(core.RecentSearchTTL + time.Hour)
	if _, err := e.Core.RememberSearch(ctx, "alice", "fresh", nil, base); err != nil {
		t.Fatal(err)
	}
	subs, _ = e.Store.ListSubscriptions(ctx, "alice")
	recent = 0
	for _, s := range subs {
		if s.Recent {
			recent++
		}
	}
	if recent != 1 {
		t.Fatalf("expired kept: %d", recent)
	}
}

func matched(ms map[string]core.Match, id string) bool {
	_, ok := ms[id]
	return ok
}
