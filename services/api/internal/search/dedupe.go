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
// company is never merged. Search runs the same rule in scoreAll.
func dedupeResults(rs []Result, now time.Time) []Result {
	order := make([]int, len(rs))
	for i := range order {
		order[i] = i
	}
	// Each date is parsed once: parsing in the comparator was most of a
	// search's dedupe (48 ms for 22k jobs).
	dated := make([]bool, len(rs))
	for i := range rs {
		_, dated[i] = Posted(rs[i].PublishedAt, now)
	}
	sort.SliceStable(order, func(a, b int) bool {
		if da, db := dated[order[a]], dated[order[b]]; da != db {
			return da
		}
		return rs[order[a]].Score > rs[order[b]].Score
	})
	claimed := map[string]bool{}
	keep := make([]bool, len(rs))
	for _, i := range order {
		ks := postingKeys(rs[i].URL, rs[i].Company.Name, rs[i].Title)
		dup := false
		for _, k := range ks {
			dup = dup || claimed[k]
		}
		if dup {
			continue
		}
		for _, k := range ks {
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

func postingKeys(url, company, title string) []string {
	var keys []string
	if u := NormURL(url); u != "" {
		keys = append(keys, "u:"+u)
	}
	norm := func(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }
	if c := norm(company); c != "" {
		keys = append(keys, "t:"+norm(title)+"|"+c)
	}
	return keys
}
