package httpapi_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/esharif20/wavelength/services/api/internal/coverage"
	"github.com/esharif20/wavelength/services/api/internal/httpapi"
	"github.com/esharif20/wavelength/services/api/internal/search"
	"github.com/esharif20/wavelength/services/api/internal/testutil"
)

// fakeIngest answers like ingest's /discover/names for fictional companies.
type fakeIngest struct {
	asked [][]string
	fail  bool
}

func (f *fakeIngest) Names(_ context.Context, names []string) ([]coverage.Seek, error) {
	f.asked = append(f.asked, names)
	if f.fail {
		return nil, errors.New("ingest down")
	}
	out := []coverage.Seek{}
	for _, n := range names {
		if n == "brindlewood" || n == "Brindlewood" {
			out = append(out, coverage.Seek{Name: n, Status: "added", CompanyID: "brindlewood", Company: "Brindlewood", Board: &coverage.Board{Type: "ashby", Slug: "brindlewood"}, Roles: 6, Published: 6})
		} else {
			out = append(out, coverage.Seek{Name: n, Status: "not_found"})
		}
	}
	return out, nil
}

func TestDiscoverProbesOnlyWordsNoJobKnowsAndIsOwnerOnly(t *testing.T) {
	h := newHarness(t, "dev")
	e := h.e
	ps := &search.Profiles{Store: e.Store, Blob: e.Blob, Concepts: testutil.Concepts()}
	a := &search.Archive{Blob: e.Blob, Lister: search.MemLister{Mem: e.Blob}, Now: e.Clock.Now}
	for i, title := range []string{"AI Engineer", "Backend Engineer"} {
		if err := a.Put(context.Background(), search.Job{EventID: "j" + string(rune('1'+i)), Title: title, Company: search.Company{ID: "kestrel", Name: "Kestrel Compute"},
			PublishedAt: e.Clock.Now().Format("2006-01-02T15:04:05Z"), ArrivedAt: e.Clock.Now(), Lifecycle: "opened"}); err != nil {
			t.Fatal(err)
		}
	}
	ing := &fakeIngest{}
	j := &httpapi.JobsRoutes{Search: &search.Service{Profiles: ps, Archive: a, Embed: e.Embed, Concepts: testutil.Concepts()}, Archive: a, Discover: ing}
	h.srv.Extra = append(h.srv.Extra, j.Register)
	h.h = h.srv.Handler()
	_, _, _, sbx := h.setup(creds{user: "alice"})

	var got struct {
		Names   []string        `json:"names"`
		Results []coverage.Seek `json:"results"`
	}
	h.mustJSON(h.do("POST", "/discover", map[string]any{"q": "ai engineer brindlewood"}, creds{user: "alice"}), 200, &got)
	if !reflect.DeepEqual(got.Names, []string{"brindlewood"}) || len(got.Results) != 1 || got.Results[0].Status != "added" || got.Results[0].Roles != 6 {
		t.Fatalf("%+v", got)
	}
	// A query the archive covers asks ingest nothing.
	h.mustJSON(h.do("POST", "/discover", map[string]any{"q": "backend engineer kestrel compute"}, creds{user: "alice"}), 200, &got)
	if len(ing.asked) != 2 || !reflect.DeepEqual(ing.asked[1], []string{"Kestrel Compute"}) {
		t.Fatalf("asked %v", ing.asked)
	}
	h.mustJSON(h.do("POST", "/discover", map[string]any{"q": "backend engineer"}, creds{user: "alice"}), 200, &got)
	if len(ing.asked) != 2 || len(got.Results) != 0 {
		t.Fatalf("asked %v got %+v", ing.asked, got)
	}
	// Profile's "Watch a company" names it outright.
	h.mustJSON(h.do("POST", "/discover", map[string]any{"company": "Brindlewood"}, creds{user: "alice"}), 200, &got)
	if got.Results[0].CompanyID != "brindlewood" {
		t.Fatalf("%+v", got)
	}
	if w := h.do("POST", "/discover", map[string]any{}, creds{user: "alice"}); w.Code != 400 {
		t.Fatalf("empty body: %d", w.Code)
	}
	ing.fail = true
	if w := h.do("POST", "/discover", map[string]any{"company": "Brindlewood"}, creds{user: "alice"}); w.Code != 503 {
		t.Fatalf("ingest down: %d %s", w.Code, w.Body)
	}
	ing.fail = false
	n := len(ing.asked)
	for _, c := range []creds{{sandbox: sbx}, {}, {user: "eve"}} {
		if w := h.do("POST", "/discover", map[string]any{"company": "Brindlewood"}, c); w.Code != 403 && w.Code != 401 {
			t.Fatalf("%+v: %d", c, w.Code)
		}
	}
	if len(ing.asked) != n {
		t.Fatal("a non-owner reached ingest")
	}
}
