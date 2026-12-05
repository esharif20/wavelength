package search

import (
	"slices"
	"strings"
)

// Synonyms of title words: each group is word runs a title may use for the
// same thing ("ML Engineer" for an AI engineer, "SWE" for a software
// engineer). A role phrase holding one member also matches titles holding
// another in its place. Runs are written as tokens() makes them (plural s
// dropped: "devop"). The seed is small and curated; each group was checked
// against the eval (testdata/search_eval.json) on the live archive.
var synonymSeed = [][]string{
	{"ai", "ml", "machine learning", "artificial intelligence", "llm", "genai", "generative ai", "deep learning"},
	{"software engineer", "software developer", "swe"},
	{"sre", "site reliability engineer"},
	{"pm", "product manager"},
	{"frontend", "front end"},
	{"backend", "back end"},
	{"fullstack", "full stack"},
	{"devop", "dev op"},
	{"qa", "test", "quality assurance"},
	{"quant", "quantitative"},
	{"ux", "user experience"},
	{"cybersecurity", "cyber security", "information security", "infosec"},
	{"nlp", "natural language processing"},
	{"go", "golang"},
	{"c++", "cpp"},
}

// synonymGroups is synonymSeed split into word runs.
var synonymGroups = func() [][][]string {
	out := make([][][]string, len(synonymSeed))
	for i, g := range synonymSeed {
		for _, m := range g {
			out[i] = append(out[i], strings.Fields(m))
		}
	}
	return out
}()

// maxVariants bounds a role phrase's variants: each costs a pass over the
// titles when the role is read.
const maxVariants = 10

// isSynonym reports whether w is a word of a synonym group member.
func isSynonym(w string) bool {
	for _, g := range synonymGroups {
		for _, m := range g {
			if slices.Contains(m, w) {
				return true
			}
		}
	}
	return false
}

// variants is the word run ws (the role phrase) and the runs its synonyms
// make, ws first: each group member found in ws is swapped for each other
// member of its group, then pairs of swaps in different places ("ai
// software engineer": ml software engineer, ai swe, ml swe ...). Only the
// typed words are swapped, never a synonym already swapped in (so "ai"
// inside "generative ai" stays).
func variants(ws []string) [][]string {
	type swap struct {
		at, n int
		to    []string
	}
	var swaps []swap
	for _, g := range synonymGroups {
		for _, m := range g {
			at := indexRun(ws, m)
			if at < 0 || inLonger(ws, g, m, at) {
				continue
			}
			for _, o := range g {
				if !slices.Equal(o, m) {
					swaps = append(swaps, swap{at, len(m), o})
				}
			}
		}
	}
	out := [][]string{ws}
	seen := map[string]bool{strings.Join(ws, " "): true}
	push := func(v []string) {
		if k := strings.Join(v, " "); !seen[k] && len(out) < maxVariants {
			seen[k] = true
			out = append(out, v)
		}
	}
	apply := func(v []string, s swap) []string { return slices.Concat(v[:s.at], s.to, v[s.at+s.n:]) }
	for _, s := range swaps {
		push(apply(ws, s))
	}
	for i, a := range swaps {
		for _, b := range swaps[i+1:] {
			if a.at+a.n > b.at && b.at+b.n > a.at {
				continue // the same words
			}
			// The later place first, so the earlier one's index holds.
			first, second := a, b
			if a.at < b.at {
				first, second = b, a
			}
			push(apply(apply(ws, first), second))
		}
	}
	return out
}

// inLonger reports whether member m at ws[at] lies inside a longer member
// of its group found in ws: "ai" in a typed "generative ai".
func inLonger(ws []string, g [][]string, m []string, at int) bool {
	for _, o := range g {
		if len(o) <= len(m) {
			continue
		}
		if i := indexRun(ws, o); i >= 0 && i <= at && at+len(m) <= i+len(o) {
			return true
		}
	}
	return false
}

// indexRun is where run starts in ws, or -1.
func indexRun(ws, run []string) int {
	for i := 0; i+len(run) <= len(ws); i++ {
		if slices.Equal(ws[i:i+len(run)], run) {
			return i
		}
	}
	return -1
}
