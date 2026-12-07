package search

import (
	"cmp"
	"maps"
	"math"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/esharif20/wavelength/libs/go/geo"
	"github.com/esharif20/wavelength/libs/go/jobclass"
	"github.com/esharif20/wavelength/services/api/internal/vec"
)

// Hybrid search: the query decides relevance. A lexical score (BM25 over
// each job's title and company) and the query embedding's cosine are each
// ranked and fused by reciprocal rank; dials and CV only break ties
// (callers). The words a query is made of are read against the archive's
// own vocabulary first: a company it names and a place become filters, a
// misspelt word becomes the archive's nearest title word. Measured on the
// eval set (testdata/search_eval.json, search_eval_test.go).

// Lexicon is the archive's searchable text: built once per archive version.
type Lexicon struct {
	jobs      []Job
	docs      []lexDoc
	vecs      [][]float64    // jobs[i].Vector, in a list of their own for cosines
	df        map[string]int // title words: in how many jobs
	n         int
	avgLen    float64
	companies map[string]string // collapsed name -> name as archived
	cities    map[string]string // collapsed city names from archived locations -> name as archived
	countries map[string]bool   // country codes present in the archive
	modes     map[string]bool   // work modes ingest tagged (attrs.remote: remote, hybrid, onsite)
	grams     []gram            // completions (suggest.go)

	// For extend: each job's position, the title words in all, jobs per
	// city key, and when the lexicon was built in full.
	pos   map[string]int
	total int
	// Per job, for scoreAll: dedupe's posting keys as ids into keyID, and
	// the posted date parsed once (postedOK: a date at all).
	keyID    map[string]int32
	keyIDs   [][]int32
	postedAt []time.Time
	postedOK []bool
	cityN    map[string]int
	built    time.Time
	// fam holds word families (morph.go), built as queries ask.
	fam *famCache
}

type lexDoc struct {
	title, company []string
	// fams is the title's role families (rolefamily.go), read once here rather than per query.
	fams map[string]string
}

// rrfK is the reciprocal-rank constant (the usual 60): a rank's weight is
// 1/(k+rank), so the top few of either list matter and deep tails do not.
const rrfK = 60

// BM25 parameters, the usual ones.
const (
	bm25K1 = 1.2
	bm25B  = 0.75
)

// commonTitleDF is how many titles a word may be in and still be read as a
// company or city name: "Data" or "Elastic" as a company, or "Intern" as a
// mis-parsed city, must not swallow the word.
const commonTitleDF = 25

// words lower-cases s and splits it into words: letters and digits, with
// + and # kept inside (c++, c#).
func words(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '+' && r != '#'
	})
}

// tokens is words with a plural s dropped (engineers -> engineer), so the
// two forms match as one word.
func tokens(s string) []string {
	out := words(s)
	for i, w := range out {
		out[i] = stem(w)
	}
	return out
}

func stem(w string) string {
	if len(w) > 3 && strings.HasSuffix(w, "s") && !strings.HasSuffix(w, "ss") && !strings.HasSuffix(w, "us") {
		return w[:len(w)-1]
	}
	return w
}

// NewLexicon indexes jobs (in the order rankings will refer to).
func NewLexicon(jobs []Job) *Lexicon {
	lx := &Lexicon{df: map[string]int{}, companies: map[string]string{}, cities: map[string]string{},
		countries: map[string]bool{}, modes: map[string]bool{}, pos: make(map[string]int, len(jobs)),
		cityN: map[string]int{}, built: time.Now(), fam: newFamCache()}
	lx.jobs, lx.docs = make([]Job, 0, len(jobs)), make([]lexDoc, 0, len(jobs))
	lx.vecs = make([][]float64, 0, len(jobs))
	lx.keyID, lx.keyIDs = make(map[string]int32, len(jobs)*2), make([][]int32, 0, len(jobs))
	lx.postedAt, lx.postedOK = make([]time.Time, 0, len(jobs)), make([]bool, 0, len(jobs))
	for _, j := range jobs {
		lx.add(j)
	}
	// A company or city named like a common title word is not recognised as
	// one: a location parsed as "Intern" turned "ai engineer intern" into a
	// search for a town called Intern.
	for c := range lx.companies {
		if !lx.isCompany(c) {
			delete(lx.companies, c)
		}
	}
	for c, name := range lx.cities {
		if !lx.isCity(c, name) {
			delete(lx.cities, c)
		}
	}
	lx.grams = buildGrams(jobs, lx)
	return lx
}

// add indexes one job at the end of the lexicon; the caller filters the
// company and city names it added (isCompany, isCity).
func (lx *Lexicon) add(j Job) {
	d := lexDoc{title: tokens(j.Title), company: tokens(j.Company.Name)}
	d.fams = titleFamilies(d.title)
	lx.pos[j.EventID] = len(lx.jobs)
	lx.jobs, lx.docs, lx.vecs = append(lx.jobs, j), append(lx.docs, d), append(lx.vecs, j.Vector)
	var ids []int32
	for _, k := range postingKeys(j.URL, j.Company.Name, j.Title) {
		id, ok := lx.keyID[k]
		if !ok {
			id = int32(len(lx.keyID))
			lx.keyID[k] = id
		}
		ids = append(ids, id)
	}
	lx.keyIDs = append(lx.keyIDs, ids)
	at, ok := Posted(j.PublishedAt, farFuture)
	lx.postedAt, lx.postedOK = append(lx.postedAt, at), append(lx.postedOK, ok)
	lx.n = len(lx.jobs)
	lx.total += len(d.title)
	lx.avgLen = float64(lx.total) / float64(lx.n)
	seen := map[string]bool{}
	for _, w := range d.title {
		if !seen[w] {
			seen[w] = true
			lx.df[w]++
		}
	}
	if c := strings.Join(d.company, " "); c != "" {
		lx.companies[c] = strings.Join(strings.Fields(j.Company.Name), " ")
	}
	if j.Location != nil && j.Location.City != "" {
		c := strings.Join(tokens(j.Location.City), " ")
		lx.cities[c] = strings.Join(strings.Fields(j.Location.City), " ")
		lx.cityN[c]++
	}
	if c := j.Attrs["country"]; c != "" {
		lx.countries[c] = true
	}
	if m := j.Attrs["remote"]; m != "" {
		lx.modes[m] = true
	}
}

