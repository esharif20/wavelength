package httpapi_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/families"
	"github.com/esharif20/wavelength/services/api/internal/httpapi"
	"github.com/esharif20/wavelength/services/api/internal/market"
	"github.com/esharif20/wavelength/services/api/internal/search"
	"github.com/esharif20/wavelength/services/api/internal/testutil"
)

// GET /market/families builds the night's families on first open (no model
// here: the counts pick), keeps it, and holds it against the caller's CV.
// Owner-only, like the rest of /market.
func TestMarketFamiliesBuildsOnceAndIsOwnerOnly(t *testing.T) {
	h := newHarness(t, "dev")
	e := h.e
	ctx := context.Background()
	_, _, _, sbx := h.setup(creds{user: "alice"})
	if _, err := e.Core.UploadCV(ctx, "alice", "\\begin{document}x\\end{document}"); err != nil {
		t.Fatal(err)
	}
	ps := &search.Profiles{Store: e.Store, Blob: e.Blob, Concepts: testutil.Concepts()}
	a := &search.Archive{Blob: e.Blob, Lister: search.MemLister{Mem: e.Blob}, Now: e.Clock.Now}
	base := testutil.RandUnit(31)
	for i := 0; i < 16; i++ {
		if err := a.Put(ctx, search.Job{EventID: fmt.Sprintf("b%02d", i), Title: "Backend Engineer", Company: search.Company{ID: "kestrel", Name: "Kestrel Compute"},
			PublishedAt: e.Clock.Now().Add(-time.Duration(i) * 24 * time.Hour).Format(time.RFC3339), ArrivedAt: e.Clock.Now(), Lifecycle: "opened",
			Skills: []string{"Go", "PostgreSQL", "Kafka", "gRPC", "Docker", "Kubernetes"}, Vector: testutil.Toward(base, 0.9, uint64(40+i))}); err != nil {
			t.Fatal(err)
		}
	}
	fb := &families.Builder{Recent: a.Recent, Blob: e.Blob, Now: e.Clock.Now}
	j := &httpapi.JobsRoutes{Archive: a, Market: &market.Service{Profiles: ps, Archive: a, Store: e.Store, Embed: e.Embed, Now: e.Clock.Now}, Families: fb}
	h.srv.Extra = append(h.srv.Extra, j.Register)
	h.h = h.srv.Handler()

	var got market.Families
	h.mustJSON(h.do("GET", "/market/families", nil, creds{user: "alice"}), 200, &got)
	if len(got.Families) != 1 || got.Families[0].Name != "Backend Engineer" || got.Families[0].Jobs != 16 || len(got.Families[0].Skills) != 6 {
		t.Fatalf("%+v", got)
	}
	if _, ok, _ := fb.Latest(ctx); !ok {
		t.Fatal("the build was not kept")
	}
	built := got.Built
	h.mustJSON(h.do("GET", "/market/families", nil, creds{user: "alice"}), 200, &got)
	if !got.Built.Equal(built) {
		t.Fatal("rebuilt on the second open the same day")
	}
	for _, c := range []creds{{sandbox: sbx}, {}, {user: "eve"}} {
		if w := h.do("GET", "/market/families", nil, c); w.Code != 403 && w.Code != 401 {
			t.Fatalf("%+v: %d", c, w.Code)
		}
	}
}
