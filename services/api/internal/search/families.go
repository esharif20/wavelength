package search

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/gob"
	"errors"
	"io"
	"math"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/blob"
)

// Role families (search v4 Part 2). The embedded titles (titlevec.go) are
// clustered once a day into families of titles that mean the same job,
// each named by the title phrase most of its jobs use. Families carry
// their daily size, so a role new to the archive, or growing fast, is
// shown under the search box with no list to update. Each day's
// clustering starts from the day before's families, so a family keeps
// its id; titles far from every family seed new ones.

const familiesName = "jobs/titles/families.gob.gz"

const (
	// familyTitles is about how many distinct titles a family holds: 18k
	// titles make some 360 families. At 100 a title, AI engineers and
	// software engineers shared one family (live, 2026-12-05).
	familyTitles = 50
	// familyRounds is how many k-means rounds a day runs.
	familyRounds = 8
	// freshFamilies is how many new families a day may seed, from the
	// titles farthest from every family.
	freshFamilies = 10
	// freshCos is how far, as a cosine to its family, a title must be
	// to seed a new one.
	freshCos = 0.75
	// historyDays is how many daily sizes a family keeps.
	historyDays = 8
	// emergingDays is how long a new family is shown as new;
	// emergingGrowth how much a family must grow in a week, and by at
	// least emergingMin jobs, to be shown as growing.
	emergingDays   = 7
	emergingGrowth = 1.5
	emergingMin    = 5
)

// Family is one role family.
type Family struct {
	ID   int
	Name string
	// Top are its most common title phrases, Name first.
	Top []string
	// Sizes are its open jobs per day, oldest first, today last.
	Sizes    []int
	FirstDay string
	Centroid []float32
}

// Size is the family's open jobs today.
func (f Family) Size() int {
	if len(f.Sizes) == 0 {
		return 0
	}
	return f.Sizes[len(f.Sizes)-1]
}

// familyFile is the gob in familiesName.
type familyFile struct {
	Day      string
	NextID   int
	Families []Family
}

