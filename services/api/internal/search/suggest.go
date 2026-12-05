package search

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"
)

// Completions for the search box, read from the archive: the title
// phrases many titles share, company names and cities. No hand lists, so
// they follow whatever the archive holds.

// gram is one completion: key is lower-case words, show what is offered.
type gram struct {
	key, show string
	n         int
}

// minGram is how many titles a phrase must be in to be offered: below it
// the phrase is one employer's wording, not a role people search for.
const minGram = 3

// maxSuggest is how many completions the box shows.
const maxSuggest = 5

// buildGrams counts title phrases of one to three words (each once per
// title) and adds companies and cities, sorted by key for prefix search.
func buildGrams(jobs []Job, lx *Lexicon) []gram {
	count := map[string]int{}
	for _, j := range jobs {
		ws := words(j.Title)
		seen := map[string]bool{}
		for n := 1; n <= 3; n++ {
			for i := 0; i+n <= len(ws); i++ {
				g := strings.Join(ws[i:i+n], " ")
				// A one-letter word is a fragment ("(m/f)"), not a phrase.
				if slices.ContainsFunc(ws[i:i+n], func(w string) bool { return len(w) < 2 }) {
					continue
				}
				if !seen[g] {
					seen[g] = true
					count[g]++
				}
			}
		}
	}
	// A company or city is offered once, as the archive spells it.
	named := map[string]bool{}
	for _, name := range lx.companies {
		named[strings.ToLower(name)] = true
	}
	for _, name := range lx.cities {
		named[strings.ToLower(name)] = true
	}
	var out []gram
	for k, n := range count {
		if n >= minGram && !named[k] {
			out = append(out, gram{key: k, show: k, n: n})
		}
	}
	jobsAt := map[string]int{}
	for _, j := range jobs {
		jobsAt[strings.ToLower(strings.Join(strings.Fields(j.Company.Name), " "))]++
		if j.Location != nil {
			jobsAt[strings.ToLower(strings.Join(strings.Fields(j.Location.City), " "))]++
		}
	}
	for _, name := range lx.companies {
		k := strings.ToLower(name)
		out = append(out, gram{key: k, show: name, n: jobsAt[k]})
	}
	for _, name := range lx.cities {
		if k := strings.ToLower(name); !slices.ContainsFunc(out, func(g gram) bool { return g.key == k && g.show != k }) {
			out = append(out, gram{key: k, show: name, n: jobsAt[k]})
		}
	}
	slices.SortFunc(out, func(a, b gram) int { return cmp.Compare(a.key, b.key) })
	return out
}

// complete is up to max completions of prefix, the most common first.
func (lx *Lexicon) complete(prefix string, max int) []gram {
	i, _ := slices.BinarySearchFunc(lx.grams, prefix, func(g gram, p string) int { return cmp.Compare(g.key, p) })
	var hits []gram
	for ; i < len(lx.grams) && strings.HasPrefix(lx.grams[i].key, prefix); i++ {
		if lx.grams[i].key != prefix {
			hits = append(hits, lx.grams[i])
		}
	}
	slices.SortStableFunc(hits, func(a, b gram) int { return cmp.Compare(b.n, a.n) })
	return hits[:min(max, len(hits))]
}

// Suggest completes what is typed so far: the longest tail of the words
// that starts an archive phrase, company or city, with the words before
// it kept. A misspelt word is first swapped for the archive's nearest
// title word (correct), so "ai engeineer" still completes.
func (lx *Lexicon) Suggest(q string) []string {
	ws := words(q)
	if len(ws) == 0 {
		return []string{}
	}
	open := !strings.HasSuffix(q, " ") // the last word may be half typed
	for i, w := range ws {
		if i == len(ws)-1 && open {
			continue
		}
		if c := lx.correct(stem(w)); c != stem(w) {
			ws[i] = c
		}
	}
	out := lx.suggest(ws, open)
	if len(out) == 0 && open {
		last := len(ws) - 1
		if c := lx.correct(stem(ws[last])); c != stem(ws[last]) {
			ws[last] = c
			out = lx.suggest(ws, true)
		}
	}
	if out == nil {
		out = []string{}
	}
	return out
}

func (lx *Lexicon) suggest(ws []string, open bool) []string {
	var out []string
	typed := strings.Join(ws, " ")
	for k := 0; k < len(ws) && len(out) < maxSuggest; k++ {
		prefix := strings.Join(ws[k:], " ")
		if !open {
			prefix += " "
		}
		head := strings.Join(ws[:k], " ")
		for _, g := range lx.complete(prefix, maxSuggest) {
			s := strings.TrimSpace(head + " " + g.show)
			if len(out) < maxSuggest && strings.ToLower(s) != typed && !slices.ContainsFunc(out, func(o string) bool { return strings.EqualFold(o, s) }) {
				out = append(out, s)
			}
		}
	}
	return out
}

// ReadAnswer is GET /search/read: how the query would be read and what it
// could complete to. No embedding, so it answers as the owner types.
type ReadAnswer struct {
	Read        *Read    `json:"read"`
	Suggestions []string `json:"suggestions"`
}

// ReadQuery reads text against the archive. Before the archive is in
// memory it answers the text alone and starts the load.
func (s *Service) ReadQuery(ctx context.Context, text string) (ReadAnswer, error) {
	text = strings.TrimLeft(text, " ")
	if !s.Archive.Warm(ctx, RecentDays) {
		return ReadAnswer{Read: &Read{Text: strings.TrimSpace(text)}, Suggestions: []string{}}, nil
	}
	version := s.Archive.Version()
	jobs, err := s.Archive.Recent(ctx, RecentDays)
	if err != nil {
		return ReadAnswer{}, err
	}
	lx := s.lexicon(jobs, version)
	s.families.refresh(s.Archive, time.Now())
	r := readOf(lx.Read(text))
	s.familyRead(r, nil)
	return ReadAnswer{Read: r, Suggestions: lx.Suggest(text)}, nil
}