// isCompany: a one-word company that is a common title word ("Data") is
// not read as a company.
func (lx *Lexicon) isCompany(c string) bool {
	return strings.Contains(c, " ") || lx.df[c] <= commonTitleDF
}

// isCity: a city is a place the gazetteer knows: 218 of 505 archived city
// strings were not ("Deliveroo", "Dublin or Paris", "Hybrid Toronto"),
// from jobs stored before ingest checked them (ingest-quality.md). A real
// city often named in titles ("Engineer - London") is a location far more
// often still, so only a word titles use more than locations do stops
// being a place.
func (lx *Lexicon) isCity(c, name string) bool {
	if len(geo.Cities(name)) == 0 {
		return false
	}
	return strings.Contains(c, " ") || lx.df[c] <= commonTitleDF || lx.df[c] <= lx.cityN[c]
}

// lexExtendShare and lexMaxAge bound extend: past a twentieth new jobs, or
// a quarter of an hour, the lexicon is built again in full, which also
// catches edited titles and drops closed jobs.
const (
	lexExtendShare = 20
	lexMaxAge      = 15 * time.Minute
)

// extend is the lexicon with jobs it lacks added at the end, sharing what
// it already holds. Every arriving job moves the archive version, and a
// full build is 80-90 ms of a search (2026-12-04), so between full builds
// only the new jobs are indexed. Completions (grams) wait for the next
// full build. ok is false when a full build is due.
func (lx *Lexicon) extend(jobs []Job, now time.Time) (*Lexicon, bool) {
	if now.Sub(lx.built) > lexMaxAge {
		return nil, false
	}
	var fresh []Job
	for _, j := range jobs {
		if _, ok := lx.pos[j.EventID]; !ok {
			fresh = append(fresh, j)
		}
	}
	if len(fresh) == 0 {
		return lx, true
	}
	if len(fresh)*lexExtendShare > lx.n {
		return nil, false
	}
	nl := *lx
	// Appends copy, never writing lx's arrays.
	nl.jobs, nl.docs, nl.keyIDs = slices.Clip(lx.jobs), slices.Clip(lx.docs), slices.Clip(lx.keyIDs)
	nl.vecs = slices.Clip(lx.vecs)
	nl.postedAt, nl.postedOK, nl.keyID = slices.Clip(lx.postedAt), slices.Clip(lx.postedOK), maps.Clone(lx.keyID)
	nl.df, nl.pos, nl.cityN = maps.Clone(lx.df), maps.Clone(lx.pos), maps.Clone(lx.cityN)
	nl.companies, nl.cities = maps.Clone(lx.companies), maps.Clone(lx.cities)
	nl.countries, nl.modes = maps.Clone(lx.countries), maps.Clone(lx.modes)
	// New titles move the families' counts and centroids.
	nl.fam = newFamCache()
	known := func(m map[string]string) map[string]bool {
		out := make(map[string]bool, len(m))
		for k := range m {
			out[k] = true
		}
		return out
	}
	hadCo, hadCity := known(lx.companies), known(lx.cities)
	for _, j := range fresh {
		nl.add(j)
	}
	for c := range nl.companies {
		if !hadCo[c] && !nl.isCompany(c) {
			delete(nl.companies, c)
		}
	}
	for c, name := range nl.cities {
		if !hadCity[c] && !nl.isCity(c, name) {
			delete(nl.cities, c)
		}
	}
	return &nl, true
}

// Plan is what a query was read as.
type Plan struct {
	// Terms are the words matched against titles, misspellings fixed;
	// Text is what is embedded: the query as typed, corrected words
	// swapped in and place words left out.
	Terms []string
	Text  string
	// Company, City, Country and Mode are filters the query named; Mode is
	// a work mode as ingest tags it (remote, hybrid, onsite).
	Company string
	City    string
	Country string
	Mode    string
	// CityName is City as the archive spells it ("Paris"; City is "pari").
	CityName string
	// Shown is "Searching for: ..." when a word was corrected.
	Shown string
	// RoleType is the level the query names, read by jobclass as a title
	// would be ("ai engineer intern": internship), or empty.
	RoleType string
	// Role is the query's role phrase, its words in query order ("ai
	// engineer"): the most words of the query that titles hold together
	// (rolePhrase). Jobs whose title lacks any of them are other roles:
	// listed after the rest, or left out once the owner confirms the chip.
	// Empty when no title uses any of the query's role words.
	Role string
	// roleTerms are the indexes into Terms of Role's words; variants are
	// the role run and its synonym runs (synonyms.go), each as its words'
	// forms, the run itself first. words are Terms as typed, for display.
	roleTerms []int
	variants  [][][]string
	words     []string
	// forms are each term's word family (morph.go), parallel to Terms.
	forms [][]string
	// hard holds the filter kinds that filter hard: typed as a pattern ("in
	// London", "at Acme") or confirmed on the page. The rest are guesses.
	hard map[string]bool
}

// Kinds of reading a query can carry (Chip.Kind).
const (
	KindCompany  = "company"
	KindCity     = "city"
	KindCountry  = "country"
	KindMode     = "work_mode"
	KindRoleType = "role_type"
	KindRole     = "role"
)

