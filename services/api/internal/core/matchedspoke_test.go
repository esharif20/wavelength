package core

import "testing"

// The label is the own spoke adding most, among those whose fields hold
// the job's field; an undecided field or a spoke with no fields known is
// not checked.
func TestMatchedSpokeNeedsTheJobsField(t *testing.T) {
	ids := []string{"startup", OwnPrefix + "robotics", OwnPrefix + "fintech"}
	ed := []float64{0.9, 0.8, 0.3}
	w := map[string]float64{"startup": 1, OwnPrefix + "robotics": 0.5, OwnPrefix + "fintech": 0.5}
	fields := map[string][]string{OwnPrefix + "robotics": {"other_engineering", "ml"}, OwnPrefix + "fintech": {"data", "software"}}
	for _, c := range []struct{ field, want string }{
		{"ml", OwnPrefix + "robotics"},
		{"software", OwnPrefix + "fintech"},
		{"non_tech", ""},
		{"", OwnPrefix + "robotics"},
	} {
		if got := MatchedSpoke(ids, ed, w, fields, c.field); got != c.want {
			t.Errorf("field %q: %q, want %q", c.field, got, c.want)
		}
	}
	if got := MatchedSpoke(ids, ed, w, nil, "software"); got != OwnPrefix+"robotics" {
		t.Errorf("no fields known: %q", got)
	}
}
