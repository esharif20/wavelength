// Package families groups the 30-day archive into role families (owner ask:
// "feel intelligent"): jobs clustered by their embeddings, each family named
// from its own titles, with the skills its ads ask for most and the ones
// rising. It is built once a night for everyone and holds no CV; what a
// family means for one owner (covered, missing, jobs a bullet would lift) is
// worked out per request in the market package, with no model.
package families

import (
	"math"
	"math/rand/v2"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/esharif20/wavelength/services/api/internal/search"
	"github.com/esharif20/wavelength/services/api/internal/vec"
)

// K is how many families the archive is split into, and so the most model
// calls a build makes (the daily cap is MaxCalls).
const K = 10

// Sizes and windows.
const (
	// MinJobs is the smallest family shown: a cluster smaller than this is
	// noise, not a family.
	MinJobs = 12
	// TrendDays is the sparkline: jobs posted per day, oldest first.
	TrendDays = 28
	// WeekDays is "this week".
	WeekDays = 7
	// MaxMust and MinMust bound the must-have skills; Rising is how many
	// rising skills a family lists.
	MaxMust, MinMust, Rising = 10, 6, 3
	iterations               = 25
)

// Skill is one skill a family's ads ask for: Jobs counts the family's jobs
// that name it (from the ads, never from the model).
type Skill struct {
	Skill string `json:"skill"`
	Jobs  int    `json:"jobs"`
}

// Family is one role family as built for everyone.
type Family struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Jobs is the family's open jobs in the window; Week those posted in the
	// last WeekDays; Trend jobs posted per day over TrendDays, oldest first.
	Jobs  int   `json:"jobs"`
	Week  int   `json:"week"`
	Trend []int `json:"trend"`
	// Must are the must-have skills, most asked first; Rising the skills
	// whose share of the family's ads grew most this week.
	Must   []Skill  `json:"must"`
	Rising []string `json:"rising"`
	// Model is true when Gemini chose Must and Rising from the counts and
	// quotes (checked against them); false when the counts alone did.
	Model    bool     `json:"model"`
	EventIDs []string `json:"event_ids"`
}

// Set is one night's build.
type Set struct {
	Built    time.Time `json:"built"`
	Families []Family  `json:"families"`
	// Calls is how many model calls the build made.
	Calls int `json:"calls"`
}

// Cluster splits jobs into at most k groups by spherical k-means on their
// vectors (cosine), seeded deterministically from the jobs' ids so a
// rebuild over the same archive gives the same families, then merges groups
// with no gap between them. Jobs without a full vector are left out.
// Groups are returned largest first, holding the jobs as given.
func Cluster(jobs []search.Job, k int) [][]search.Job {
	var js []search.Job
	for _, j := range jobs {
		if len(j.Vector) == vec.Dim && j.Lifecycle != "closed" {
			js = append(js, j)
		}
	}
	if len(js) == 0 || k < 1 {
		return nil
	}
	orig := make(map[string]search.Job, len(js))
	for _, j := range js {
		orig[j.EventID] = j
	}
	groups := merge(kmeans(centre(js), k))
	for _, g := range groups {
		for i, j := range g {
			g[i] = orig[j.EventID]
		}
	}
	sort.SliceStable(groups, func(a, b int) bool { return len(groups[a]) > len(groups[b]) })
	return groups
}

// centre takes the archive's mean out of every vector. bge vectors share a
// strong common direction (every job ad is "a job ad"), so raw cosines
// between different families sit close to those within one; measured on
// the live archive (2026-12-03), uncentred clusters merged into a single
// family. The copies hold the centred vectors.
func centre(js []search.Job) []search.Job {
	mean := make([]float64, vec.Dim)
	for _, j := range js {
		for d, x := range j.Vector {
			mean[d] += x
		}
	}
	for d := range mean {
		mean[d] /= float64(len(js))
	}
	out := make([]search.Job, len(js))
	for i, j := range js {
		v := make([]float64, vec.Dim)
		for d, x := range j.Vector {
			v[d] = x - mean[d]
		}
		j.Vector = unit(v)
		out[i] = j
	}
	return out
}

func dot(a, b []float64) float64 { return vec.Dot(a, b) }

