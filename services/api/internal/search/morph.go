package search

import (
	"math"
	"slices"
	"strings"
	"sync"
)

// Word families from the archive's own titles. "ai engineering" found 1
// job where "ai engineer" found dozens (2026-12-05): titles say Engineer,
// the query said engineering, and the two never matched. Two title words
// are one family when one starts with the other, the shorter is a word in
// its own right (familyMinLen letters, prefixMinDF titles) and the jobs
// titled with each are about the same thing: their mean vectors are close.
// The vector check keeps product and production, or intern and internal,
// apart, where a suffix list would join them.

const (
	// familyMinLen is the shortest stem a family may hang off: "data"
	// would take in database, "lead" leader.
	familyMinLen = 5
	// familyMaxExtra is how many letters a family member adds to the stem:
	// engineer+ing, design+er, intern+ship.
	familyMaxExtra = 4
	// familyCos is how close the two words' title centroids must be. On
	// the live archive (24,962 jobs, 2026-12-05): engineer~engineering
	// .975, intern~internship .976, design~designer .972, but
	// product~production .883, intern~internal .893, account~accounting
	// .904, which must stay apart.
	familyCos = 0.93
)

// famCache holds each looked-up word's family for one lexicon: a word's
// family costs a pass over the titles, and Read runs on every keystroke.
type famCache struct {
	mu sync.Mutex
	m  map[string]family
}

// family is a word's forms (the word first) and how many titles hold any
// of them.
type family struct {
	forms []string
	df    int
}

func newFamCache() *famCache { return &famCache{m: map[string]family{}} }

// forms is w's family: w first, then the title words that share its stem.
func (lx *Lexicon) forms(w string) []string { return lx.family(w).forms }

func (lx *Lexicon) family(w string) family {
	if lx.fam == nil {
		return family{forms: []string{w}, df: lx.df[w]}
	}
	lx.fam.mu.Lock()
	f, ok := lx.fam.m[w]
	lx.fam.mu.Unlock()
	if ok {
		return f
	}
	f.forms = []string{w}
	if cs := lx.familyCandidates(w); len(cs) > 0 {
		cw := lx.centroid(w)
		for _, c := range cs {
			if cosine(cw, lx.centroid(c)) >= familyCos {
				f.forms = append(f.forms, c)
			}
		}
	}
	f.df = lx.familyDF(f.forms)
	lx.fam.mu.Lock()
	lx.fam.m[w] = f
	lx.fam.mu.Unlock()
	return f
}

// familyCandidates are the title words that start with w or that w starts
// with, within familyMaxExtra letters, the shorter at least familyMinLen
// letters and each in prefixMinDF titles.
func (lx *Lexicon) familyCandidates(w string) []string {
	if len(w) < familyMinLen || lx.df[w] < prefixMinDF {
		return nil
	}
	var out []string
	for c, df := range lx.df {
		if c == w || df < prefixMinDF || len(c) < familyMinLen {
			continue
		}
		short, long := w, c
		if len(c) < len(w) {
			short, long = c, w
		}
		// A shorter word joins only when at least as common: engineering
		// folds into engineer, but engineer does not take in engine.
		if len(c) < len(w) && df < lx.df[w] {
			continue
		}
		if strings.HasPrefix(long, short) && len(long)-len(short) <= familyMaxExtra {
			out = append(out, c)
		}
	}
	// Map order would make a query read differently from one run to the
	// next when two members tie; the order only affects display.
	slices.Sort(out)
	return out
}

// centroid is the mean vector of the jobs whose title holds w (nil when
// none has a vector).
func (lx *Lexicon) centroid(w string) []float64 {
	var sum []float64
	for i, d := range lx.docs {
		if !hasWord(d.title, w) {
			continue
		}
		v := lx.vecs[i]
		if len(v) == 0 {
			continue
		}
		if sum == nil {
			sum = make([]float64, len(v))
		}
		if len(v) != len(sum) {
			continue
		}
		for k, x := range v {
			sum[k] += x
		}
	}
	return sum
}

func cosine(a, b []float64) float64 {
	if len(a) == 0 || len(a) != len(b) {
		return 0
	}
	var ab, aa, bb float64
	for i := range a {
		ab += a[i] * b[i]
		aa += a[i] * a[i]
		bb += b[i] * b[i]
	}
	if aa == 0 || bb == 0 {
		return 0
	}
	return ab / math.Sqrt(aa*bb)
}

func hasWord(ws []string, w string) bool {
	for _, x := range ws {
		if x == w {
			return true
		}
	}
	return false
}

// hasAny reports whether ws holds any of forms, and which.
func hasAny(ws, forms []string) (string, bool) {
	for _, f := range forms {
		if hasWord(ws, f) {
			return f, true
		}
	}
	return "", false
}

// familyDF is how many titles hold any of forms.
func (lx *Lexicon) familyDF(forms []string) int {
	if len(forms) == 1 {
		return lx.df[forms[0]]
	}
	n := 0
	for _, d := range lx.docs {
		if _, ok := hasAny(d.title, forms); ok {
			n++
		}
	}
	return n
}
