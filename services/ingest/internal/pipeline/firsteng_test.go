package pipeline

import (
	"context"
	"testing"

	"github.com/esharif20/wavelength/services/ingest/internal/jobs"
	"github.com/esharif20/wavelength/services/ingest/internal/sources"
)

func process(t *testing.T, pl *Pipeline, src sources.Source, first bool, ps ...jobs.Posting) {
	t.Helper()
	if _, err := pl.Process(context.Background(), src, sources.Result{Postings: ps, Complete: true, FirstPoll: first}, nil); err != nil {
		t.Fatal(err)
	}
}

func TestFirstEngineeringPost(t *testing.T) {
	pl, _, _ := newPL()
	var got []string
	pl.FirstEng = func(_ context.Context, e jobs.Event) error { got = append(got, e.Title); return nil }
	sales := ghPosting("1", "Account Executive", "Sell")
	// First poll: everything is new to the radar, not new on the board.
	process(t, pl, gh, true, sales)
	process(t, pl, gh, false, sales, ghPosting("2", "Backend Engineer", "Build"), ghPosting("3", "Data Engineer", "Pipes"))
	if len(got) != 1 || got[0] != "Backend Engineer" {
		t.Fatalf("first eng posts %v, want one", got)
	}
	// The board now has engineering jobs on record: no more signals.
	process(t, pl, gh, false, sales, ghPosting("2", "Backend Engineer", "Build"), ghPosting("4", "SRE", "Run"))
	if len(got) != 1 {
		t.Fatalf("signalled again: %v", got)
	}

	// An engineering job on a board's first poll is not a signal.
	pl2, _, _ := newPL()
	pl2.FirstEng = pl.FirstEng
	got = nil
	process(t, pl2, gh, true, ghPosting("9", "Backend Engineer", "Build"))
	if len(got) != 0 {
		t.Fatalf("first poll signalled %v", got)
	}

	// Shared feeds (Workable, HN) are not one company's board.
	pl3, _, _ := newPL()
	pl3.FirstEng = pl.FirstEng
	hn := sources.HNThread()
	p := jobs.Posting{Source: "hn_hiring", SourceID: "77", Scope: hn.ID, Company: jobs.Company{Name: "Acme"},
		Title: "Backend Engineer", HTML: "Acme | Backend Engineer | London", Location: jobs.ParseLocation("London"), PublishedAt: t0}
	process(t, pl3, hn, false, p)
	if len(got) != 0 {
		t.Fatalf("HN signalled %v", got)
	}
}

func TestTitleWhitespaceCollapsed(t *testing.T) {
	pl, pub, _ := newPL()
	process(t, pl, gh, false, ghPosting("5", "\n      Regional Security &amp; Risk Manager\n    ", "Body"))
	if len(pub.msgs) != 1 || pub.msgs[0].Title != "Regional Security & Risk Manager" {
		t.Fatalf("%+v", pub.msgs)
	}
}

// JR-51: every job Event carries its role type for the matcher's filter.
func TestEventCarriesRoleType(t *testing.T) {
	pl, pub, _ := newPL()
	process(t, pl, gh, false, ghPosting("6", "Graduate Software Engineer", "Body"), ghPosting("7", "Software Engineer", "Body"))
	got := map[string]string{}
	for _, m := range pub.msgs {
		got[m.Title] = m.RoleType
	}
	if got["Graduate Software Engineer"] != "graduate" || got["Software Engineer"] != "unstated" {
		t.Fatalf("%v", got)
	}
}
