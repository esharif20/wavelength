package core

import (
	"cmp"
	"math"
	"slices"
)

// Radar v2 picks. A pure top-N by score is zero-sum: every job a raised
// dial lifts in pushes the marginal job of another dial out, and the list
// is re-drawn on every move. SelectPicks keeps each raised dial's best job
// in a reserved slot and lets an incumbent keep its place unless a
// challenger beats it by PickMargin. fill (its reserved slots), the inbox
// and web/src/lib/picks.ts use it; picks.ts must agree with it exactly
// (picks_test.go writes the shared fixture).

// PickMargin is how much a challenger must beat an incumbent pick by.
// 0.02 is under half a full dial's lift (steer.Kappa), so a deliberate
// move still swaps jobs and a nudge does not.
const PickMargin = 0.02

// PickCand is one job a pick can go to.
type PickCand struct {
	ID string
	// Score is the full score, CV the CV match alone; Parts are the dial
	// terms by dial id.
	Score, CV float64
	Parts     map[string]float64
	// Tier orders before score: a dated posting (1) before an undated one.
	Tier int
}

// reserveShare is the share of the picks raised dials may reserve, and
// slotStep the weight each further slot takes.
const (
	reserveShare = 0.75
	slotStep     = 0.3
)

// Reserved is how many slots each raised dial (w > 0) reserves in n
// picks, heaviest dial first: 1, plus 1 per slotStep of its own weight
// (2 from 0.3, 3 at 0.6), at most n·reserveShare in all (the lightest go
// without when more are raised than that allows). A dial's count depends
// on its own weight only: with shares of the total, raising one dial took
// slots from the others (eval, 2026-12-05).
func Reserved(n int, w map[string]float64) ([]string, []int) {
	var ids []string
	for id, x := range w {
		if x > 0 {
			ids = append(ids, id)
		}
	}
	slices.SortFunc(ids, func(a, b string) int {
		if c := cmp.Compare(w[b], w[a]); c != 0 {
			return c
		}
		return cmp.Compare(a, b)
	})
	room := int(math.Floor(float64(n) * reserveShare))
	if n > 0 && room == 0 {
		room = 1
	}
	var out []string
	var slots []int
	for _, id := range ids {
		if room == 0 {
			break
		}
		k := 1 + int(math.Floor(w[id]/slotStep+1e-9)) // 0.6/0.3 is 1.9999…
		k = min(k, room)
		room -= k
		out, slots = append(out, id), append(slots, k)
	}
	return out, slots
}

// SelectPicks returns the indexes of cs picked for n slots (every cs is
// above the bar): first each raised dial's reserved slots, each to the
// best unpicked job on its side (Parts > 0) by CV match plus that dial's
// term; then the rest by score. An incumbent (prev) counts PickMargin more
// in both. The picks come back in order: tier, then score, then id.
func SelectPicks(cs []PickCand, n int, w map[string]float64, prev map[string]bool) []int {
	return selectPicks(cs, n, w, prev, true)
}

// ReservedPicks is SelectPicks' reserved slots alone, in the order they
// were filled: fill delivers them first, so the inbox has each raised
// dial's best job to pick.
func ReservedPicks(cs []PickCand, n int, w map[string]float64) []int {
	return selectPicks(cs, n, w, nil, false)
}

func selectPicks(cs []PickCand, n int, w map[string]float64, prev map[string]bool, rest bool) []int {
	if n <= 0 || len(cs) == 0 {
		return nil
	}
	bonus := func(i int) float64 {
		if prev[cs[i].ID] {
			return PickMargin
		}
		return 0
	}
	better := func(i, j int, ki, kj float64) bool {
		if cs[i].Tier != cs[j].Tier {
			return cs[i].Tier > cs[j].Tier
		}
		if ki != kj {
			return ki > kj
		}
		return cs[i].ID < cs[j].ID
	}
	taken := make([]bool, len(cs))
	var picks []int
	best := func(key func(i int) (float64, bool)) int {
		b, bk := -1, 0.0
		for i := range cs {
			k, ok := key(i)
			if taken[i] || !ok {
				continue
			}
			if b < 0 || better(i, b, k, bk) {
				b, bk = i, k
			}
		}
		return b
	}
	ids, slots := Reserved(n, w)
	for d, id := range ids {
		for s := 0; s < slots[d] && len(picks) < n; s++ {
			i := best(func(i int) (float64, bool) {
				p := cs[i].Parts[id]
				return cs[i].CV + p + bonus(i), p > 0
			})
			if i < 0 {
				break
			}
			taken[i], picks = true, append(picks, i)
		}
	}
	if !rest {
		return picks
	}
	for len(picks) < n {
		i := best(func(i int) (float64, bool) { return cs[i].Score + bonus(i), true })
		if i < 0 {
			break
		}
		taken[i], picks = true, append(picks, i)
	}
	slices.SortFunc(picks, func(a, b int) int {
		if better(a, b, cs[a].Score, cs[b].Score) {
			return -1
		}
		return 1
	})
	return picks
}
