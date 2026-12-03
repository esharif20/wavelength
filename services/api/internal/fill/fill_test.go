package fill

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/core"
	"github.com/esharif20/wavelength/services/api/internal/search"
	"github.com/esharif20/wavelength/services/api/internal/store"
	"github.com/esharif20/wavelength/services/api/internal/testutil"
)

// JR-41: a new profile's inbox is filled from the archive with the same
// rules and bar as live matching; JR-35 title rules override stale tags;
// the same company+title is picked once; the cap holds; fill_stats count
// each stage; a dry run delivers nothing; a second run adds no duplicates.
func TestFillRulesBarCapAndStats(t *testing.T) {
	ctx := context.Background()
	e := testutil.New()
	if _, err := e.Core.UploadCV(ctx, "alice", "\\begin{document}x\\end{document}"); err != nil {
		t.Fatal(err)
	}
	ps := &search.Profiles{Store: e.Store, Blob: e.Blob, Concepts: testutil.Concepts()}
	v, err := ps.Load(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	sub := v.Sub
	sub.Threshold = 0.6
	sub.Rules = &store.Rules{Country: "GB", SeniorityMax: "mid", Fields: []string{"software", "ml", "data", "infra"}}
	if err := e.Store.UpdateSubscription(ctx, sub); err != nil {
		t.Fatal(err)
	}
	p, _ := e.Store.GetProfile(ctx, "alice")
	p.DailyCap = 3
	if err := e.Store.PutProfile(ctx, p); err != nil {
		t.Fatal(err)
	}
	q := v.Vector
	gb := func(extra map[string]string) map[string]string {
		m := map[string]string{"country": "GB", "seniority": "junior", "field": "software"}
		for k, x := range extra {
			m[k] = x
		}
		return m
	}
	a := &search.Archive{Blob: e.Blob, Lister: search.MemLister{Mem: e.Blob}, Now: e.Clock.Now}
	for _, j := range []search.Job{
		{EventID: "best", Title: "Software Engineer", Company: search.Company{Name: "A"}, Vector: testutil.Toward(q, 0.95, 1), Attrs: gb(nil), Lifecycle: "opened"},
		{EventID: "dup", Title: "Software  Engineer", Company: search.Company{Name: "a"}, Vector: testutil.Toward(q, 0.94, 2), Attrs: gb(nil), Lifecycle: "opened"},
		{EventID: "ml", Title: "ML Engineer", Company: search.Company{Name: "B"}, Vector: testutil.Toward(q, 0.9, 3), Attrs: gb(map[string]string{"field": "ml"}), Lifecycle: "opened"},
		// Stored tag says junior; the title says Senior (JR-35 retag removes it).
		{EventID: "stale", Title: "Senior Software Engineer", Company: search.Company{Name: "C"}, Vector: testutil.Toward(q, 0.93, 4), Attrs: gb(nil), Lifecycle: "opened"},
		{EventID: "us", Title: "Backend Engineer", Company: search.Company{Name: "D"}, Vector: testutil.Toward(q, 0.92, 5), Attrs: gb(map[string]string{"country": "US"}), Lifecycle: "opened"},
		{EventID: "third", Title: "Backend Engineer", Company: search.Company{Name: "E"}, Vector: testutil.Toward(q, 0.8, 6), Attrs: gb(nil), Lifecycle: "opened"},
		{EventID: "fourth", Title: "Platform Engineer", Company: search.Company{Name: "F"}, Vector: testutil.Toward(q, 0.75, 7), Attrs: gb(nil), Lifecycle: "opened"},
		{EventID: "low", Title: "Data Engineer", Company: search.Company{Name: "G"}, Vector: testutil.RandUnit(8), Attrs: gb(nil), Lifecycle: "opened"},
		{EventID: "closed", Title: "Software Engineer", Company: search.Company{Name: "H"}, Vector: q, Attrs: gb(nil), Lifecycle: "closed"},
		// JR-41 changes: posted 60 days ago is left out however good; a
		// junk title is left out; an undated job ranks after every dated one.
		{EventID: "old", Title: "Compiler Engineer", Company: search.Company{Name: "I"}, Vector: q, Attrs: gb(nil), Lifecycle: "opened",
			PublishedAt: e.Clock.Now().AddDate(0, 0, -60).Format(time.RFC3339)},
		{EventID: "junk", Title: "Full-time", Company: search.Company{Name: "J"}, Vector: q, Attrs: gb(nil), Lifecycle: "opened"},
		{EventID: "undated", Title: "Go Engineer", Company: search.Company{Name: "K"}, Vector: testutil.Toward(q, 0.99, 9), Attrs: gb(nil), Lifecycle: "opened",
			PublishedAt: "0001-01-01T00:00:00Z"},
	} {
		if j.PublishedAt == "" {
			j.PublishedAt = e.Clock.Now().AddDate(0, 0, -3).Format(time.RFC3339)
		}
		if err := a.Put(ctx, j); err != nil {
			t.Fatal(err)
		}
	}
	f := &Filler{Profiles: ps, Archive: a, Core: e.Core, Now: e.Clock.Now}

	dry, err := f.Run(ctx, "alice", false)
	if err != nil {
		t.Fatal(err)
	}
	st := dry.Stats
	if st.Open != 9 || st.TooOld != 1 || st.JunkTitle != 1 || st.PassedRules != 7 || st.AboveBar != 6 || st.Picked != 3 || dry.Delivered != 0 {
		t.Fatalf("dry stats %+v delivered %d", st, dry.Delivered)
	}
	if got := ids(dry.Picks); got != "best,ml,third,fourth,undated" {
		t.Fatalf("dry picks %s", got)
	}
	// JR-51 count first: every open job by role type, before rules.
	if b := st.ByRoleType; b["junior"] != 8 || b["experienced"] != 1 || len(b) != 2 {
		t.Fatalf("by_role_type %v", b)
	}
	if ds, _ := e.Store.ListDeliveries(ctx, sub.ID, 50); len(ds) != 0 {
		t.Fatalf("dry run delivered %d", len(ds))
	}

	// Like the Firestore store, report the ID even for a missing delivery.
	e.Core.Store = idOnMiss{e.Core.Store}
	res, err := f.Run(ctx, "alice", true)
	if err != nil || res.Delivered != 3 {
		t.Fatalf("%+v %v", res, err)
	}
	for _, id := range []string{"best", "ml", "third"} {
		d, err := e.Store.GetDelivery(ctx, store.DeliveryID(sub.ID, id))
		if err != nil || d.Route.Mode != "fill" {
			t.Fatalf("%s: %+v %v", id, d.Route, err)
		}
	}
	if _, err := e.Store.GetDelivery(ctx, store.DeliveryID(sub.ID, "stale")); err == nil {
		t.Fatal("stale senior tag delivered")
	}
	p, _ = e.Store.GetProfile(ctx, "alice")
	if p.FillStats == nil || p.FillStats.Picked != 3 || p.FillStats.Open != 9 || p.FillStats.StretchIgnored {
		t.Fatalf("fill_stats %+v", p.FillStats)
	}
	again, err := f.Run(ctx, "alice", true)
	if err != nil || again.Delivered != 0 {
		t.Fatalf("second run %+v %v", again, err)
	}
	// A stretch with no target role has no effect, and the stats say so.
	p.Stretch, p.TargetRole = 0.4, ""
	if err := e.Store.PutProfile(ctx, p); err != nil {
		t.Fatal(err)
	}
	if r, _ := f.Run(ctx, "alice", false); !r.Stats.StretchIgnored {
		t.Fatalf("stretch_ignored not set: %+v", r.Stats)
	}
}

func TestRetag(t *testing.T) {
	got := Retag("Senior Data Engineer", map[string]string{"seniority": "junior", "field": "software", "country": "GB"})
	if got["seniority"] != "senior" || got["field"] != "data" || got["country"] != "GB" {
		t.Fatalf("%v", got)
	}
	if r := Retag("Graduate Engineer", nil)["role_type"]; r != "graduate" {
		t.Fatalf("role_type %q", r)
	}
	keep := Retag("Wizard", map[string]string{"seniority": "junior", "field": "software"})
	if keep["seniority"] != "junior" || keep["field"] != "software" {
		t.Fatalf("%v", keep)
	}
}

func ids(ps []Pick) string {
	s := ""
	for i, p := range ps {
		if i > 0 {
			s += ","
		}
		s += p.EventID
	}
	return s
}

type idOnMiss struct{ store.Store }

func (s idOnMiss) GetDelivery(ctx context.Context, id string) (store.Delivery, error) {
	d, err := s.Store.GetDelivery(ctx, id)
	d.ID = id
	return d, err
}

// Queued fills: a redelivered message for a profile state already filled
// is skipped, a changed state (rules, weights, bar) fills again, and
// concurrent messages run one at a time.
func TestRunQueuedCoalescesAndSerialises(t *testing.T) {
	ctx := context.Background()
	e := testutil.New()
	if _, err := e.Core.UploadCV(ctx, "alice", "\\begin{document}x\\end{document}"); err != nil {
		t.Fatal(err)
	}
	ps := &search.Profiles{Store: e.Store, Blob: e.Blob, Concepts: testutil.Concepts()}
	a := &search.Archive{Blob: e.Blob, Lister: search.MemLister{Mem: e.Blob}, Now: e.Clock.Now}
	f := &Filler{Profiles: ps, Archive: a, Core: e.Core, Now: e.Clock.Now}
	if _, skipped, err := f.RunQueued(ctx, "alice"); err != nil || skipped {
		t.Fatalf("first: %v %v", skipped, err)
	}
	var wg sync.WaitGroup
	var ran atomic.Int32
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, skipped, err := f.RunQueued(ctx, "alice"); err != nil {
				t.Error(err)
			} else if !skipped {
				ran.Add(1)
			}
		}()
	}
	wg.Wait()
	if ran.Load() != 0 {
		t.Fatalf("%d redeliveries filled again", ran.Load())
	}
	th := 0.6
	if _, _, err := e.Core.PatchProfile(ctx, "alice", core.ProfileInput{Threshold: &th}); err != nil {
		t.Fatal(err)
	}
	if _, skipped, err := f.RunQueued(ctx, "alice"); err != nil || skipped {
		t.Fatalf("after a change: %v %v", skipped, err)
	}
	if _, _, err := f.RunQueued(ctx, "nobody"); err == nil {
		t.Fatal("missing profile")
	}
}