// ReadFamilies is the last day's role families, nil when none were made.
func (a *Archive) ReadFamilies(ctx context.Context) (*familyFile, error) {
	b, _, err := a.Blob.Get(ctx, familiesName)
	if errors.Is(err, blob.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	zr, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	raw, err := io.ReadAll(zr)
	if err != nil {
		return nil, err
	}
	var f familyFile
	if err := gob.NewDecoder(bytes.NewReader(raw)).Decode(&f); err != nil {
		return nil, err
	}
	return &f, nil
}

// WriteFamilies clusters the recent jobs' titles into role families, once
// a day (ran is false when today's are written already or no title has a
// vector).
func (a *Archive) WriteFamilies(ctx context.Context, now time.Time) (n int, ran bool, err error) {
	day := now.UTC().Format("2006-01-02")
	prev, err := a.ReadFamilies(ctx)
	if err != nil {
		return 0, false, err
	}
	if prev != nil && prev.Day == day {
		return len(prev.Families), false, nil
	}
	tv, err := a.ReadTitleVectors(ctx)
	if err != nil || len(tv) == 0 {
		return 0, false, err
	}
	jobs, err := a.Recent(ctx, RecentDays)
	if err != nil {
		return 0, false, err
	}
	f := makeFamilies(jobs, tv, prev, day)
	var buf bytes.Buffer
	if err := gob.NewEncoder(&buf).Encode(f); err != nil {
		return 0, false, err
	}
	if err := a.Blob.Put(ctx, familiesName, gz(buf.Bytes())); err != nil {
		return 0, false, err
	}
	return len(f.Families), true, nil
}

// makeFamilies is the day's families: k-means over the distinct titles
// (each weighted by its open jobs), started from prev's centroids.
func makeFamilies(jobs []Job, tv map[string][]float32, prev *familyFile, day string) *familyFile {
	type title struct {
		key   string
		v     []float32
		jobs  int
		cores []string // each job's titleCore
	}
	byKey := map[string]*title{}
	var ts []*title
	for _, j := range jobs {
		if j.Lifecycle == "closed" {
			continue
		}
		k := titleKey(j.Title)
		v := tv[k]
		if v == nil {
			continue
		}
		t := byKey[k]
		if t == nil {
			t = &title{key: k, v: v}
			byKey[k] = t
			ts = append(ts, t)
		}
		t.jobs++
		if c := titleCore(j.Title); c != "" {
			t.cores = append(t.cores, c)
		}
	}
	sort.Slice(ts, func(i, k int) bool { return ts[i].key < ts[k].key })
	out := &familyFile{Day: day}
	if len(ts) == 0 {
		return out
	}
	// Centroids: yesterday's, or every len/k-th title on the first day.
	var cents [][]float32
	var fams []Family
	if prev != nil {
		out.NextID = prev.NextID
		for _, f := range prev.Families {
			cents = append(cents, f.Centroid)
			fams = append(fams, f)
		}
	} else {
		k := max(1, len(ts)/familyTitles)
		for i := 0; i < k; i++ {
			cents = append(cents, slices.Clone(ts[i*len(ts)/k].v))
			fams = append(fams, Family{ID: out.NextID})
			out.NextID++
		}
	}
	assign := make([]int, len(ts))
	best := make([]float64, len(ts))
	nearest := func() {
		for i, t := range ts {
			assign[i], best[i] = -1, -2
			for c, cv := range cents {
				if s := dot32(t.v, cv); s > best[i] {
					assign[i], best[i] = c, s
				}
			}
		}
	}
	// Titles far from every family seed new ones, farthest first.
	nearest()
	if prev != nil {
		order := make([]int, len(ts))
		for i := range order {
			order[i] = i
		}
		sort.Slice(order, func(x, y int) bool { return best[order[x]] < best[order[y]] })
		added := 0
		for _, i := range order {
			if added == freshFamilies || best[i] >= freshCos {
				break
			}
			// Not next to a seed taken this round.
			if slices.ContainsFunc(cents[len(cents)-added:], func(c []float32) bool { return dot32(c, ts[i].v) >= freshCos }) {
				continue
			}
			cents = append(cents, slices.Clone(ts[i].v))
			fams = append(fams, Family{ID: out.NextID, FirstDay: day})
			out.NextID++
			added++
		}
	}
	for round := 0; round < familyRounds; round++ {
		nearest()
		sums := make([][]float64, len(cents))
		for i, t := range ts {
			c := assign[i]
			if sums[c] == nil {
				sums[c] = make([]float64, len(t.v))
			}
			for x, y := range t.v {
				sums[c][x] += float64(y) * float64(t.jobs)
			}
		}
		for c, s := range sums {
			if s != nil {
				cents[c] = unit32(s)
			}
		}
	}
	nearest()
	// Each family's size and name; empty families are dropped.
	members := make([][]*title, len(cents))
	for i, t := range ts {
		members[assign[i]] = append(members[assign[i]], t)
	}
	for c, ms := range members {
		f := fams[c]
		size := 0
		var cores []string
		for _, t := range ms {
			size += t.jobs
			cores = append(cores, t.cores...)
		}
		// A family seeded today that drew almost no jobs was one odd title
		// ("Seattle"), not a role.
		if size == 0 || (f.FirstDay == day && size < emergingMin) {
			continue
		}
		f.Top = commonest(cores, 5)
		if len(f.Top) > 0 {
			f.Name = f.Top[0]
		}
		f.Sizes = append(slices.Clone(f.Sizes), size)
		if len(f.Sizes) > historyDays {
			f.Sizes = f.Sizes[len(f.Sizes)-historyDays:]
		}
		f.Centroid = cents[c]
		out.Families = append(out.Families, f)
	}
	return out
}

// titleCore is a title's role: the part before a comma, bracket, colon
// or spaced dash, as words, with level and place words left out. "Senior
// AI Engineer, Agents (London)" is "ai engineer".
func titleCore(title string) string {
	cut := len(title)
	for _, sep := range []string{",", "(", "[", "|", ":", " - ", " – ", " — "} {
		if i := strings.Index(title, sep); i > 0 && i < cut {
			cut = i
		}
	}
	var out []string
	for _, w := range words(title[:cut]) {
		if levelWord(stem(w)) || stopWord[w] {
			continue
		}
		out = append(out, w)
	}
	return strings.Join(out, " ")
}

// commonest are the n most frequent of xs, most frequent first.
func commonest(xs []string, n int) []string {
	count := map[string]int{}
	for _, x := range xs {
		count[x]++
	}
	keys := make([]string, 0, len(count))
	for k := range count {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, k int) bool {
		if count[keys[i]] != count[keys[k]] {
			return count[keys[i]] > count[keys[k]]
		}
		return keys[i] < keys[k]
	})
	return keys[:min(n, len(keys))]
}

