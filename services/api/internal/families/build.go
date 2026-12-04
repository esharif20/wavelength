package families

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/esharif20/wavelength/libs/go/jobclass"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/blob"
	"github.com/esharif20/wavelength/services/api/internal/search"
)

// MaxCalls is the most model calls in one UTC day (the Lead's cap). A build
// makes at most K, so one build a day fits with room for one retry of a
// failed family.
const MaxCalls = 12

// PerFamily is about how many jobs one family holds when a field is split.
const PerFamily = 120

// techFields are the radar's sectors that make families.
var techFields = map[string]bool{
	jobclass.FieldSoftware: true, jobclass.FieldML: true, jobclass.FieldData: true,
	jobclass.FieldInfra: true, jobclass.FieldSecurity: true,
}

// fieldOf is the job's sector as ingest tagged it, else from its title,
// else the nearest field centroid of its embedding (jobclass.FieldFromVector,
// with a margin), so a title the rules cannot read still lands in a sector.
func fieldOf(j search.Job) string {
	if f := j.Attrs["field"]; f != "" {
		return f
	}
	if f := jobclass.Field(j.Title, ""); f != "" {
		return f
	}
	f, _ := jobclass.FieldFromVector(j.Vector)
	return f
}

// Window is the archive the families are built from, in days by the
// posting's date (the window /market/next reads).
const Window = 30

// Key is where the latest build is kept. It holds ad-derived data only.
const Key = "families/latest.json"

const (
	maxAskSkills = 40
	maxQuotes    = 30
	maxTitles    = 15
	maxQuote     = 200
	parallel     = 3
)

// Budget guards model calls (mail.Budget's shape; mail cannot be imported
// here without a cycle).
type Budget interface {
	Reserve(ctx context.Context, dayKey string, cap int, monthKey string, worst, ceiling int64, callID string) (string, error)
	Settle(ctx context.Context, monthKey, callID string, actual int64) error
}

// Builder builds the families once a day.
type Builder struct {
	Recent func(ctx context.Context, days int) ([]search.Job, error)
	Blob   blob.Store
	// Model is nil where there is no Vertex (the local stack): the counts
	// alone choose the skills.
	Model Model
	// Budget is mail.FirestoreBudget: a daily call count of its own and the
	// monthly spend ceiling shared with mail and tailor.
	Budget Budget
	// Cost prices a call in micro-USD (mail.Cost); ok false when unpriced.
	Cost      func(model string, in, out int) (int64, bool)
	Ceiling   int64
	MaxOutput int
	Now       func() time.Time
}

func (b *Builder) now() time.Time {
	if b.Now != nil {
		return b.Now()
	}
	return time.Now()
}

// Latest is the stored build; ok false when there is none.
func (b *Builder) Latest(ctx context.Context) (Set, bool, error) {
	raw, _, err := b.Blob.Get(ctx, Key)
	if errors.Is(err, blob.ErrNotFound) {
		return Set{}, false, nil
	}
	if err != nil {
		return Set{}, false, err
	}
	var s Set
	if err := json.Unmarshal(raw, &s); err != nil {
		return Set{}, false, err
	}
	return s, true, nil
}

// Daily builds unless today's build exists (force rebuilds anyway, still
// inside the day's call cap). built reports whether it ran.
func (b *Builder) Daily(ctx context.Context, force bool) (s Set, built bool, err error) {
	now := b.now().UTC()
	if !force {
		if s, ok, err := b.Latest(ctx); err == nil && ok && s.Built.UTC().Format(time.DateOnly) == now.Format(time.DateOnly) {
			return s, false, nil
		}
	}
	jobs, err := b.Recent(ctx, Window)
	if err != nil {
		return Set{}, false, err
	}
	s = b.Build(ctx, jobs)
	raw, _ := json.Marshal(s)
	if err := b.Blob.Put(ctx, Key, raw); err != nil {
		return Set{}, false, err
	}
	slog.Info("families built", "families", len(s.Families), "jobs", len(jobs), "calls", s.Calls)
	return s, true, nil
}

