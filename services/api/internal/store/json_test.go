package store

import (
	"encoding/json"
	"strings"
	"testing"
)

// Firestore reads empty arrays back as nil, and a profile without own
// spokes has none; the web maps over these, so a JSON null blanked /jobs.
// Lists and maps go out as [] and {}, never null.
func TestJSONHasNoNullListsOrMaps(t *testing.T) {
	for name, v := range map[string]any{
		"profile":  Profile{},
		"route":    Route{Calls: []Call{{}}},
		"delivery": func() Delivery { var d Delivery; d.normalize(); return d }(),
		"stats":    FillStats{},
	} {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range []string{`"own_spokes":null`, `"skills":null`, `"locations":null`, `"weights":null`, `"bullets":null`, `"shards":null`, `"calls":null`, `"contributions":null`, `"fields":null`, `"role_types":null`, `"by_role_type":null`} {
			if strings.Contains(string(b), f) {
				t.Errorf("%s: %s in %s", name, f, b)
			}
		}
	}
}

// Empty lists in rules and fill stats are sent, not left out: the web
// reads rules.role_types, rules.fields and fill_stats.by_role_type.
func TestJSONSendsEmptyRulesAndStats(t *testing.T) {
	b, _ := json.Marshal(Profile{Rules: &Rules{}, FillStats: &FillStats{}})
	for _, want := range []string{`"fields":[]`, `"role_types":[]`, `"by_role_type":{}`, `"own_spokes":[]`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("missing %s in %s", want, b)
		}
	}
	// The index row's rules still decode to the same empty lists.
	var r Rules
	if err := json.Unmarshal([]byte(`{"fields":[],"role_types":[]}`), &r); err != nil || len(r.Fields) != 0 || len(r.RoleTypes) != 0 {
		t.Fatalf("%+v %v", r, err)
	}
}
