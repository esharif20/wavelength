package pipeline

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"strings"
	"testing"

	"github.com/esharif20/wavelength/services/ingest/internal/jobs"
	"github.com/esharif20/wavelength/services/ingest/internal/sources"
)

var wk = sources.Source{ID: "workable", Kind: sources.Workable}

// workablePosting is shaped like ParseWorkable's output: the feed pads
// refs with newlines, and the key keeps the raw ref.
func workablePosting(i int, trimRef bool) jobs.Posting {
	ref := fmt.Sprintf("\n      %08X\n    ", 0xA0000+i)
	if trimRef {
		ref = strings.TrimSpace(ref) // what 5226385 (F9) did on 2026-12-03
	}
	return jobs.Posting{
		Source: sources.Workable, SourceID: ref, Scope: wk.ID,
		ATS:     &jobs.ATS{Type: sources.Workable, Slug: "acme", JobID: ref},
		Company: jobs.Company{ID: "acme", Name: "Acme"}, Title: fmt.Sprintf("Engineer %d", i),
		HTML: "<p>Build things</p>", PublishedAt: t0,
		URL: "https://apply.workable.com/j/" + strings.TrimSpace(ref),
	}
}

// A poll in which every open job is gone (a board answering with a
// different or broken list) would close all 40. The breaker holds the
// whole batch: nothing published, no state written. (A re-keyed poll is
// not this: the twin check resolves it first, TestRekeyedPollIsATwin.)
func TestBreakerHoldsAMassClose(t *testing.T) {
	pl, pub, st := newPL()
	var before []jobs.Posting
	for i := range 40 {
		before = append(before, workablePosting(i, false))
	}
	run(t, pl, wk, true, before...)
	pub.take()
	docs := maps.Clone(st.Docs)

	var after []jobs.Posting
	for i := range 40 {
		after = append(after, workablePosting(1000+i, false))
	}
	n, err := pl.Process(context.Background(), wk, sources.Result{Postings: after, Complete: true, CloseLimit: 0.5}, nil)
	var held *HeldError
	if !errors.As(err, &held) || n != 0 || len(pub.take()) != 0 {
		t.Fatalf("published %d, err %v", n, err)
	}
	if held.Closes != 40 || held.Open != 40 {
		t.Fatalf("held %+v", held)
	}
	if !maps.EqualFunc(docs, st.Docs, func(a, b Stored) bool { return a.Lifecycle == b.Lifecycle && a.IngestAt.Equal(b.IngestAt) }) || len(docs) != len(st.Docs) {
		t.Fatal("state written while held")
	}
}

// Keyed on closes, not opens: a new board's first sweep (all opens) and
// a normal poll that closes a few pass; a small source closing most of a
// handful of jobs is under the absolute floor and passes too.
func TestBreakerLetsNormalPollsThrough(t *testing.T) {
	pl, pub, _ := newPL()
	var ps []jobs.Posting
	for i := range 60 {
		ps = append(ps, workablePosting(i, false))
	}
	if n, err := pl.Process(context.Background(), wk, sources.Result{Postings: ps, Complete: true, CloseLimit: 0.1}, nil); err != nil || n != 60 {
		t.Fatalf("first sweep: %d %v", n, err)
	}
	pub.take()
	// 5 of 60 close (8%): under a 10% limit.
	rep := &PollReport{}
	if n, err := pl.Process(context.Background(), wk, sources.Result{Postings: ps[5:], Complete: true, CloseLimit: 0.1, Report: rep}, nil); err != nil || n != 0 {
		t.Fatalf("first miss: %d %v", n, err)
	}
	if n, err := pl.Process(context.Background(), wk, sources.Result{Postings: ps[5:], Complete: true, CloseLimit: 0.1}, nil); err != nil || n != 5 {
		t.Fatalf("normal closes on the second miss: %d %v", n, err)
	}
	if rep.Open != 60 || rep.Closes != 5 {
		t.Fatalf("report %+v", rep)
	}
	pl2, _, _ := newPL()
	small := ps[:8]
	run(t, pl2, wk, true, small...)
	if _, err := pl2.Process(context.Background(), wk, sources.Result{Postings: small[:1], Complete: true, CloseLimit: 0.1}, nil); err != nil {
		t.Fatalf("7 closes of 8 held: %v", err)
	}
}

