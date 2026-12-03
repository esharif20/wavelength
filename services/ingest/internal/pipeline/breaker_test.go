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

// The 15:30 Workable poll replayed: every job came back under a new key,
// which would have closed all 40 open jobs and opened 40 "new" ones. The
// breaker holds the whole batch: nothing published, no state written.
func TestBreakerHoldsTheRekeyPoll(t *testing.T) {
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
		after = append(after, workablePosting(i, true))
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
	if n, err := pl.Process(context.Background(), wk, sources.Result{Postings: ps[5:], Complete: true, CloseLimit: 0.1, Report: rep}, nil); err != nil || n != 5 {
		t.Fatalf("normal closes: %d %v", n, err)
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