// Chip sources: a pattern the owner typed, a guess from one word, or a
// guess the owner confirmed on the page.
const (
	SourceExplicit  = "explicit"
	SourceInferred  = "inferred"
	SourceConfirmed = "confirmed"
)

// Chip is one reading of the query, shown on the page to remove or
// confirm. Applied is false when a guess emptied the results and the
// search ran without it.
type Chip struct {
	Kind    string `json:"kind"`
	Value   string `json:"value"`
	Source  string `json:"source"`
	Applied bool   `json:"applied"`
}

// Chips lists the plan's readings.
func (p Plan) Chips() []Chip {
	var out []Chip
	add := func(kind, value string) {
		if value == "" {
			return
		}
		src := SourceInferred
		if p.hard[kind] {
			src = SourceExplicit
			if p.hard[kind+"!"] {
				src = SourceConfirmed
			}
		}
		out = append(out, Chip{Kind: kind, Value: value, Source: src, Applied: true})
	}
	add(KindCompany, p.Company)
	if p.City != "" {
		add(KindCity, p.CityName)
	}
	add(KindCountry, p.Country)
	add(KindMode, p.Mode)
	add(KindRoleType, p.RoleType)
	add(KindRole, p.Role)
	return out
}

// Adjust drops the readings of the given kinds and marks confirmed ones as
// hard filters (the page's chips).
func (p Plan) Adjust(drop, confirm []string) Plan {
	h := map[string]bool{}
	for k, v := range p.hard {
		h[k] = v
	}
	for _, k := range confirm {
		if !h[k] {
			h[k], h[k+"!"] = true, true
		}
	}
	p.hard = h
	return p.without(func(k string) bool { return slices.Contains(drop, k) })
}

// without clears the filters whose kind drop reports.
func (p Plan) without(drop func(kind string) bool) Plan {
	if drop(KindCompany) {
		p.Company = ""
	}
	if drop(KindCity) {
		p.City, p.CityName = "", ""
	}
	if drop(KindCountry) {
		p.Country = ""
	}
	if drop(KindMode) {
		p.Mode = ""
	}
	if drop(KindRoleType) {
		p.RoleType = ""
	}
	if drop(KindRole) {
		p.Role, p.roleTerms, p.variants = "", nil, nil
	}
	return p
}

// Loose is p without the guesses that left n jobs too few, and whether it
// dropped any. A guessed place goes under nearEmpty jobs; a guessed
// company only at none, since a company may have one opening.
func (p Plan) Loose(n int) (Plan, bool) {
	had := false
	q := p.without(func(k string) bool {
		if k == KindRoleType || k == KindRole || p.hard[k] || (k == KindCompany && n > 0) || n >= nearEmpty {
			return false
		}
		had = had || (k == KindCompany && p.Company != "") || (k == KindCity && p.City != "") ||
			(k == KindCountry && p.Country != "") || (k == KindMode && p.Mode != "")
		return true
	})
	return q, had
}

// nearEmpty is how few jobs a guessed place filter may leave before the
// search runs without it: a guess is not a filter.
const nearEmpty = 3

// Read reads a query against the archive's vocabulary.
func (lx *Lexicon) Read(q string) Plan {
	raw := words(q)
	ws := make([]string, len(raw))
	for i, w := range raw {
		ws[i] = stem(w)
	}
	used := make([]bool, len(ws))
	p := Plan{hard: map[string]bool{}}
	// A place or company right after "in" or "at" was typed as a filter; the
	// preposition is part of the pattern, not a word to match.
	pattern := func(i int, kind string, preps ...string) {
		if i > 0 && !used[i-1] && slices.Contains(preps, ws[i-1]) {
			used[i-1], p.hard[kind] = true, true
		}
	}
	// Longest match first, up to four words: "united kingdom", "jane street".
	match := func(set func(s string, i, n int) bool) (string, int, bool) {
		for n := min(4, len(ws)); n >= 1; n-- {
			for i := 0; i+n <= len(ws); i++ {
				if anyUsed(used[i : i+n]) {
					continue
				}
				s := strings.Join(ws[i:i+n], " ")
				if set(s, i, n) {
					for k := i; k < i+n; k++ {
						used[k] = true
					}
					return s, i, true
				}
			}
		}
		return "", 0, false
	}
	if s, i, ok := match(func(s string, _, _ int) bool { _, ok := lx.companies[s]; return ok }); ok {
		p.Company = lx.companies[s]
		pattern(i, KindCompany, "at")
	}
	if s, i, ok := match(func(s string, _, _ int) bool { _, ok := lx.cities[s]; return ok }); ok {
		p.City, p.CityName = s, lx.cities[s]
		pattern(i, KindCity, "in", "near")
	}
	// Countries by the gazetteer's names and codes, present in the archive.
	// A code of three letters or fewer is also a word ("ai" is Anguilla,
	// "it" Italy), so it counts only last in the query or after "in".
	var code string
	country := func(s string, i, n int) bool {
		c := geo.Country(strings.Join(raw[i:i+n], " "))
		if c == "" || !lx.countries[c] {
			return false
		}
		// A synonym seed word ("swe" is Sweden's code) is a country only
		// after "in".
		if len(s) <= 3 && (i+n != len(ws) || isSynonym(s)) && (i == 0 || ws[i-1] != "in") {
			return false
		}
		code = c
		return true
	}
	if _, i, ok := match(country); ok {
		p.Country = code
		pattern(i, KindCountry, "in")
	}
	if s, _, ok := match(func(s string, _, n int) bool { return n == 1 && lx.modes[s] }); ok {
		p.Mode = s
	}
	corrected, placed := false, false
	var shown, text []string
	for i, w := range ws {
		if used[i] {
			shown = append(shown, raw[i])
			// The company stays in what is embedded; a place does not
			// (it is a filter, and "london" pulled London titles of any
			// kind: eval "ai engeineer london" P@10 0).
			if p.Company != "" && strings.Contains(" "+strings.Join(tokens(p.Company), " ")+" ", " "+w+" ") {
				text = append(text, raw[i])
			} else {
				placed = true
			}
			continue
		}
		out := raw[i]
		c := ""
		if isSynonym(w) {
			// A seed word is a word as typed ("swe", "ml"), however few
			// titles use it: correcting it lost the role.
			c = w
		} else if i == len(ws)-1 {
			c = lx.completeWord(w)
		}
		if c == "" {
			c = lx.correct(w)
		}
		if c != w {
			w, out, corrected = c, c, true
		}
		p.Terms = append(p.Terms, w)
		p.words = append(p.words, out)
		shown = append(shown, out)
		text = append(text, out)
	}
	switch {
	case !corrected && !placed:
		p.Text = strings.Join(strings.Fields(q), " ")
	case len(text) > 0:
		p.Text = strings.Join(text, " ")
	default:
		p.Text = strings.Join(raw, " ")
	}
	if corrected {
		p.Shown = strings.Join(shown, " ")
	}
	if rt := jobclass.RoleType(strings.Join(p.Terms, " "), ""); rt != jobclass.RoleUnstated && rt != jobclass.RoleExperienced {
		p.RoleType = rt
	}
	p.forms = make([][]string, len(p.Terms))
	for i, t := range p.Terms {
		p.forms[i] = lx.family(t).forms
	}
	lx.rolePhrase(&p)
	return p
}