// kmeans is spherical k-means++ with a fixed seed.
func kmeans(js []search.Job, k int) [][]search.Job {
	js = append([]search.Job(nil), js...)
	sort.Slice(js, func(a, b int) bool { return js[a].EventID < js[b].EventID })
	k = min(k, len(js))
	// k-means++ with a fixed seed.
	r := rand.New(rand.NewPCG(7, 11))
	cents := [][]float64{unit(js[r.IntN(len(js))].Vector)}
	dist := make([]float64, len(js))
	for len(cents) < k {
		total := 0.0
		for i, j := range js {
			best := math.Inf(1)
			for _, c := range cents {
				best = min(best, 1-vec.Dot(j.Vector, c))
			}
			dist[i] = best * best
			total += dist[i]
		}
		if total == 0 {
			break
		}
		x := r.Float64() * total
		pick := len(js) - 1
		for i, d := range dist {
			if x -= d; x <= 0 {
				pick = i
				break
			}
		}
		cents = append(cents, unit(js[pick].Vector))
	}
	assign := make([]int, len(js))
	for it := 0; it < iterations; it++ {
		moved := 0
		for i, j := range js {
			best, bc := -2.0, 0
			for c, cv := range cents {
				if s := vec.Dot(j.Vector, cv); s > best {
					best, bc = s, c
				}
			}
			if it == 0 || assign[i] != bc {
				moved++
			}
			assign[i] = bc
		}
		sums := make([][]float64, len(cents))
		for c := range sums {
			sums[c] = make([]float64, vec.Dim)
		}
		for i, j := range js {
			for d, x := range j.Vector {
				sums[assign[i]][d] += x
			}
		}
		for c := range cents {
			if n := vec.Norm(sums[c]); n > 0 {
				cents[c] = unit(sums[c])
			}
		}
		if moved == 0 {
			break
		}
	}
	groups := make([][]search.Job, len(cents))
	for i, j := range js {
		groups[assign[i]] = append(groups[assign[i]], j)
	}
	sort.SliceStable(groups, func(a, b int) bool { return len(groups[a]) > len(groups[b]) })
	for len(groups) > 0 && len(groups[len(groups)-1]) == 0 {
		groups = groups[:len(groups)-1]
	}
	return groups
}

// MergeCos is the centred cosine at which two clusters' centroids are one
// family. Measured on the live archive (2026-12-03, 5,952 open jobs, K=10):
// distinct families' nearest centroids sat at 0.22 to 0.51 and members at
// 0.31 to 0.62 from their own, while k-means' split halves of one family
// sit above 0.8.
const MergeCos = 0.6

// merge joins clusters k-means split without a gap between them, so K is an
// upper bound and the archive decides how many families there are.
func merge(groups [][]search.Job) [][]search.Job {
	type cl struct {
		jobs []search.Job
		c    []float64
		coh  float64
	}
	stat := func(js []search.Job) cl {
		sum := make([]float64, vec.Dim)
		for _, j := range js {
			for d, x := range j.Vector {
				sum[d] += x
			}
		}
		c := unit(sum)
		coh := 0.0
		for _, j := range js {
			coh += vec.Dot(j.Vector, c)
		}
		return cl{js, c, coh / float64(len(js))}
	}
	var cs []cl
	for _, g := range groups {
		if len(g) > 0 {
			cs = append(cs, stat(g))
		}
	}
	for {
		bi, bk, best := -1, -1, -2.0
		for i := range cs {
			for k := i + 1; k < len(cs); k++ {
				d := vec.Dot(cs[i].c, cs[k].c)
				if d >= MergeCos && d > best {
					bi, bk, best = i, k, d
				}
			}
		}
		if bi < 0 {
			break
		}
		cs[bi] = stat(append(append([]search.Job(nil), cs[bi].jobs...), cs[bk].jobs...))
		cs = append(cs[:bk], cs[bk+1:]...)
	}
	out := make([][]search.Job, len(cs))
	for i, c := range cs {
		out[i] = c.jobs
	}
	return out
}

func unit(v []float64) []float64 { u, _ := vec.Normalize(append([]float64(nil), v...)); return u }

// noise are title words that say level or contract, not the role.
var noise = map[string]bool{
	"senior": true, "sr": true, "junior": true, "jr": true, "lead": true, "staff": true, "principal": true, "head": true,
	"graduate": true, "grad": true, "intern": true, "internship": true, "trainee": true, "apprentice": true, "associate": true,
	"i": true, "ii": true, "iii": true, "iv": true, "1": true, "2": true, "3": true, "mid": true, "level": true, "entry": true,
	"contract": true, "permanent": true, "remote": true, "hybrid": true, "uk": true, "london": true, "the": true, "of": true,
	"and": true, "for": true, "in": true, "at": true, "with": true, "to": true, "a": true, "an": true, "new": true, "team": true,
	"m": true, "f": true, "d": true, "x": true, "w": true, "early": true, "career": true, "2026": true, "2027": true,
}

