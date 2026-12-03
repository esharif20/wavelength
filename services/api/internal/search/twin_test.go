package search

import (
	"context"
	"errors"
	"testing"

	"github.com/esharif20/wavelength/services/api/internal/testutil"
)

func TestLiveByURL(t *testing.T) {
	ctx := context.Background()
	e := testutil.New()
	a := &Archive{Blob: e.Blob, Lister: MemLister{e.Blob}, Now: e.Clock.Now}
	if NormURL("\n  HTTPS://Apply.Workable.com/j/AB12/ \n") != "https://apply.workable.com/j/AB12" {
		t.Fatal(NormURL("\n  HTTPS://Apply.Workable.com/j/AB12/ \n"))
	}
	put := func(id, life, url string) {
		if err := a.Put(ctx, Job{EventID: id, Lifecycle: life, URL: url, Vector: testutil.RandUnit(1)}); err != nil {
			t.Fatal(err)
		}
	}
	put("a", "opened", "\n https://apply.workable.com/j/AB12\n")
	// Before the index is built a lookup cannot tell: an error (the push
	// is redelivered), never "no twin".
	if _, ok, err := a.LiveByURL(ctx, "https://apply.workable.com/j/AB12"); !errors.Is(err, ErrNotWarm) || ok {
		t.Fatalf("cold lookup: %v %v", ok, err)
	}
	if err := a.WarmURLs(ctx); err != nil {
		t.Fatal(err)
	}
	if id, ok, _ := a.LiveByURL(ctx, "https://apply.workable.com/j/AB12"); !ok || id != "a" {
		t.Fatalf("built from the scan: %q %v", id, ok)
	}
	put("a", "closed", "https://apply.workable.com/j/AB12")
	if _, ok, _ := a.LiveByURL(ctx, "https://apply.workable.com/j/AB12"); ok {
		t.Fatal("closed job is live")
	}
	put("b", "opened", "https://apply.workable.com/j/AB12/")
	if id, ok, _ := a.LiveByURL(ctx, "https://apply.workable.com/j/AB12"); !ok || id != "b" {
		t.Fatalf("kept by Put: %q %v", id, ok)
	}
	if _, ok, _ := a.LiveByURL(ctx, ""); ok {
		t.Fatal("empty url matched")
	}
}

// The index holds every open id of a URL: a re-keyed twin's 'opened' does
// not hide the old id, and closing one leaves the other live (the real
// 2026-12-03 pair: old id stored padded, new id trimmed).
func TestOpenTwinKeepsBothIDs(t *testing.T) {
	ctx := context.Background()
	e := testutil.New()
	a := &Archive{Blob: e.Blob, Lister: MemLister{e.Blob}, Now: e.Clock.Now}
	const trimmed = "https://apply.workable.com/j/85A14A8F39"
	put := func(id, life, url string) {
		if err := a.Put(ctx, Job{EventID: id, Lifecycle: life, URL: url, Vector: testutil.RandUnit(1)}); err != nil {
			t.Fatal(err)
		}
	}
	put("old", "opened", "\n      "+trimmed+"\n    ")
	put("new", "opened", trimmed)
	if err := a.WarmURLs(ctx); err != nil {
		t.Fatal(err)
	}
	if ok, _ := a.OpenTwin(ctx, trimmed, "new"); !ok {
		t.Fatal("old id not an open twin of new")
	}
	put("new", "closed", trimmed)
	if id, ok, _ := a.LiveByURL(ctx, trimmed); !ok || id != "old" {
		t.Fatalf("after closing new: %q %v", id, ok)
	}
	if ok, _ := a.OpenTwin(ctx, " "+trimmed+"/ ", "old"); ok {
		t.Fatal("old has no open twin once new is closed")
	}
}
