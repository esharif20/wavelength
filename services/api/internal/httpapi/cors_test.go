package httpapi_test

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// e2e-live P0 #2: PUT /profile/facts and PUT /profile/cover failed in the
// browser because the preflight did not allow PUT. Every method any route
// registers must pass the preflight.
func TestCORSAllowsEveryRouteMethod(t *testing.T) {
	h, _, _ := jobsHarness(t)
	methods := map[string]bool{}
	re := regexp.MustCompile(`HandleFunc\("(GET|POST|PUT|PATCH|DELETE) `)
	files, _ := filepath.Glob("../*/*.go")
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, _ := os.ReadFile(f)
		for _, m := range re.FindAllStringSubmatch(string(b), -1) {
			methods[m[1]] = true
		}
	}
	if !methods["PUT"] {
		t.Fatal("setup: no PUT route found")
	}
	req := httptest.NewRequest("OPTIONS", "/profile/facts", nil)
	req.Header.Set("Origin", "https://wavelength-es01.web.app")
	req.Header.Set("Access-Control-Request-Method", "PUT")
	w := httptest.NewRecorder()
	h.h.ServeHTTP(w, req)
	allow := w.Header().Get("Access-Control-Allow-Methods")
	if w.Code != http.StatusNoContent {
		t.Fatalf("preflight %d", w.Code)
	}
	for m := range methods {
		if !strings.Contains(allow, m) {
			t.Errorf("preflight does not allow %s: %q", m, allow)
		}
	}
}