func titleWords(t string) []string {
	// A title's role is what comes before a qualifier: "Backend Engineer - Payments (Remote)".
	if i := strings.IndexAny(t, "(|,–—"); i > 0 {
		t = t[:i]
	}
	if i := strings.Index(t, " - "); i > 0 {
		t = t[:i]
	}
	f := strings.FieldsFunc(strings.ToLower(t), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '+' && r != '#' && r != '/'
	})
	out := f[:0]
	for _, w := range f {
		if !noise[w] {
			out = append(out, w)
		}
	}
	return out
}

// Name is a family's name from its titles: the phrase of one to three words
// that the most of its titles share and the fewest titles elsewhere do,
// longer phrases preferred when about as common. "Machine Learning
// Engineer", "Backend Engineer", "Data Analyst".
func Name(group []search.Job, all []search.Job) string {
	grams := func(js []search.Job) map[string]int {
		c := map[string]int{}
		for _, j := range js {
			seen := map[string]bool{}
			w := titleWords(j.Title)
			for n := 1; n <= 3; n++ {
				for i := 0; i+n <= len(w); i++ {
					g := strings.Join(w[i:i+n], " ")
					if !seen[g] {
						seen[g] = true
						c[g]++
					}
				}
			}
		}
		return c
	}
	in, every := grams(group), grams(all)
	pick := func(minShare float64, ok func(g string) bool) string {
		best, bs := "", -1.0
		for g, n := range in {
			share := float64(n) / float64(len(group))
			if share < minShare || !ok(g) {
				continue
			}
			rest := float64(every[g]-n+1) / float64(len(all)-len(group)+1)
			words := float64(strings.Count(g, " ") + 1)
			s := share * math.Log(1+share/rest) * (1 + 0.35*(words-1))
			if s > bs || (s == bs && g < best) {
				best, bs = g, s
			}
		}
		return best
	}
	// A role, not a topic: "AI Engineer" over "AI", "Engineering Manager"
	// over "Manager", when enough titles say it.
	best := pick(0.12, func(g string) bool {
		f := strings.Fields(g)
		return len(f) >= 2 && roleNouns[f[len(f)-1]]
	})
	if best == "" {
		best = pick(0.15, func(string) bool { return true })
	}
	if best == "" {
		return "Other roles"
	}
	return titleCase(best)
}

// roleNouns end a title's role.
var roleNouns = map[string]bool{"engineer": true, "scientist": true, "analyst": true, "manager": true, "architect": true,
	"developer": true, "researcher": true, "designer": true, "consultant": true, "specialist": true, "administrator": true,
	"technician": true, "tester": true, "programmer": true}

// acronyms keep their case in a name.
var acronyms = map[string]string{"ml": "ML", "ai": "AI", "ui": "UI", "ux": "UX", "qa": "QA", "sre": "SRE", "devops": "DevOps",
	"ios": "iOS", "llm": "LLM", "nlp": "NLP", "it": "IT", "bi": "BI", "hr": "HR", "fullstack": "Full-stack", "frontend": "Frontend", "backend": "Backend"}

func titleCase(g string) string {
	f := strings.Fields(g)
	for i, w := range f {
		if a, ok := acronyms[w]; ok {
			f[i] = a
		} else {
			f[i] = strings.ToUpper(w[:1]) + w[1:]
		}
	}
	return strings.Join(f, " ")
}

// slug is a family's id from its name.
func slug(name string) string {
	return strings.Trim(strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return '-'
	}, name), "-")
}

// counts are a family's skills as its ads name them (the taxonomy skills
// ingest extracted), with this week's and the earlier weeks' shares.
type count struct {
	skill            string
	jobs, week, prev int
	score            float64 // lift-weighted share: see skillScore
}

// baseRates are each skill's share of every job in the window, tech or not:
// the rate a family's own share is compared with.
func baseRates(all []search.Job) map[string]float64 {
	n := map[string]int{}
	for _, j := range all {
		seen := map[string]bool{}
		for _, s := range j.Skills {
			if !seen[s] {
				seen[s] = true
				n[s]++
			}
		}
	}
	out := make(map[string]float64, len(n))
	for s, c := range n {
		out[s] = float64(c) / float64(max(len(all), 1))
	}
	return out
}

// skillScore ranks a family's skills by how much more the family asks for
// one than the market does: share * log(1 + share/base). Raw frequency put
// Python, AWS and "Distributed Systems" on every family; lift keeps the
// share term so a skill one ad names does not win on rarity.
func skillScore(share, base float64) float64 {
	if base <= 0 {
		base = 1e-4
	}
	return share * math.Log(1+share/base)
}

