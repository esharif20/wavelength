package signals

import (
	"testing"
	"time"
)

var t0 = time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)

func ent(id, typ string, daysAgo float64) Entry {
	return Entry{EventID: id, Type: typ, Source: "x", At: t0.Add(-time.Duration(daysAgo * float64(24*time.Hour)))}
}

// TestJoinWindow is the windowed-join table: each row starts from a state,
// adds one signal at t0 and says what happens.
func TestJoinWindow(t *testing.T) {
	cases := []struct {
		name     string
		state    State
		add      Entry
		wantNew  bool
		wantFire []string // types in the hiring_soon, oldest first
		wantKept int
	}{
		{"first signal: nothing to join", State{}, ent("a", Funding, 0), true, nil, 1},
		{"two of one type is not two types",
			State{Entries: []Entry{ent("a", Funding, 3)}}, ent("b", Funding, 0), true, nil, 2},
		{"two distinct types inside 30 days fire",
			State{Entries: []Entry{ent("a", Funding, 20)}}, ent("b", Launch, 0), true, []string{Funding, Launch}, 2},
		{"the older signal has left the window",
			State{Entries: []Entry{ent("a", Funding, 31)}}, ent("b", Launch, 0), true, nil, 1},
		{"exactly 30 days still counts",
			State{Entries: []Entry{ent("a", Funding, 30)}}, ent("b", Launch, 0), true, []string{Funding, Launch}, 2},
		{"a repeat sighting is not new and does not fire",
			State{Entries: []Entry{ent("a", Funding, 2)}}, ent("a", Funding, 2), false, nil, 1},
		{"old evidence never joins",
			State{Entries: []Entry{ent("a", Funding, 1)}}, ent("b", Launch, 400), false, nil, 1},
		{"one hiring_soon per window",
			State{Entries: []Entry{ent("a", Funding, 5), ent("b", Launch, 4)}, LastHiringSoon: t0.Add(-4 * 24 * time.Hour)},
			ent("c", GitHubSpike, 0), true, nil, 3},
		{"a new window may fire again",
			State{Entries: []Entry{ent("a", Funding, 5)}, LastHiringSoon: t0.Add(-31 * 24 * time.Hour)},
			ent("c", GitHubSpike, 0), true, []string{Funding, GitHubSpike}, 2},
		{"three types list the latest of each",
			State{Entries: []Entry{ent("a", Funding, 25), ent("a2", Funding, 10), ent("b", FirstEngPost, 12)}},
			ent("c", Launch, 1), true, []string{FirstEngPost, Funding, Launch}, 4},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			next, isNew, fire := Join(c.state, c.add, t0)
			if isNew != c.wantNew {
				t.Errorf("new = %v", isNew)
			}
			if len(next.Entries) != c.wantKept {
				t.Errorf("kept %d entries, want %d", len(next.Entries), c.wantKept)
			}
			var got []string
			for _, f := range fire {
				got = append(got, f.Type)
			}
			if len(got) != len(c.wantFire) {
				t.Fatalf("fired %v, want %v", got, c.wantFire)
			}
			for i := range got {
				if got[i] != c.wantFire[i] {
					t.Fatalf("fired %v, want %v", got, c.wantFire)
				}
			}
			if fire != nil && !next.LastHiringSoon.Equal(t0) {
				t.Error("LastHiringSoon not set when firing")
			}
		})
	}
	// The latest Funding (a2, 10 days ago) is listed, not the older one.
	_, _, fire := Join(cases[9].state, cases[9].add, t0)
	if fire[1].EventID != "a2" {
		t.Errorf("listed %s, want the latest funding a2", fire[1].EventID)
	}
}
