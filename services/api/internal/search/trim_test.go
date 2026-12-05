package search

import "testing"

// Everything keeps every result of the query's role and only the first
// otherShown of other roles, in order.
func TestTrimOther(t *testing.T) {
	var rs []Result
	for i := 0; i < 10; i++ {
		rs = append(rs, Result{Title: string(rune('a' + i)), OtherRole: i%2 == 1})
	}
	got := trimOther(rs, 2)
	want := "abcdegi"
	s := ""
	for _, r := range got {
		s += r.Title
	}
	if s != want {
		t.Fatalf("kept %q, want %q", s, want)
	}
}