// mergeCatchAll folds a family named by a bare role noun ("Engineer", "Other
// roles"), the naming fallback for a cluster whose titles share nothing else,
// into the nearest specific family: each of its jobs joins the family whose
// mean embedding is closest. Jobs without a vector are dropped with it. When
// no specific family exists the catch-all stays.
func mergeCatchAll(byName map[string][]search.Job, order []string) []string {
	generic := func(n string) bool {
		f := strings.Fields(strings.ToLower(n))
		return n == "Other roles" || (len(f) == 1 && roleNouns[f[0]])
	}
	cent := map[string][]float64{}
	for n, g := range byName {
		if !generic(n) {
			cent[n] = meanVec(g)
		}
	}
	if len(cent) == 0 {
		return order
	}
	var out []string
	for _, n := range order {
		if !generic(n) {
			out = append(out, n)
			continue
		}
		for _, j := range byName[n] {
			best, bs := "", -2.0
			for m, c := range cent {
				if s := cosine(j.Vector, c); s > bs || (s == bs && m < best) {
					best, bs = m, s
				}
			}
			if best != "" && bs > -2 && len(j.Vector) > 0 {
				byName[best] = append(byName[best], j)
			}
		}
		delete(byName, n)
	}
	return out
}

func meanVec(g []search.Job) []float64 {
	var m []float64
	for _, j := range g {
		if len(j.Vector) == 0 {
			continue
		}
		if m == nil {
			m = make([]float64, len(j.Vector))
		}
		if len(j.Vector) == len(m) {
			for i, x := range j.Vector {
				m[i] += x
			}
		}
	}
	return m
}

func cosine(a, b []float64) float64 {
	if len(a) == 0 || len(a) != len(b) {
		return -2
	}
	var d, na, nb float64
	for i := range a {
		d += a[i] * b[i]
		na += a[i] * a[i]
		nb += b[i] * b[i]
	}
	if na == 0 || nb == 0 {
		return -2
	}
	return d / math.Sqrt(na*nb)
}

func posted(j search.Job) time.Time {
	if t, err := time.Parse(time.RFC3339, j.PublishedAt); err == nil {
		return t
	}
	return j.ArrivedAt
}

func skillCounts(group []search.Job, base map[string]float64, now time.Time) (cs []count, week, prev int) {
	by := map[string]*count{}
	for _, j := range group {
		recent := now.Sub(posted(j)) < WeekDays*24*time.Hour
		if recent {
			week++
		} else {
			prev++
		}
		seen := map[string]bool{}
		for _, s := range j.Skills {
			if seen[s] {
				continue
			}
			seen[s] = true
			c := by[s]
			if c == nil {
				c = &count{skill: s}
				by[s] = c
			}
			c.jobs++
			if recent {
				c.week++
			} else {
				c.prev++
			}
		}
	}
	for _, c := range by {
		c.score = skillScore(float64(c.jobs)/float64(max(len(group), 1)), base[c.skill])
		cs = append(cs, *c)
	}
	sort.Slice(cs, func(a, b int) bool {
		if cs[a].score != cs[b].score {
			return cs[a].score > cs[b].score
		}
		if cs[a].jobs != cs[b].jobs {
			return cs[a].jobs > cs[b].jobs
		}
		return cs[a].skill < cs[b].skill
	})
	return cs, week, prev
}

// risingLocal are the skills whose share of this week's ads beat their
// share of the earlier ones by the most (at least two ads this week).
func risingLocal(cs []count, week, prev int) []string {
	if week == 0 {
		return []string{}
	}
	type r struct {
		s    string
		lift float64
	}
	var rs []r
	for _, c := range cs {
		if c.week < 2 {
			continue
		}
		now := float64(c.week) / float64(week)
		before := float64(c.prev+1) / float64(prev+1)
		if now > before {
			rs = append(rs, r{c.skill, now - before})
		}
	}
	sort.Slice(rs, func(a, b int) bool {
		if rs[a].lift != rs[b].lift {
			return rs[a].lift > rs[b].lift
		}
		return rs[a].s < rs[b].s
	})
	out := []string{}
	for i := 0; i < len(rs) && i < Rising; i++ {
		out = append(out, rs[i].s)
	}
	return out
}

// isRising reports a skill whose share grew this week (the check on the
// model's rising picks).
func isRising(cs []count, week, prev int, skill string) bool {
	for _, c := range cs {
		if strings.EqualFold(c.skill, skill) {
			return week > 0 && c.week >= 2 && float64(c.week)/float64(week) > float64(c.prev+1)/float64(prev+1)
		}
	}
	return false
}

func trend(group []search.Job, now time.Time) (t []int, week int) {
	t = make([]int, TrendDays)
	day := now.UTC().Truncate(24 * time.Hour)
	for _, j := range group {
		d := int(day.Sub(posted(j).UTC().Truncate(24*time.Hour)) / (24 * time.Hour))
		if d >= 0 && d < TrendDays {
			t[TrendDays-1-d]++
		}
		if d >= 0 && d < WeekDays {
			week++
		}
	}
	return t, week
}