// minPhraseDF is how many titles must hold a set of query words together
// for the set to be read as the role. One is enough: the role is a guess
// that only orders (other roles are listed after) until confirmed, and a
// rare phrase is still a better guess than one of its words alone.
const minPhraseDF = 1

// phraseKeep is the share of a role phrase's titles that a longer phrase
// must keep to replace it.
const phraseKeep = 0.1

// A pair of words is a phrase when at least minPairTitles titles hold it
// and they are pairKeep of its rarer word's titles. On the live archive
// (2026-12-05) data analyst holds 7% of analyst titles and frontend
// developer 9% of frontend's; frontend react (1 title) and backend go
// (1) are two concepts.
const (
	minPairTitles = 2
	pairKeep      = 0.02
)

// rolePhrase sets p's role: the longest run of its role words (seniority
// words left out) that at least minPhraseDF titles hold together, the run
// most titles hold when runs tie. Words that form no phrase are separate
// concepts, and the role is the broadest of them. Search v3 took the single word most titles use, so "ai
// engineer" gated on "engineer" and listed IT, iOS and QA engineers while
// "ai" barely ranked (2026-12-05); the rare words are the ones that say
// which role.
func (lx *Lexicon) rolePhrase(p *Plan) {
	var cand []int
	for i, t := range p.Terms {
		if !levelWord(t) && (lx.familyDF(p.termForms(i)) > 0 || isSynonym(t)) {
			cand = append(cand, i)
		}
	}
	if len(cand) == 0 {
		return
	}
	// titles counts the titles holding cand[from:to], or a synonym run of
	// it, side by side in any order: a title n-gram ("AI Engineer",
	// "Engineer, AI", "ML Engineer"), so "startup" in "ai engineer startup"
	// is a modifier, not the role.
	titles := func(from, to int) ([][][]string, int) {
		vs := lx.phraseVariants(p, cand[from:to])
		n := 0
		for _, doc := range lx.docs {
			for _, v := range vs {
				if adjacent(doc.title, v) {
					n++
					break
				}
			}
		}
		return vs, n
	}
	set := func(from, to int, vs [][][]string) {
		p.roleTerms = append([]int(nil), cand[from:to]...)
		ws := make([]string, 0, to-from)
		for _, i := range p.roleTerms {
			ws = append(ws, p.word(i))
		}
		p.Role, p.variants = strings.Join(ws, " "), vs
	}
	// The best run of each length from two up; a longer run is the role
	// only while it keeps phraseKeep of the shorter run's titles, so a
	// modifier a few titles happen to carry ("ai engineer startup",
	// "fintech software engineer") stays a modifier.
	// The single words' title counts: a pair must keep phraseKeep of its
	// rarer word's, so words that seldom share a title ("frontend react")
	// are two concepts, not one role.
	single := make([]int, len(cand))
	singleVs := make([][][][]string, len(cand))
	for k := range cand {
		singleVs[k], single[k] = titles(k, k+1)
	}
	from, count := -1, 0
	for n := 2; n <= len(cand); n++ {
		best, bestN := -1, minPhraseDF-1
		var bestVs [][][]string
		for f := 0; f+n <= len(cand); f++ {
			if vs, c := titles(f, f+n); c > bestN {
				best, bestN, bestVs = f, c, vs
			}
		}
		if n == 2 && best >= 0 && (bestN < minPairTitles || float64(bestN) < pairKeep*float64(min(single[best], single[best+1]))) {
			break
		}
		if best < 0 || (n > 2 && float64(bestN) < phraseKeep*float64(count)) {
			break
		}
		from, count = best, bestN
		set(from, from+n, bestVs)
	}
	if from >= 0 {
		return
	}
	// Words that form no phrase are separate concepts ("ios developer",
	// "rust developer"): the role is the rarest, the one that says which
	// job, and titles holding the others too rank first among its jobs.
	// A tech word that is also plain English ("go" in Go.Compare led
	// "backend go", eval 2026-12-05) is the role only when nothing else is.
	best := -1
	for k, i := range cand {
		if single[k] == 0 || (plainEnglish[p.Terms[i]] && len(cand) > 1) {
			continue
		}
		if best < 0 || single[k] < single[best] {
			best = k
		}
	}
	if best < 0 {
		for k := range cand {
			if single[k] > 0 && (best < 0 || single[k] > single[best]) {
				best = k
			}
		}
	}
	if best >= 0 {
		set(best, best+1, singleVs[best])
	}
}

