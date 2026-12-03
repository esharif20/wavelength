package search

import (
	"context"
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
