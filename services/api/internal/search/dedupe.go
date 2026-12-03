package search

import (
	"sort"
	"strings"
	"time"
)

// dedupeResults keeps one of each posting listed more than once: the same
// apply URL (NormURL), or the same title at the same company (case and
// spacing aside). Boards repost, and a re-keyed source can leave two ids
// for one job (e2e-live #16). The copy kept is the dated one, else the
// best scored; results keep their order. A result with no URL and no
// company is never merged.
func dedupeResults(rs []Result, now time.Time) []Result {
	order := make([]int, len(rs))
	for i := range order {
		order[i] = i
	}
	dated := func(i int) bool { _, ok := Posted(rs[i].PublishedAt, now); return ok }
	sort.SliceStable(order, func(a, b int) bool {
		if da, db := dated(order[a]), dated(order[b]); da != db {
			return da
		}
		return rs[order[a]].Score > rs[order[b]].Score
	})
	claimed := map[string]bool{}
	keep := make([]bool, len(rs))
	for _, i := range order {
		keys := postingKeys(rs[i])
		dup := false
		for _, k := range keys {
			dup = dup || claimed[k]
		}
		if dup {
			continue
		}
		for _, k := range keys {
			claimed[k] = true
		}
		keep[i] = true
	}
	out := rs[:0:0]
	for i, r := range rs {
		if keep[i] {
			out = append(out, r)
		}
	}
	return out
}

func postingKeys(r Result) []string {
	var keys []string
	if u := NormURL(r.URL); u != "" {
		keys = append(keys, "u:"+u)
	}
	norm := func(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }
	if c := norm(r.Company.Name); c != "" {
		keys = append(keys, "t:"+norm(r.Title)+"|"+c)
	}
	return keys
}
