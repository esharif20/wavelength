package httpapi_test

import (
	"context"
	"testing"

	"github.com/esharif20/wavelength/services/api/internal/companysig"
	"github.com/esharif20/wavelength/services/api/internal/httpapi"
	"github.com/esharif20/wavelength/services/api/internal/search"
)

// GET /companies/signals serves every archived company's facts to the
// owner: counts from the archive, size from the cached Wikidata facts.
func TestCompanySignalsRoute(t *testing.T) {
	h := newHarness(t, "dev")
	e := h.e
	ctx := context.Background()
	a := &search.Archive{Blob: e.Blob, Lister: search.MemLister{Mem: e.Blob}, Now: e.Clock.Now}
	for i, title := range []string{"AI Engineer", "Backend Engineer"} {
		if err := a.Put(ctx, search.Job{EventID: "j" + string(rune('1'+i)), Title: title, URL: "https://jobs.ashbyhq.com/kestrel/" + title,
			Company: search.Company{ID: "kestrel", Name: "Kestrel Compute"}, PublishedAt: e.Clock.Now().Format("2006-01-02T15:04:05Z"),
			ArrivedAt: e.Clock.Now(), Lifecycle: "opened"}); err != nil {
			t.Fatal(err)
		}
	}
	cache := companysig.Cache{Blob: e.Blob}
	if err := cache.Save(ctx, map[string]companysig.Facts{"kestrel compute": {QID: "Q1", Employees: 120, Founded: 2019, Checked: e.Clock.Now()}}); err != nil {
		t.Fatal(err)
	}
	j := &httpapi.JobsRoutes{Archive: a, Companies: &companysig.Service{Archive: a, Cache: cache, Now: e.Clock.Now}}
	h.srv.Extra = append(h.srv.Extra, j.Register)
	h.h = h.srv.Handler()
	_, _, _, sbx := h.setup(creds{user: "alice"})
	var got struct {
		Signals map[string]companysig.Signal `json:"signals"`
	}
	h.mustJSON(h.do("GET", "/companies/signals", nil, creds{user: "alice"}), 200, &got)
	k := got.Signals["kestrel"]
	if k.Open != 2 || k.Recent != 2 || k.Band != companysig.BandScaleUp || k.Employees != 120 || len(k.Boards) != 1 || k.Boards[0] != "ashby" {
		t.Fatalf("%+v", got)
	}
	// Owner only: a sandbox token, no token or another user is refused.
	for _, c := range []creds{{sandbox: sbx}, {}, {user: "eve"}} {
		if w := h.do("GET", "/companies/signals", nil, c); w.Code != 403 && w.Code != 401 {
			t.Fatalf("%+v: %d", c, w.Code)
		}
	}
}
