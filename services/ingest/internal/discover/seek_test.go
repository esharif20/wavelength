package discover

import (
	"context"
	"reflect"
	"testing"
	"time"
)

// seekStore is memStore plus the daily allowance.
type seekStore struct {
	memStore
	spent map[string]int
	named map[string]string
}

func (m *seekStore) Spend(_ context.Context, day string, limit int) (bool, error) {
	if m.spent[day] >= limit {
		return false, nil
	}
	m.spent[day]++
	return true, nil
}
func (m *seekStore) Follow(ctx context.Context, t Target, b Board, at time.Time) error {
	m.named[t.ID] = t.Name
	return m.memStore.Follow(ctx, t, b, at)
}
func (m *seekStore) Probed(_ context.Context, t Target, b *Board, at time.Time) error {
	m.probes[t.ID] = at
	if b != nil {
		m.boards[t.ID] = *b
	}
	return nil
}

func TestSeekAddsAVerifiedBoardAndPollsItOnce(t *testing.T) {
	// Fictional companies throughout.
	f := &fixtures{bodies: map[string]string{
		ashby + "brindlewood":     `{"jobs":[{"id":"b1"},{"id":"b2"},{"id":"b3"}]}`,
		ashbyPage + "brindlewood": `<title>Brindlewood Jobs</title>`,
		workable + "quillmere":    `{"name":"Quillmere Labs","jobs":[{"shortcode":"Q1"},{"shortcode":"Q2"}]}`,
	}}
	st := &seekStore{memStore: memStore{boards: map[string]Board{"kestrel": {Type: "lever", Slug: "kestrel"}}, probes: map[string]time.Time{}}, spent: map[string]int{}, named: map[string]string{}}
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	var polled []string
	s := &Seeker{Store: st, Prober: Prober{Get: f}, Now: func() time.Time { return now },
		Poll: func(_ context.Context, id, name string, b Board) (int, int, error) {
			polled = append(polled, id+"="+b.Type+":"+b.Slug)
			return 6, 6, nil
		}}
	got, err := s.Seek(context.Background(), []string{"brindlewood", "Brindlewood", "Kestrel", "Nowhere Co", "Quillmere"})
	if err != nil {
		t.Fatal(err)
	}
	want := []Seek{
		{Name: "brindlewood", Status: Added, ID: "brindlewood", Company: "Brindlewood", Board: &Board{Type: "ashby", Slug: "brindlewood"}, Roles: 6, Published: 6},
		{Name: "Kestrel", Status: Known, ID: "kestrel"},
		{Name: "Nowhere Co", Status: NotFound},
		{Name: "Quillmere", Status: Added, ID: "quillmere-labs", Company: "Quillmere Labs", Board: &Board{Type: "workable", Slug: "quillmere"}, Roles: 6, Published: 6},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v", got)
	}
	if st.named["brindlewood"] != "Brindlewood" || !reflect.DeepEqual(polled, []string{"brindlewood=ashby:brindlewood", "quillmere-labs=workable:quillmere"}) {
		t.Fatalf("followed %v polled %v", st.named, polled)
	}
	if st.spent["2026-12-03"] != 3 {
		t.Fatalf("spent %v", st.spent)
	}

	// Within Retry a miss is not probed again and spends nothing; a found
	// board is known by the name searched.
	f.asked = nil
	got, _ = s.Seek(context.Background(), []string{"Nowhere Co", "brindlewood", "Quillmere"})
	if got[0].Status != Missed || got[1].Status != Known || got[2].Status != Known || len(f.asked) != 0 || st.spent["2026-12-03"] != 3 {
		t.Fatalf("second seek %+v asked %v spent %v", got, f.asked, st.spent)
	}
	s.Now = func() time.Time { return now.Add(Retry + time.Hour) }
	got, _ = s.Seek(context.Background(), []string{"Nowhere Co"})
	if got[0].Status != NotFound {
		t.Fatalf("after Retry %+v", got)
	}
}

func TestSeekStopsAtTheDailyCapAndFiveNames(t *testing.T) {
	f := &fixtures{bodies: map[string]string{}}
	st := &seekStore{memStore: memStore{boards: map[string]Board{}, probes: map[string]time.Time{}}, spent: map[string]int{"2026-12-03": DailyProbes - 2}, named: map[string]string{}}
	s := &Seeker{Store: st, Prober: Prober{Get: f}, Now: func() time.Time { return time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC) }}
	got, err := s.Seek(context.Background(), []string{"Alder", "Birch", "Cedar", "Damson", "Elm", "Fir", "Gorse"})
	if err != nil {
		t.Fatal(err)
	}
	var st2 []string
	for _, g := range got {
		st2 = append(st2, g.Status)
	}
	if !reflect.DeepEqual(st2, []string{NotFound, NotFound, Capped, Capped, Capped}) {
		t.Fatalf("statuses %v", st2)
	}
}

func TestSameCompany(t *testing.T) {
	for _, c := range []struct {
		asked, board string
		same         bool
	}{
		{"Runna", "Runna Jobs", true},
		{"Palantir", "Palantir Technologies", true},
		{"Acme", "Acme Bank", false},
		{"acme robotics", "Acme Robotics Ltd", true},
		{"Acme Robotics", "Acme", false},
		{"Bright Labs", "BrightLabs", true},
		{"x", "", false},
	} {
		if got := sameCompany(c.asked, c.board); got != c.same {
			t.Errorf("sameCompany(%q, %q) = %v", c.asked, c.board, got)
		}
	}
}
