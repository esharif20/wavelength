package search

import (
	"cmp"
	"slices"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/vec"
	"github.com/esharif20/wavelength/services/api/internal/verdict"
)

// scored is one open job's score and verdict before a Result is made.
// Making a Result for each of 22k jobs per keystroke, then sorting and
// deduping them, was 60-80 ms of a search (2026-12-04); a search shows a
// few hundred, so only those become Results (collect).
type scored struct {
	i     int // into jobs
	score float64
	v     *verdict.Verdict
}

// farFuture parses a posted date with no "not after now" check; the
// check is made against the search's own now (scoreAll).
var farFuture = time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC)

// at is job jobs[i]'s position in the lexicon, or -1 when the lexicon
// does not hold it as it is. Recent returns jobs in the order the lexicon
// was built from, so the same index is tried before the map.
func (lx *Lexicon) at(i int, j *Job) int {
	k := -1
	if i < len(lx.jobs) && lx.jobs[i].EventID == j.EventID {
		k = i
	} else if p, ok := lx.pos[j.EventID]; ok {
		k = p
	}
	if k < 0 {
		return -1
	}
	if o := &lx.jobs[k]; o.URL != j.URL || o.Title != j.Title || !o.ArrivedAt.Equal(j.ArrivedAt) {
		return -1 // edited since the lexicon read it
	}
	return k
}

// scoreAll scores every open job against q with its verdict (from memo
// when it holds one), best first, keeping one of each posting listed more
// than once by dedupeResults' rule: the dated copy, else the best scored.
// What depends only on the job (dedupe keys, posted date) comes from the
// lexicon by position: hashing ids and parsing dates per keystroke was
// most of the rest (profile, 2026-12-04).
func scoreAll(jobs []Job, q []float64, vj *verdict.Judge, memo *verdictMemo, now time.Time, lx *Lexicon) []scored {
	out := make([]scored, 0, len(jobs))
	dated := make([]bool, 0, len(jobs))
	keys := make([][]int32, 0, len(jobs))
	var spare map[string]int32 // ids for keys of jobs the lexicon lacks, after its own
	keyOf := func(k string) int32 {
		if id, ok := lx.keyID[k]; ok {
			return id
		}
		if spare == nil {
			spare = map[string]int32{}
		}
		id, ok := spare[k]
		if !ok {
			id = int32(len(lx.keyID) + len(spare))
			spare[k] = id
		}
		return id
	}
	if memo != nil {
		memo.mu.Lock()
		defer memo.mu.Unlock()
	}
	limit := now.Add(24 * time.Hour)
	for i := range jobs {
		j := &jobs[i]
		if j.Lifecycle == "closed" {
			continue
		}
		p := lx.at(i, j)
		var v *verdict.Verdict
		if memo != nil {
			v = memo.get(p, j)
		}
		if v == nil {
			vd := vj.Judge(j.VerdictJob())
			v = &vd
			if memo != nil {
				memo.put(p, j, v)
			}
		}
		s := 0.0
		if len(j.Vector) == len(q) && len(q) > 0 {
			s = round(vec.Dot(j.Vector, q))
		}
		out = append(out, scored{i: i, score: s, v: v})
		if p >= 0 {
			dated = append(dated, lx.postedOK[p] && !lx.postedAt[p].After(limit))
			keys = append(keys, lx.keyIDs[p])
		} else {
			_, ok := Posted(j.PublishedAt, now)
			dated = append(dated, ok)
			var ids []int32
			for _, k := range postingKeys(j.URL, j.Company.Name, j.Title) {
				ids = append(ids, keyOf(k))
			}
			keys = append(keys, ids)
		}
	}
	// Order by score with each job's dedupe facts alongside.
	order := make([]int, len(out))
	for n := range order {
		order[n] = n
	}
	// A sort with the index as the tie-break is the stable sort's order,
	// at about half its cost over 25k jobs (profile, 2026-12-05).
	slices.SortFunc(order, func(a, b int) int {
		if c := cmp.Compare(out[b].score, out[a].score); c != 0 {
			return c
		}
		return cmp.Compare(a, b)
	})
	// Dedupe: claim in dated-then-score order (the dated jobs of the score
	// order, then the rest), keep the score order.
	claim := make([]int, 0, len(order))
	for _, d := range []bool{true, false} {
		for _, n := range order {
			if dated[n] == d {
				claim = append(claim, n)
			}
		}
	}
	claimed := make([]bool, len(lx.keyID)+len(spare))
	keep := make([]bool, len(out))
	for _, n := range claim {
		dup := false
		for _, k := range keys[n] {
			dup = dup || claimed[k]
		}
		if dup {
			continue
		}
		for _, k := range keys[n] {
			claimed[k] = true
		}
		keep[n] = true
	}
	kept := make([]scored, 0, len(out))
	for _, n := range order {
		if keep[n] {
			kept = append(kept, out[n])
		}
	}
	return kept
}

// kthScored is kthBest over scoreAll's list.
func kthScored(ss []scored, jobs []Job, k int, now time.Time) (float64, int) {
	var scores []float64
	for _, s := range ss {
		j := &jobs[s.i]
		if !s.v.Show || JunkTitle(j.Title) {
			continue
		}
		at, ok := Posted(j.PublishedAt, now)
		if !ok {
			at = j.ArrivedAt
		}
		if now.Sub(at) > RecentDays*24*time.Hour {
			continue
		}
		scores = append(scores, s.score)
	}
	if k < 1 || len(scores) < k {
		return 0, 0
	}
	return scores[k-1], len(scores)
}
