package market

import (
	"context"
	"errors"
	"testing"

	"github.com/esharif20/wavelength/services/api/internal/core"
	"github.com/esharif20/wavelength/services/api/internal/search"
	"github.com/esharif20/wavelength/services/api/internal/store"
	"github.com/esharif20/wavelength/services/api/internal/testutil"
)

func TestCountRanksByDistinctCompanies(t *testing.T) {
	jobs := []search.Job{
		{EventID: "1", Company: search.Company{ID: "monzo"}, Skills: []string{"Go", "Kubernetes"}},
		{EventID: "2", Company: search.Company{ID: "monzo"}, Skills: []string{"Go", "Kubernetes"}},
		{EventID: "3", Company: search.Company{ID: "monzo"}, Skills: []string{"Kubernetes"}},
		{EventID: "4", Company: search.Company{ID: "wise"}, Skills: []string{"Go"}},
		{EventID: "5", Company: search.Company{Name: "HN Startup"}, Skills: []string{"Rust"}},
	}
	got := Count(jobs)
	// Go: 2 companies, 3 jobs; Kubernetes: 1 company, 3 jobs; Rust: 1, 1.
	if len(got) != 3 || got[0].Skill != "Go" || got[0].Companies != 2 || got[0].Jobs != 3 || !got[0].Repeat {
		t.Fatalf("%+v", got)
	}
	if got[1].Skill != "Kubernetes" || got[1].Companies != 1 || got[1].Repeat || got[2].Skill != "Rust" {
		t.Fatalf("%+v", got)
	}
}

func TestMarketScopesAndCoverage(t *testing.T) {
	ctx := context.Background()
	e := testutil.New()
	p, err := e.Core.UploadCV(ctx, "alice", "\\begin{document}x\\end{document}")
	if err != nil {
		t.Fatal(err)
	}
	ps := &search.Profiles{Store: e.Store, Blob: e.Blob, Concepts: testutil.Concepts()}
	v, err := ps.Load(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	// "Go" embeds next to the first bullet, "COBOL" far from every bullet.
	e.Embed.Vectors["Go"] = testutil.Toward(v.BulletVecs[0], 0.9, 11)
	e.Embed.Vectors["COBOL"] = testutil.RandUnit(12)

	a := &search.Archive{Blob: e.Blob, Lister: search.MemLister{Mem: e.Blob}, Now: e.Clock.Now}
	for _, j := range []search.Job{
		{EventID: "seen1", Company: search.Company{ID: "monzo"}, Skills: []string{"Go", "COBOL"}},
		{EventID: "seen2", Company: search.Company{ID: "wise"}, Skills: []string{"Go"}},
		{EventID: "kept", Company: search.Company{ID: "acme"}, Skills: []string{"COBOL"}},
		{EventID: "other", Company: search.Company{ID: "zzz"}, Skills: []string{"Fortran"}},
	} {
		if err := a.Put(ctx, j); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"seen1", "seen2"} {
		e.Store.CreateDelivery(ctx, store.Delivery{ID: store.DeliveryID(p.SubID, id), SubID: p.SubID, OwnerUID: "alice", EventID: id})
	}
	e.Store.PutApplication(ctx, store.Application{ID: "alice__kept", UID: "alice", EventID: "kept", State: "shortlist"})
	e.Store.PutApplication(ctx, store.Application{ID: "alice__seen2", UID: "alice", EventID: "seen2", State: "skipped"})

	s := &Service{Profiles: ps, Archive: a, Store: e.Store, Embed: e.Embed}
	seen, err := s.Market(ctx, "alice", "")
	if err != nil {
		t.Fatal(err)
	}
	if seen.Scope != ScopeSeen || seen.Jobs != 2 || len(seen.Skills) != 2 {
		t.Fatalf("seen %+v", seen)
	}
	goSkill := seen.Skills[0]
	if goSkill.Skill != "Go" || goSkill.Companies != 2 || !goSkill.Covered || goSkill.BulletID != p.Bullets[0].ID || goSkill.Best < CoverBar {
		t.Fatalf("Go %+v", goSkill)
	}
	if cobol := seen.Skills[1]; cobol.Covered || cobol.Best >= CoverBar {
		t.Fatalf("COBOL %+v", cobol)
	}
	calls := e.Embed.Calls
	for _, scope := range []string{ScopeKept, ScopeShortlist} {
		r, err := s.Market(ctx, "alice", scope)
		if err != nil {
			t.Fatal(err)
		}
		if r.Jobs != 1 || len(r.Skills) != 1 || r.Skills[0].Skill != "COBOL" {
			t.Fatalf("%s %+v", scope, r)
		}
	}
	if e.Embed.Calls != calls {
		t.Fatal("skill vectors not cached")
	}
	var ce *core.Error
	if _, err := s.Market(ctx, "alice", "everything"); !errors.As(err, &ce) || ce.Code != "invalid" {
		t.Fatalf("bad scope: %v", err)
	}
	// No CV yet: an empty answer, not an error (e2e-live #25).
	if r, err := s.Market(ctx, "bob", ""); err != nil || r.Jobs != 0 || r.Skills == nil {
		t.Fatalf("no profile: %+v %v", r, err)
	}
}