// plainEnglish are tech words that titles also use as ordinary English.
var plainEnglish = map[string]bool{"go": true, "it": true}

// levelWord reports whether a query word names a level, not a role:
// jobclass's level words, except the role nouns it counts as senior
// ("product manager" is a role, not a level).
func levelWord(w string) bool {
	switch w {
	case "manager", "director", "architect", "head":
		return false
	}
	return jobclass.TitleSeniority(w) != ""
}

// phraseVariants is the role run Terms[idx...] and its synonym runs
// (variants), each as its words' forms.
func (lx *Lexicon) phraseVariants(p *Plan, idx []int) [][][]string {
	ws := make([]string, len(idx))
	for k, i := range idx {
		ws[k] = p.Terms[i]
	}
	var out [][][]string
	for n, v := range variants(ws) {
		fv := make([][]string, len(v))
		for k, w := range v {
			if n == 0 {
				fv[k] = p.termForms(idx[k])
			} else {
				fv[k] = lx.family(w).forms
			}
		}
		out = append(out, fv)
	}
	return out
}

// word is term i as the query typed it (or as corrected).
func (p Plan) word(i int) string {
	if i < len(p.words) {
		return p.words[i]
	}
	return p.Terms[i]
}

// Also is the role's synonym runs titles use in its place ("ml
// engineer" for "ai engineer"), for the page to say what the role read
// covers.
func (p Plan) Also() []string {
	var out []string
	for _, v := range p.variants[min(1, len(p.variants)):] {
		ws := make([]string, len(v))
		for k, f := range v {
			ws[k] = f[0]
		}
		out = append(out, strings.Join(ws, " "))
	}
	return out
}

// adjacent reports whether title holds a run of len(terms) words, each a
// form of a different term.
func adjacent(title []string, terms [][]string) bool {
	n := len(terms)
	if n == 1 {
		_, ok := hasAny(title, terms[0])
		return ok
	}
	used := make([]bool, n)
windows:
	for s := 0; s+n <= len(title); s++ {
		clear(used)
		for _, w := range title[s : s+n] {
			k := slices.IndexFunc(terms, func(f []string) bool { return slices.Contains(f, w) })
			for k >= 0 && used[k] {
				next := slices.IndexFunc(terms[k+1:], func(f []string) bool { return slices.Contains(f, w) })
				if next < 0 {
					k = -1
				} else {
					k += 1 + next
				}
			}
			if k < 0 {
				continue windows
			}
			used[k] = true
		}
		return true
	}
	return false
}

// termForms is term i's family, or the term alone for a plan not made by
// Read.
func (p Plan) termForms(i int) []string {
	if i < len(p.forms) && len(p.forms[i]) > 0 {
		return p.forms[i]
	}
	return []string{p.Terms[i]}
}

// relatedTop is how close to the query, by vector rank over the whole
// archive, a job must be to count as related when its title holds none of
// the query's role words: about the top 1% of 22k jobs. "Associate" at an
// AI company sat at rank 1080 for "ai engineer" (cosine .70, above many
// real AI engineer ads), so the vector alone cannot tell the role apart.
const relatedTop = 200

// Related is the jobs related to the query: by event id, the query's role
// words in its title (none when it is related by vector rank alone). A
// title must hold the query's head, its role word most titles use ("ai
// engineer": engineer), so "Tax AI Expert" is not an AI engineer. Nil when
// the query names no role word any title uses, so nothing is gated.
//
// Without it the rules picked the pool and the embedding only ordered
// what was left: "ai engineer London" with Graduate and Junior removed
// 693 of 699 London jobs by level and showed the rest, Associate and
// Analyst roles among them (2026-12-04).
func (lx *Lexicon) Related(p Plan, q []float64) map[string][]string {
	return lx.related(p, lx.cosines(q))
}

// noVector is a job's cosine when it has no vector of the query's size:
// below any real cosine of unit vectors.
const noVector = -2.0

// cosines is each lexicon job's cosine to q, by position. Hybrid and
// Related both read it, so Retrieve takes the dot products once a query:
// each used to take its own pass over 22k jobs, 12 ms apiece on an M1.
func (lx *Lexicon) cosines(q []float64) []float64 {
	cos := make([]float64, len(lx.vecs))
	vec.DotsInto(cos, lx.vecs, q, noVector)
	return cos
}

// Retrieve is Hybrid and Related for one query from a single pass of dot
// products.
func (lx *Lexicon) Retrieve(p Plan, q []float64) (ids []string, scores []float64, related map[string][]string) {
	ids, scores, related, _ = lx.RetrieveNear(p, q, nil)
	return ids, scores, related
}

// RetrieveNear is Retrieve with each job's title cosine to the role
// phrase (tcos, by position; nil when titles have no vectors yet): a
// title within titleGate of the role is the role too, and near holds the
// jobs that are the role by their title's meaning alone.
func (lx *Lexicon) RetrieveNear(p Plan, q, tcos []float64) (ids []string, scores []float64, related map[string][]string, near map[string]bool) {
	cos := lx.cosines(q)
	ids, scores = lx.hybrid(p, cos)
	related, near = lx.relatedNear(p, cos, tcos)
	return ids, scores, related, near
}

// titleGate is the cosine of a title's embedding to the role phrase's at
// which the title is the role though no word of it matches. Live eval
// (2026-12-05, bge-small titles): 0.82 and 0.85 let Android titles into
// "ios developer" (P@10 0.3 -> 0.1 under the level chips); 0.88 loses
// nothing and lifts "data analyst london" 0.6 -> 0.8.
const titleGate = 0.88

func (lx *Lexicon) related(p Plan, cos []float64) map[string][]string {
	out, _ := lx.relatedNear(p, cos, nil)
	return out
}

