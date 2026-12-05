package httpapi_test

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/esharif20/wavelength/services/api/internal/httpapi"
	"github.com/esharif20/wavelength/services/api/internal/search"
	"github.com/esharif20/wavelength/services/api/internal/testutil"
)

// The packer serves only the pack and a health check.
func TestPackerHandler(t *testing.T) {
	e := testutil.New()
	a := &search.Archive{Blob: e.Blob, Lister: search.MemLister{Mem: e.Blob}, Now: e.Clock.Now}
	if err := a.Put(context.Background(), search.Job{EventID: "j1", Vector: testutil.RandUnit(1)}); err != nil {
		t.Fatal(err)
	}
	h := httpapi.PackerHandler(a, nil, nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("POST", "/admin/pack-jobs", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"packed"`) || !strings.Contains(w.Body.String(), `"snapshot":1`) {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	// Each pack also writes the snapshot a cold api answers from (search/snapshot.go).
	cold := &search.Archive{Blob: e.Blob, Lister: search.MemLister{Mem: e.Blob}, Now: e.Clock.Now}
	if js, err := cold.Recent(context.Background(), search.RecentDays); err != nil || len(js) != 1 {
		t.Fatalf("cold read %d %v", len(js), err)
	}
	for _, p := range []string{"/inbox", "/profile", "/search"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", p, nil))
		if w.Code != 404 && w.Code != 405 {
			t.Errorf("%s: %d", p, w.Code)
		}
	}
}
