package snapshot

import "testing"

// The router's own scoring (exact, partition and Lab ground truth) drops
// cross-radar rows too.
func TestScanRowsDropsCrossRadar(t *testing.T) {
	sh := &Shard{Dim: 1, Subs: []Sub{{SubID: "sbx_1"}, {SubID: "p1", Radar: RadarJob}}, Vecs: []float32{1, 1}}
	rows := []Row{{Shard: sh, I: 0}, {Shard: sh, I: 1}}
	if m := ScanRows([]float32{1}, map[string]string{AttrKind: "job"}, rows, nil); len(m) != 1 || m[0].SubID != "p1" {
		t.Fatalf("%+v", m)
	}
}