func (lx *Lexicon) relatedNear(p Plan, cos, tcos []float64) (map[string][]string, map[string]bool) {
	if p.Role == "" {
		return nil, nil
	}
	// Each role term's forms, for the words a title is shown to hold.
	var terms [][]string
	for i, t := range p.Terms {
		if !levelWord(t) {
			terms = append(terms, p.termForms(i))
		}
	}
	// A title is the role when it holds a form of every word of the role
	// phrase, or of one of its synonym runs ("ML Engineer" for "ai
	// engineer").
	vs := p.variants
	if len(vs) == 0 {
		// A plan not made by Read: its role is one word of Terms.
		forms := []string{p.Role}
		for i, t := range p.Terms {
			if t == p.Role {
				forms = p.termForms(i)
			}
		}
		vs = [][][]string{{forms}}
	}
	floor := noVector
	if len(cos) > relatedTop {
		floor = kthLargest(cos, relatedTop)
	}
	var head []string
	if len(terms) > 0 {
		head = terms[len(terms)-1]
	}
	genericHead := head != nil && (slices.Contains(head, "scheme") || slices.Contains(head, "programme") || slices.Contains(head, "program"))
	// The role phrase's own families, and the head a title of them must not contradict.
	qf := titleFamilies(tokens(p.Role))
	qhead := queryHeadFamily(head, qf)
	out, near := map[string][]string{}, map[string]bool{}
	for i, j := range lx.jobs {
		title := lx.docs[i].title
		var hit []string
		for _, t := range terms {
			if w, ok := hasAny(title, t); ok && !slices.Contains(hit, w) {
				hit = append(hit, w)
			}
		}
		hasRole := false
		for n, v := range vs {
			if !holdsAll(title, v) {
				continue
			}
			hasRole = true
			if n > 0 {
				// Matched by a synonym: show the title's words for it.
				for _, f := range v {
					if w, ok := hasAny(title, f); ok && !slices.Contains(hit, w) {
						hit = append(hit, w)
					}
				}
			}
			break
		}
		byTitle := !hasRole && tcos != nil && tcos[i] >= titleGate
		// A role word does not admit a title whose head noun is a different role: "Embedded Intelligence Analyst" is
		// not an embedded engineer (search-health-1206).
		if hasRole && head != nil && otherHeadNoun(title, head) {
			hasRole = false
		}
		// By vector rank alone a title must still hold the role's head (its last word: "analyst") and one more of
		// its words, else "Data Engineer" is a data analyst and a ServiceNow Developer a frontend developer. A
		// title near the role in meaning holds the head alone ("Research Scientist" for "applied scientist"). A
		// scheme or programme is no role head: those queries are not gated by it.
		byRank := false
		if cos[i] >= floor {
			switch {
			case len(terms) < 2 && !genericHead:
			case genericHead:
				byRank = true
			case holdsHead(title, head):
				byRank = holdsOther(title, terms[:len(terms)-1]) || (tcos != nil && tcos[i] >= headNear)
			}
		}
		// A title near the role in meaning is not the role when its head noun is another role's: "Data Engineer"
		// sat at title cosine .88 or more to "data analyst" (search-precision-1207).
		if byTitle && head != nil && otherHeadNoun(title, head) {
			byTitle = false
		}
		// The role family decides on titles before the vector does. A title of another family is never the role by
		// meaning or rank; one holding the role's own words still is ("Cloud Support Engineer" for "cloud engineer",
		// though support outranks its other families). A title of the query's family is the role when it holds a
		// head noun of the query's kind ("ML Engineer" for "ai engineer", not "AI Product Manager" or "Tax AI
		// Expert"). A title with no family keeps the word, meaning and rank paths above.
		byFamily := false
		if tf := lx.docs[i].fams; len(qf) > 0 && len(tf) > 0 {
			if !sameFamily(qf, tf) {
				byTitle, byRank = false, false
			} else if holdsHeadOf(title, qhead) {
				byFamily = true
				if len(hit) == 0 {
					hit = familyWords(qf, tf)
				}
			}
		}
		if hasRole || byTitle || byRank || byFamily {
			out[j.EventID] = hit
		}
		if byTitle {
			near[j.EventID] = true
		}
	}
	return out, near
}

// headNear is how close a title must be to the role, by meaning, to be admitted by vector rank holding only the
// role's head ("Research Scientist" for "applied scientist"); below titleGate, which makes the title the role.
const headNear = 0.70

// abbrevHeads are the short forms owners type for a head noun.
var abbrevHeads = map[string][]string{"dev": {"developer", "engineer"}, "swe": {"engineer", "developer"}, "eng": {"engineer", "developer"}, "engr": {"engineer"}}

// headFamily groups the head nouns that name one kind of role; a title with a noun of another family is another role.
var headFamily = map[string]string{"engineer": "eng", "developer": "eng", "programmer": "eng", "analyst": "analyst", "scientist": "scientist",
	"researcher": "researcher", "manager": "manager", "designer": "designer", "consultant": "consultant", "recruiter": "recruiter",
	"accountant": "accountant", "technician": "technician", "administrator": "admin", "coordinator": "coordinator",
	"trader": "trader"}

// otherHeadNoun reports whether title has a head noun of another family than head's, and none of head's own.
func otherHeadNoun(title, head []string) bool {
	fam := ""
	for _, f := range head {
		if g, ok := headFamily[f]; ok {
			fam = g
		}
	}
	if fam == "" {
		return false
	}
	other := false
	for _, w := range title {
		if g, ok := headFamily[w]; ok {
			if g == fam {
				return false
			}
			other = true
		}
	}
	return other
}

// holdsOther reports whether title holds a form of any of the role's other words.
func holdsOther(title []string, terms [][]string) bool {
	for _, f := range terms {
		if _, ok := hasAny(title, f); ok {
			return true
		}
	}
	return false
}

