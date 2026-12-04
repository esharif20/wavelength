package pipeline

import (
	"context"
	"fmt"
	"testing"

	"github.com/esharif20/wavelength/services/ingest/internal/jobs"
)

// alertDoc is what the api's emailingest writes to events/{id} for a
// LinkedIn alert job (title only, no board): ingest's dedupe fields.
func alertDoc(company, title, city string) Stored {
	h := jobs.SimHash(company, title, city)
	key := fmt.Sprintf("simhash:%016x", h)
	return Stored{
		EventID: jobs.EventID(key), Kind: "job", Source: "linkedin_alert", SourceID: "4100000001",
		URL: "https://www.linkedin.com/jobs/view/4100000001", Title: title, CanonicalKey: key,
		Lifecycle: "opened", Scope: "linkedin_alert", SimHash: hex64(h), Bands: jobs.Bands(h),
		Company: jobs.Company{ID: "monzo", Name: company}, ContentHash: "alert",
	}
}

// JR-34 review #4: a board posting of a job first seen in a LinkedIn alert
// collapses into the alert's event_id and upgrades it to the full ad, and
// the board then owns it (later polls are quiet; leaving the board closes it).
func TestBoardPostingUpgradesEarlierAlert(t *testing.T) {
	pl, pub, st := newPL()
	alert := alertDoc("Monzo", "Backend Engineer", "London")
	st.Put(context.Background(), alert)

	board := ghPosting("1", "Backend Engineer", "Build payments")
	run(t, pl, gh, true, board)
	got := pub.take()
	if len(got) != 1 {
		t.Fatalf("published %d", len(got))
	}
	e := got[0]
	if e.EventID != alert.EventID || e.Lifecycle != "edited" || e.Source != "greenhouse" || len(e.Requirements) == 0 {
		t.Fatalf("upgrade %+v", e)
	}
	if len(st.Docs) != 1 || st.Docs[alert.EventID].Scope != gh.ID || st.Docs[alert.EventID].Source != "greenhouse" {
		t.Fatalf("stored %+v", st.Docs)
	}

	if run(t, pl, gh, true, board); len(pub.take()) != 0 {
		t.Fatal("unchanged board job republished after the upgrade")
	}
	edited := ghPosting("1", "Backend Engineer", "Build payments and ledgers")
	run(t, pl, gh, true, edited)
	if got := pub.take(); len(got) != 1 || got[0].EventID != alert.EventID || got[0].Lifecycle != "edited" {
		t.Fatalf("edit %+v", got)
	}
	// Closed on the second complete poll without it (CloseAfterMisses).
	if run(t, pl, gh, true); len(pub.take()) != 0 {
		t.Fatal("closed after one missed poll")
	}
	run(t, pl, gh, true)
	if got := pub.take(); len(got) != 1 || got[0].EventID != alert.EventID || got[0].Lifecycle != "closed" {
		t.Fatalf("close %+v", got)
	}
	if len(st.Docs) != 1 {
		t.Fatalf("stored %d docs", len(st.Docs))
	}
}

// A closed alert is not upgraded: the board posting is a job of its own.
func TestBoardPostingIgnoresClosedAlert(t *testing.T) {
	pl, pub, st := newPL()
	alert := alertDoc("Monzo", "Backend Engineer", "London")
	alert.Lifecycle = "closed"
	st.Put(context.Background(), alert)
	run(t, pl, gh, true, ghPosting("1", "Backend Engineer", "Build payments"))
	if got := pub.take(); len(got) != 1 || got[0].EventID == alert.EventID || got[0].Lifecycle != "opened" {
		t.Fatalf("%+v", got)
	}
}
