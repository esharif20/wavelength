package httpapi_test

import (
	"context"
	"encoding/json"
	"sort"
	"testing"

	"github.com/esharif20/wavelength/services/api/internal/search"
	"github.com/esharif20/wavelength/services/api/internal/testutil"
)

// nullable are the fields the web types as nullable scalars; every other
// null (above all a list or map) crashed the owner's /jobs.
var nullable = map[string]bool{"feedback": true, "skip_reason": true, "closed_at": true, "applied_at": true}

func nullPaths(path, key string, v any, out map[string]bool) {
	switch x := v.(type) {
	case nil:
		if !nullable[key] {
			out[path] = true
		}
	case map[string]any:
		for k, y := range x {
			nullPaths(path+"."+k, k, y, out)
		}
	case []any:
		for _, y := range x {
			nullPaths(path+"[]", key, y, out)
		}
	}
}

// GET /profile and GET /inbox for a fresh profile with a fill delivery
// (route read back from the store) send [] and {} for lists and maps.
func TestProfileAndInboxSendNoNullLists(t *testing.T) {
	h, a, _ := jobsHarness(t)
	h.mustJSON(h.do("POST", "/profile/cv", map[string]any{"tex": "\\documentclass{article}"}, creds{user: "alice"}), 200, nil)
	v, err := (&search.Profiles{Store: h.e.Store, Blob: h.e.Blob, Concepts: testutil.Concepts()}).Load(context.Background(), "alice")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Put(context.Background(), search.Job{EventID: "j1", Title: "Software Engineer", Lifecycle: "opened",
		Vector: testutil.Toward(v.Vector, 0.97, 3), Attrs: map[string]string{"seniority": "junior"}}); err != nil {
		t.Fatal(err)
	}
	h.mustJSON(h.do("POST", "/profile/fill", nil, creds{user: "alice"}), 200, nil)
	for _, path := range []string{"/profile", "/inbox?within=7d", "/inbox"} {
		w := h.do("GET", path, nil, creds{user: "alice"})
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
		var g any
		if err := json.Unmarshal(w.Body.Bytes(), &g); err != nil {
			t.Fatal(err)
		}
		out := map[string]bool{}
		nullPaths("", "", g, out)
		var ps []string
		for p := range out {
			ps = append(ps, p)
		}
		sort.Strings(ps)
		if len(ps) > 0 {
			t.Errorf("%s: null at %v", path, ps)
		}
	}
}