// The 15:30 Workable poll replayed: every job came back under a trimmed
// key. Ingest's store holds the padded docs, so each is the same posting
// (posting.Key, posting.URL): no job opens or closes, and an unchanged
// ad publishes nothing. A changed ad is an edit under the old id.
func TestRekeyedPollIsATwin(t *testing.T) {
	pl, pub, st := newPL()
	var before []jobs.Posting
	for i := range 40 {
		before = append(before, workablePosting(i, false))
	}
	run(t, pl, wk, true, before...)
	first := pub.take()
	ids := map[string]bool{}
	for _, e := range first {
		ids[e.EventID] = true
	}
	var after []jobs.Posting
	for i := range 40 {
		after = append(after, workablePosting(i, true))
	}
	after[0].HTML = "<p>Build other things</p>"
	n, err := pl.Process(context.Background(), wk, sources.Result{Postings: after, Complete: true, CloseLimit: 0.5}, nil)
	got := pub.take()
	if err != nil || n != 1 || len(got) != 1 || got[0].Lifecycle != "edited" || !ids[got[0].EventID] {
		t.Fatalf("published %d %v: %+v", n, err, got)
	}
	if len(st.Docs) != 40 {
		t.Fatalf("%d docs, want the 40 originals", len(st.Docs))
	}
	for id, d := range st.Docs {
		if !ids[id] || d.Lifecycle == "closed" {
			t.Fatalf("doc %s %s", id, d.Lifecycle)
		}
	}
	// And the next poll (trimmed again) is quiet.
	if n := run(t, pl, wk, true, after...); n != 0 {
		t.Fatalf("second trimmed poll published %d", n)
	}
}

// The poll report counts what one poll published, by lifecycle, so the
// sources table shows exact per-poll numbers (Lead, 2026-12-03). A held
// poll publishes nothing and reports the closes it held.
func TestPollReportCountsWhatWasPublished(t *testing.T) {
	pl, pub, _ := newPL()
	var ps []jobs.Posting
	for i := range 60 {
		ps = append(ps, workablePosting(i, false))
	}
	rep := &PollReport{}
	if _, err := pl.Process(context.Background(), wk, sources.Result{Postings: ps, Complete: true, CloseLimit: 0.5, Report: rep}, nil); err != nil {
		t.Fatal(err)
	}
	if rep.Opened != 60 || rep.Closed+rep.Edited+rep.Refreshed+rep.Held != 0 {
		t.Fatalf("first sweep %+v", rep)
	}
	pub.take()
	next := append([]jobs.Posting(nil), ps[5:]...)
	next[0].HTML = "<p>Build other things</p>" // edited
	next[1].Company.Name = "Acme Ltd"          // same ad, better card: refreshed
	next = append(next, workablePosting(500, false))
	rep = &PollReport{}
	if _, err := pl.Process(context.Background(), wk, sources.Result{Postings: next, Complete: true, CloseLimit: 0.5, Report: rep}, nil); err != nil {
		t.Fatal(err)
	}
	// The 5 missing jobs are counted as missed once, not closed yet.
	if rep.Opened != 1 || rep.Closed != 0 || rep.Closes != 5 || rep.Edited != 1 || rep.Refreshed != 1 || rep.Held != 0 {
		t.Fatalf("normal poll %+v", rep)
	}
	var gone []jobs.Posting
	for i := range 40 {
		gone = append(gone, workablePosting(2000+i, false))
	}
	rep = &PollReport{}
	if _, err := pl.Process(context.Background(), wk, sources.Result{Postings: gone, Complete: true, CloseLimit: 0.5, Report: rep}, nil); err == nil {
		t.Fatal("not held")
	}
	// 61 open: the 5 missed once are still open.
	if rep.Held != 61 || rep.Opened+rep.Closed+rep.Edited+rep.Refreshed != 0 {
		t.Fatalf("held poll %+v", rep)
	}
}