// Build groups jobs into families and picks each family's skills.
func (b *Builder) Build(ctx context.Context, jobs []search.Job) Set {
	now := b.now()
	var all []search.Job
	for _, j := range jobs {
		if j.Lifecycle != "closed" && now.Sub(posted(j)) < Window*24*time.Hour {
			all = append(all, j)
		}
	}
	// The radar's sectors first (jobclass fields, from the title), then
	// clusters inside each: measured on the live archive (2026-12-03),
	// clustering the whole market at once made families by company
	// boilerplate ("AI" held a fleet trainer). Non-tech and unplaced titles
	// (and other engineering: mechanical, civil) are not families here.
	byField := map[string][]search.Job{}
	var tech []search.Job
	for _, j := range all {
		if f := fieldOf(j); techFields[f] {
			byField[f] = append(byField[f], j)
			tech = append(tech, j)
		}
	}
	fields := make([]string, 0, len(byField))
	for f := range byField {
		fields = append(fields, f)
	}
	sort.Strings(fields)
	// Two clusters can carry one name (backend work in two fields); a
	// family is the name, so they merge.
	byName := map[string][]search.Job{}
	var order []string
	for _, fl := range fields {
		js := byField[fl]
		k := min(max(len(js)/PerFamily, 1), K)
		for _, g := range Cluster(js, k) {
			n := Name(g, tech)
			if _, ok := byName[n]; !ok {
				order = append(order, n)
			}
			byName[n] = append(byName[n], g...)
		}
	}
	order = mergeCatchAll(byName, order)
	base := baseRates(all)
	set := Set{Built: now.UTC(), Families: []Family{}}
	for _, n := range order {
		g := byName[n]
		if len(g) < MinJobs {
			continue
		}
		t, week := trend(g, now)
		f := Family{ID: slug(n), Name: n, Jobs: len(g), Week: week, Trend: t}
		for _, j := range g {
			f.EventIDs = append(f.EventIDs, j.EventID)
		}
		sort.Strings(f.EventIDs)
		set.Families = append(set.Families, f)
	}
	sort.SliceStable(set.Families, func(a, c int) bool { return set.Families[a].Jobs > set.Families[c].Jobs })
	if len(set.Families) > K {
		set.Families = set.Families[:K]
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	gate := make(chan struct{}, parallel)
	for i := range set.Families {
		wg.Add(1)
		go func(f *Family) {
			defer wg.Done()
			gate <- struct{}{}
			defer func() { <-gate }()
			called := b.skills(ctx, f, byName[f.Name], base, now)
			if called {
				mu.Lock()
				set.Calls++
				mu.Unlock()
			}
		}(&set.Families[i])
	}
	wg.Wait()
	return set
}

// skills fills Must and Rising: the model's picks where it answered and
// they check out against the ads' counts, the counts alone otherwise.
// called reports a model call made (counted against the cap).
func (b *Builder) skills(ctx context.Context, f *Family, g []search.Job, base map[string]float64, now time.Time) (called bool) {
	cs, week, prev := skillCounts(g, base, now)
	jobsOf := map[string]int{}
	for _, c := range cs {
		jobsOf[strings.ToLower(c.skill)] = c.jobs
	}
	name := map[string]string{}
	for _, c := range cs {
		name[strings.ToLower(c.skill)] = c.skill
	}
	local := func() {
		f.Must = f.Must[:0]
		for _, c := range cs { // cs is in lift order: what this family asks for more than the market does
			if len(f.Must) == MaxMust {
				break
			}
			if c.jobs >= 2 {
				f.Must = append(f.Must, Skill{c.skill, c.jobs})
			}
		}
		f.Rising = risingLocal(cs, week, prev)
	}
	local()
	if b.Model == nil || b.Budget == nil || b.Cost == nil || len(cs) < MinMust {
		return false
	}
	ask := Ask{Family: f.Name}
	for i, j := range g {
		if i == maxTitles {
			break
		}
		ask.Titles = append(ask.Titles, j.Title)
	}
	for i, c := range cs {
		if i == maxAskSkills {
			break
		}
		ask.Skills = append(ask.Skills, AskSkill{c.skill, c.jobs, c.week, c.prev})
	}
	ask.Quotes = quotes(g)
	picks, ok, called := b.ask(ctx, ask)
	if !ok {
		return called
	}
	var must []Skill
	seen := map[string]bool{}
	for _, m := range picks.Must {
		k := strings.ToLower(strings.TrimSpace(m))
		if n, ok := jobsOf[k]; ok && !seen[k] && len(must) < MaxMust {
			seen[k] = true
			must = append(must, Skill{name[k], n})
		}
	}
	// Too few checked picks: the counts carry the family rather than a
	// short list the model was unsure of.
	if len(must) < MinMust {
		return called
	}
	rank := map[string]int{}
	for i, c := range cs {
		rank[c.skill] = i
	}
	sort.SliceStable(must, func(a, c int) bool { return rank[must[a].Skill] < rank[must[c].Skill] })
	rising := []string{}
	for _, r := range picks.Rising {
		k := strings.ToLower(strings.TrimSpace(r))
		if n, ok := name[k]; ok && len(rising) < Rising && isRising(cs, week, prev, n) && !contains(rising, n) {
			rising = append(rising, n)
		}
	}
	f.Must, f.Rising, f.Model = must, rising, true
	return called
}

func contains(xs []string, x string) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}

// ask calls the model inside the daily cap and the monthly ceiling shared
// with mail and tailor.
func (b *Builder) ask(ctx context.Context, a Ask) (p Picks, ok, called bool) {
	model := b.Model.Name()
	worst, priced := b.Cost(model, worstTokens(a), b.MaxOutput)
	if !priced {
		slog.Warn("families model unpriced", "model", model)
		return p, false, false
	}
	now := b.now().UTC()
	month := "gemini_month_" + now.Format("2006-01")
	id := fmt.Sprintf("families_%d", now.UnixNano())
	got, err := b.Budget.Reserve(ctx, "families_"+now.Format(time.DateOnly), MaxCalls, month, worst, b.Ceiling, id+"_"+a.Family)
	if err != nil || got != "ok" {
		slog.Warn("families budget", "got", got, "err", err)
		return p, false, false
	}
	p, use, err := b.Model.Pick(ctx, a)
	actual := worst
	if use.In > 0 || use.Out > 0 {
		actual, _ = b.Cost(model, use.In, use.Out)
	}
	if err := b.Budget.Settle(ctx, month, id+"_"+a.Family, actual); err != nil {
		slog.Warn("families budget settle", "err", err)
	}
	if err != nil {
		slog.Warn("families model failed", "err", err)
		return p, false, true
	}
	return p, true, true
}

// quotes are the family's essential requirement sentences, as the ads
// state them, without duplicates.
func quotes(g []search.Job) []string {
	seen := map[string]bool{}
	var out []string
	for _, j := range g {
		for _, s := range j.Stated {
			q := strings.Join(strings.Fields(s.Quote), " ")
			if !s.Essential || q == "" {
				continue
			}
			if r := []rune(q); len(r) > maxQuote {
				q = string(r[:maxQuote])
			}
			k := strings.ToLower(q)
			if seen[k] {
				continue
			}
			seen[k] = true
			out = append(out, q)
			if len(out) == maxQuotes {
				return out
			}
		}
	}
	return out
}
