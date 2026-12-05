package search

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"
)

// firstOthers picks the other-role results that sorting every Result by
// byPlace's key and trimming (trimOther) kept, with many ties on each key.
func TestFirstOthersMatchesSortThenTrim(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for round := range 50 {
		n := r.IntN(600)
		ps := make([]otherPick, n)
		rs := make([]Result, n)
		place := map[string]int{}
		for k := range ps {
			ps[k] = otherPick{k: k, near: r.IntN(4) == 0, place: r.IntN(40), score: float64(r.IntN(20)) / 20}
			id := fmt.Sprint(k)
			place[id] = ps[k].place
			rs[k] = Result{EventID: id, OtherRole: true, TitleNear: ps[k].near, Score: ps[k].score}
		}
		sortResults(rs, func(x, y *Result) int {
			if x.TitleNear != y.TitleNear {
				if y.TitleNear {
					return 1
				}
				return -1
			}
			if c := place[x.EventID] - place[y.EventID]; c != 0 {
				return c
			}
			switch {
			case x.Score > y.Score:
				return -1
			case x.Score < y.Score:
				return 1
			}
			return 0
		})
		var want []string
		for _, x := range trimOther(rs, otherShown) {
			want = append(want, x.EventID)
		}
		slices.SortFunc(want, func(a, b string) int { var x, y int; fmt.Sscan(a, &x); fmt.Sscan(b, &y); return x - y })
		var got []string
		for _, o := range firstOthers(ps, otherShown) {
			got = append(got, fmt.Sprint(o.k))
		}
		if !slices.Equal(got, want) {
			t.Fatalf("round %d (n %d): picked %d, want %d", round, n, len(got), len(want))
		}
	}
}