// holdsHead reports whether title holds a form of the head word, or a word it is the start of ("dev" for "developer").
func holdsHead(title, forms []string) bool {
	if _, ok := hasAny(title, forms); ok {
		return true
	}
	// The head's own family answers for it: a frontend engineer is a frontend developer.
	var more []string
	for _, f := range forms {
		more = append(more, abbrevHeads[f]...)
		if g, ok := headFamily[f]; ok {
			for w, h := range headFamily {
				if h == g {
					more = append(more, w)
				}
			}
		}
	}
	if _, ok := hasAny(title, more); ok {
		return true
	}
	for _, w := range title {
		for _, f := range forms {
			if len(f) >= 3 && strings.HasPrefix(w, f) {
				return true
			}
		}
	}
	return false
}

// holdsAll reports whether title holds a form of each word of v.
func holdsAll(title []string, v [][]string) bool {
	for _, f := range v {
		if _, ok := hasAny(title, f); !ok {
			return false
		}
	}
	return true
}

// kthLargest is the k-th largest of xs (1-based), by a min-heap of the k
// largest seen: one pass, where sorting a copy of 22k took about 2 ms.
func kthLargest(xs []float64, k int) float64 {
	h := make([]float64, 0, k)
	down := func(i int) {
		for {
			c := 2*i + 1
			if c >= len(h) {
				return
			}
			if c+1 < len(h) && h[c+1] < h[c] {
				c++
			}
			if h[i] <= h[c] {
				return
			}
			h[i], h[c] = h[c], h[i]
			i = c
		}
	}
	for _, x := range xs {
		switch {
		case len(h) < k:
			h = append(h, x)
			for i := len(h) - 1; i > 0 && h[(i-1)/2] > h[i]; i = (i - 1) / 2 {
				h[i], h[(i-1)/2] = h[(i-1)/2], h[i]
			}
		case x > h[0]:
			h[0] = x
			down(0)
		}
	}
	return h[0]
}

func anyUsed(bs []bool) bool {
	for _, b := range bs {
		if b {
			return true
		}
	}
	return false
}

// completeWord is the title word the last word of a query starts, when it
// was typed only in part: the archive's most common title word that
// begins with w. "" when w is itself a word of prefixMinDF titles or more,
// or nothing common begins with it. Search runs as the owner types, so
// "machine learn" is a search for machine learning (typo correction read
// it as "lean"), while "infra" stays infra: completing every word sent
// "app" to "applied" and "street" to "streetwork".
func (lx *Lexicon) completeWord(w string) string {
	if len(w) < 3 || lx.df[w] >= prefixMinDF {
		return ""
	}
	best, bestDF := "", 0
	for c, df := range lx.df {
		if len(c) > len(w) && strings.HasPrefix(c, w) && (df > bestDF || df == bestDF && c < best) {
			best, bestDF = c, df
		}
	}
	if bestDF < prefixMinDF {
		return ""
	}
	return best
}

// prefixMinDF is how many titles make a word a word: one typed whole is
// left as it is, and a completion must be in at least as many.
const prefixMinDF = 5

// correct returns w, or the archive's most common title word within one
// edit (two for long words) when w is in no title. Short words and numbers
// are left alone: "ai", "go", "c#".
func (lx *Lexicon) correct(w string) string {
	if len(w) < 4 || lx.df[w] > 0 {
		return w
	}
	maxD := 1
	if len(w) >= 8 {
		maxD = 2
	}
	best, bestDF := w, 0
	for c, df := range lx.df {
		if abs(len(c)-len(w)) > maxD {
			continue
		}
		// Ties go to the first in order: map order made a tied query read
		// differently from one search to the next.
		if d := editDistance(w, c, maxD); d <= maxD && (df > bestDF || df == bestDF && c < best) {
			best, bestDF = c, df
		}
	}
	return best
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

// editDistance is the optimal-string-alignment distance (insert, delete,
// substitute, swap two neighbours), stopping early past max.
func editDistance(a, b string, max int) int {
	ra, rb := []rune(a), []rune(b)
	prev2 := make([]int, len(rb)+1)
	prev := make([]int, len(rb)+1)
	cur := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur[0] = i
		low := cur[0]
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
			if i > 1 && j > 1 && ra[i-1] == rb[j-2] && ra[i-2] == rb[j-1] {
				cur[j] = min(cur[j], prev2[j-2]+1)
			}
			low = min(low, cur[j])
		}
		if low > max {
			return max + 1
		}
		prev2, prev, cur = prev, cur, prev2
	}
	return prev[len(rb)]
}

// Allows reports whether job i passes the plan's filters.
func (lx *Lexicon) allows(p Plan, j Job, i int) bool {
	if p.Company != "" && strings.Join(lx.docs[i].company, " ") != strings.Join(tokens(p.Company), " ") {
		return false
	}
	if p.City != "" && (j.Location == nil || strings.Join(tokens(j.Location.City), " ") != p.City) {
		return false
	}
	if p.Country != "" && j.Attrs["country"] != p.Country {
		return false
	}
	if p.Mode != "" && j.Attrs["remote"] != p.Mode {
		return false
	}
	return true
}

// bm25 is job i's lexical score for the plan's terms: title words count
// fully, company words at half (a company not named as a filter).
func (lx *Lexicon) bm25(p Plan, i int) float64 {
	return lx.lexScorer(p)(i)
}

