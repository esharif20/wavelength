package steer

import "testing"

// The api image ships radars/tech.json and its vectors; every dial the web
// shows on /jobs must load with a unit direction.
func TestLoadRadarTech(t *testing.T) {
	s, err := LoadRadar("../../../../radars/tech.json", "../../../../radars/vectors/tech")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"startup", "research", "platform", "ml_ai", "security", "frontend", "data"}
	if len(s.List()) != len(want) {
		t.Fatalf("%d concepts", len(s.List()))
	}
	for _, id := range want {
		if err := s.Validate(map[string]float64{id: 0.6}); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range s.List() {
		n := 0.0
		for _, x := range c.Dir {
			n += x * x
		}
		if n < 0.98 || n > 1.02 {
			t.Fatalf("%s norm² %v", c.ID, n)
		}
	}
}