// stopWord are title words no family is named by.
var stopWord = map[string]bool{"and": true, "of": true, "the": true, "for": true, "in": true, "at": true, "to": true, "with": true, "a": true, "an": true, "or": true, "on": true, "uk": true, "london": true, "remote": true, "hybrid": true, "m": true, "f": true, "d": true, "x": true}

// Emerging reports whether f is new (seeded within emergingDays of day)
// or grew by emergingGrowth, and emergingMin jobs, over the sizes it
// keeps (about a week). The first day's families have no FirstDay: all of
// them are new then, so none is shown as new.
func (f Family) Emerging(day string) bool {
	if f.Size() < emergingMin {
		return false
	}
	if first, err := time.Parse("2006-01-02", f.FirstDay); err == nil {
		if t, err := time.Parse("2006-01-02", day); err == nil && t.Sub(first) < emergingDays*24*time.Hour {
			return true
		}
	}
	if len(f.Sizes) < 2 {
		return false
	}
	old := f.Sizes[0]
	return float64(f.Size()) >= emergingGrowth*float64(old) && f.Size()-old >= emergingMin
}

func dot32(a, b []float32) float64 {
	s := 0.0
	for i := range a {
		s += float64(a[i]) * float64(b[i])
	}
	return s
}

func unit32(s []float64) []float32 {
	n := 0.0
	for _, x := range s {
		n += x * x
	}
	n = math.Sqrt(n)
	out := make([]float32, len(s))
	if n == 0 {
		return out
	}
	for i, x := range s {
		out[i] = float32(x / n)
	}
	return out
}

// roleFamilies is the api's copy of the families file, reloaded in the
// background like the title vectors.
type roleFamilies struct {
	mu      sync.Mutex
	f       *familyFile
	at      time.Time
	loading bool
}

func (r *roleFamilies) refresh(a *Archive, now time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.loading || a == nil || a.Blob == nil || (r.f != nil && now.Sub(r.at) < titleReload) {
		return
	}
	r.loading = true
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		f, err := a.ReadFamilies(ctx)
		r.mu.Lock()
		defer r.mu.Unlock()
		r.loading = false
		if err != nil || f == nil {
			return
		}
		r.f, r.at = f, now
	}()
}

// ready reports whether families are loaded.
func (r *roleFamilies) ready() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.f != nil && len(r.f.Families) > 0
}

// nearest is the family whose centroid is closest to v (a unit vector),
// and the cosine; ok false when there are none.
func (r *roleFamilies) nearest(v []float64) (f Family, cos float64, ok bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.f == nil || len(v) == 0 {
		return Family{}, 0, false
	}
	cos = -2
	for _, x := range r.f.Families {
		if len(x.Centroid) != len(v) {
			continue
		}
		s := 0.0
		for i, y := range x.Centroid {
			s += float64(y) * v[i]
		}
		if s > cos {
			f, cos, ok = x, s, true
		}
	}
	return f, cos, ok
}

// emerging are today's new or fast-growing families, largest first.
func (r *roleFamilies) emerging() []Family {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.f == nil {
		return nil
	}
	var out []Family
	for _, f := range r.f.Families {
		if f.Emerging(r.f.Day) {
			out = append(out, f)
		}
	}
	sort.Slice(out, func(i, k int) bool { return out[i].Size() > out[k].Size() })
	return out
}