// lexScorer is bm25 for one plan: each term's idf is looked up once, not
// once a job.
func (lx *Lexicon) lexScorer(p Plan) func(i int) float64 {
	// A term counts in any of its forms ("engineering" in an Engineer
	// title), with the idf of the family as one word.
	type term struct {
		forms []string
		idf   float64
	}
	var ts []term
	// role is the role phrase's words and their idf, for titles that use
	// a synonym run in its place.
	var role []term
	for i, t := range p.Terms {
		f := p.termForms(i)
		df := lx.df[t]
		if len(f) > 1 {
			df = lx.family(t).df
		}
		idf := math.Log(1 + (float64(lx.n)-float64(df)+0.5)/(float64(df)+0.5))
		if df > 0 {
			ts = append(ts, term{f, idf})
		}
		if slices.Contains(p.roleTerms, i) {
			// A word no title uses ("swe") scores as the rarest.
			role = append(role, term{f, idf})
		}
	}
	syn := len(p.variants) > 1
	return func(i int) float64 {
		d := lx.docs[i]
		s := 0.0
		for _, t := range ts {
			tf := 0.0
			for _, w := range d.title {
				if slices.Contains(t.forms, w) {
					tf++
				}
			}
			for _, w := range d.company {
				if slices.Contains(t.forms, w) {
					tf += 0.5
				}
			}
			if tf == 0 {
				continue
			}
			norm := 1 - bm25B + bm25B*float64(len(d.title))/lx.avgLen
			s += t.idf * tf * (bm25K1 + 1) / (tf + bm25K1*norm)
		}
		// Words typed together that stand together in the title ("research
		// engineer") are the phrase, not two words anywhere in it.
		for k := 0; k+1 < len(p.Terms); k++ {
			a, b := p.termForms(k), p.termForms(k+1)
			for x := 0; x+1 < len(d.title); x++ {
				if slices.Contains(a, d.title[x]) && slices.Contains(b, d.title[x+1]) {
					s += phraseBonus
					break
				}
			}
		}
		// A title using a synonym run for the role ("ML Engineer" for "ai
		// engineer") gets most of what the role's missing words would have
		// scored, and the phrase bonus.
		if syn && !holdsAll(d.title, p.variants[0]) {
			for _, v := range p.variants[1:] {
				if !adjacent(d.title, v) {
					continue
				}
				// As one occurrence of each missing word would score.
				norm := 1 - bm25B + bm25B*float64(len(d.title))/lx.avgLen
				once := (bm25K1 + 1) / (1 + bm25K1*norm)
				for _, t := range role {
					if _, ok := hasAny(d.title, t.forms); !ok {
						s += synonymShare * t.idf * once
					}
				}
				s += phraseBonus * float64(max(len(role)-1, 0))
				break
			}
		}
		return s
	}
}

// phraseBonus is added per adjacent pair of query words found adjacent in
// a title: about one rare word's idf, so a phrase outranks scattered words.
const phraseBonus = 3.0

// synonymShare is how much of a role word's idf a synonym standing in for
// it scores: the typed word stays first among equals.
const synonymShare = 0.8

// Hybrid ranks the lexicon's jobs for plan p and the query vector q (the
// embedding of p.Text): the event ids that pass p's filters, best first,
// with each one's fused score. A filter that matches nothing is dropped, so
// a query never comes back empty for a place or company the archive lacks.
func (lx *Lexicon) Hybrid(p Plan, q []float64) ([]string, []float64) {
	return lx.hybrid(p, lx.cosines(q))
}

func (lx *Lexicon) hybrid(p Plan, cos []float64) ([]string, []float64) {
	jobs := lx.jobs
	var idx []int32
	for i, j := range jobs {
		if lx.allows(p, j, i) {
			idx = append(idx, int32(i))
		}
	}
	if len(idx) == 0 && (p.Company != "" || p.City != "" || p.Country != "" || p.Mode != "") {
		p.Company, p.City, p.Country, p.Mode = "", "", "", ""
		return lx.hybrid(p, cos)
	}
	// Positions into idx throughout. Ties go to the lower position, as the
	// stable sorts this replaced gave them.
	type pair struct {
		s float64
		n int32
	}
	best := func(a, b pair) int {
		if c := cmp.Compare(b.s, a.s); c != 0 {
			return c
		}
		return cmp.Compare(a.n, b.n)
	}
	// Vector ranks: one sort of (cosine, position) pairs. A job without a
	// vector ranks as cosine 0.
	vo := make([]pair, len(idx))
	for n, i := range idx {
		vo[n] = pair{cos[i], int32(n)}
		if cos[i] == noVector {
			vo[n].s = 0
		}
	}
	slices.SortFunc(vo, best)
	rv := make([]int32, len(idx))
	for k, o := range vo {
		rv[o.n] = int32(k + 1)
	}
	// Lexical ranks, over the few jobs with a lexical score.
	bm := lx.lexScorer(p)
	var lo []pair
	for n, i := range idx {
		if x := bm(int(i)); x > 0 {
			lo = append(lo, pair{x, int32(n)})
		}
	}
	slices.SortFunc(lo, best)
	isLex := make([]bool, len(idx))
	for k, o := range lo {
		isLex[o.n] = true
		lo[k].s = 1/float64(rrfK+rv[o.n]) + 1/float64(rrfK+k+1)
	}
	slices.SortFunc(lo, best)
	// The rest fuse by vector rank alone, so vo (less the lexical jobs) is
	// already in fused order: merge the two lists rather than sort 22k.
	ids := make([]string, 0, len(idx))
	scores := make([]float64, 0, len(idx))
	emit := func(o pair) {
		ids, scores = append(ids, jobs[idx[o.n]].EventID), append(scores, o.s)
	}
	l := 0
	for _, o := range vo {
		if isLex[o.n] {
			continue
		}
		o.s = 1 / float64(rrfK+rv[o.n])
		for l < len(lo) && best(lo[l], o) < 0 {
			emit(lo[l])
			l++
		}
		emit(o)
	}
	for ; l < len(lo); l++ {
		emit(lo[l])
	}
	return ids, scores
}
