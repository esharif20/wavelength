package search

import (
	"context"
	"github.com/esharif20/wavelength/libs/go/geo"
	"strings"
	"unicode"
)

// Coverage (owner ask, "ai engineer runna"): when a search names a company
// no source covers, the api asks ingest to look for its public board
// (POST /discover). This reads which words of a query could be that
// company. It sits beside the query read (hybrid.go) and changes nothing in
// it.

// notNames are words a query uses that are never a company: function words
// and job-search words the archive's titles may lack.
var notNames = map[string]bool{
	"a": true, "an": true, "and": true, "or": true, "the": true, "in": true, "at": true, "for": true, "with": true, "of": true,
	"to": true, "on": true, "near": true, "from": true, "job": true, "jobs": true, "role": true, "roles": true, "position": true,
	"remote": true, "hybrid": true, "onsite": true, "office": true, "contract": true, "permanent": true, "full": true, "part": true,
	"time": true, "entry": true, "level": true, "early": true, "career": true, "careers": true, "hiring": true, "new": true, "grad": true,
	"uk": true, "us": true, "eu": true, "europe": true, "london": true, "visa": true, "sponsorship": true, "sponsor": true,
}

// Candidates are the names in q worth probing for a public board, most
// likely first: the company the query read named, if any (ingest skips one
// it already polls); otherwise each run of words the archive has never
// seen in a title, a company or a place ("runna"), then each such word on
// its own. A word the typo fix turns into a title word ("enginer") is a
// typo, not a company: probing it would only spend the daily allowance.
func (s *Service) Candidates(ctx context.Context, q string) ([]string, error) {
	version := s.Archive.Version()
	jobs, err := s.Archive.Recent(ctx, RecentDays)
	if err != nil {
		return nil, err
	}
	return s.lexicon(jobs, version).candidates(q), nil
}

func (lx *Lexicon) candidates(q string) []string {
	if p := lx.Read(q); p.Company != "" {
		return []string{p.Company}
	}
	raw := words(q)
	unknown := make([]bool, len(raw))
	for i, w := range raw {
		unknown[i] = lx.unseen(w) && lx.correct(stem(w)) == stem(w)
	}
	var runs, singles []string
	for i := 0; i < len(raw); {
		if !unknown[i] {
			i++
			continue
		}
		j := i
		for j < len(raw) && unknown[j] {
			j++
		}
		if j-i > 1 {
			runs = append(runs, strings.Join(raw[i:j], " "))
		}
		singles = append(singles, raw[i:j]...)
		i = j
	}
	out := append(runs, singles...)
	if len(out) > 5 {
		out = out[:5]
	}
	return out
}

// unseen reports a word that could name a company the archive lacks: three
// or more characters with a letter, in no title, no archived company, no
// place and no list of query words.
func (lx *Lexicon) unseen(w string) bool {
	if len(w) < 3 || notNames[w] || lx.df[stem(w)] > 0 || lx.cities[w] != "" {
		return false
	}
	if geo.Country(w) != "" {
		return false
	}
	letter := false
	for _, r := range w {
		if unicode.IsLetter(r) {
			letter = true
			break
		}
	}
	if !letter {
		return false
	}
	for c := range lx.companies {
		if c == w || strings.HasPrefix(c, w+" ") || strings.HasSuffix(c, " "+w) || strings.Contains(c, " "+w+" ") {
			return false
		}
	}
	return true
}
