package activity

import (
	"encoding/json"
	"testing"
)

// /sources carries each source's last-poll counts as ingest writes them
// (ingest radar.SourceState), under these names, which the dock reads.
func TestSourceCarriesPollCounts(t *testing.T) {
	b, err := json.Marshal(Source{ID: "workable:feed", Outcome: "published", Opened: 3, Closed: 4, Edited: 2, Refreshed: 9, Held: 0})
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	for k, want := range map[string]float64{"opened": 3, "closed": 4, "edited": 2, "refreshed": 9, "held": 0} {
		if v, ok := m[k].(float64); !ok || v != want {
			t.Errorf("%s = %v (present %v)", k, m[k], ok)
		}
	}
}
