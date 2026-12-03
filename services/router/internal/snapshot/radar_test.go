package snapshot

import "testing"

// A job Event never reaches a research or sandbox subscription, and a
// research Event never reaches a profile (job) subscription, whatever the
// score. Older snapshots carry no radar: a row with rules is a profile sub.
func TestSubAllowsOnlyItsRadar(t *testing.T) {
	research := Sub{SubID: "sbx_1"}
	job := Sub{SubID: "p1", Radar: RadarJob, Rules: &Rules{}}
	legacyJob := Sub{SubID: "p2", Rules: &Rules{Country: "GB"}}
	jobEv := map[string]string{AttrKind: "job", "country": "GB"}
	var researchEv map[string]string
	for _, c := range []struct {
		name  string
		sub   Sub
		attrs map[string]string
		want  bool
	}{
		{"job event, research sub", research, jobEv, false},
		{"research event, research sub", research, researchEv, true},
		{"research event with kind, research sub", research, map[string]string{AttrKind: "research"}, true},
		{"job event, job sub", job, jobEv, true},
		{"research event, job sub", job, researchEv, false},
		{"job event, legacy job row", legacyJob, jobEv, true},
		{"research event, legacy job row", legacyJob, researchEv, false},
		{"job event, job sub, rules still apply", job, map[string]string{AttrKind: "job", "sponsor": "false"}, true},
	} {
		if got := c.sub.Allows(c.attrs); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

func TestScanDropsCrossRadar(t *testing.T) {
	s := &Shard{Dim: 1, Subs: []Sub{{SubID: "sbx_1"}, {SubID: "p1", Radar: RadarJob}}, Vecs: []float32{1, 1}}
	if m := s.Scan([]float32{1}, map[string]string{AttrKind: "job"}, nil); len(m) != 1 || m[0].SubID != "p1" {
		t.Fatalf("job event matched %+v", m)
	}
	if m := s.Scan([]float32{1}, nil, nil); len(m) != 1 || m[0].SubID != "sbx_1" {
		t.Fatalf("research event matched %+v", m)
	}
}
