// Package search scores recent job Events against a query or the owner's
// profile and says, for each job, whether it reached the owner, fell below
// the bar, or was removed by a hard rule. The job vectors come from an
// archive the api writes from events.embedded, because the matchers drop
// filtered jobs without a record.
package search

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"github.com/esharif20/wavelength/services/api/internal/vec"
	"io"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"cloud.google.com/go/storage"
	"google.golang.org/api/iterator"

	"github.com/esharif20/wavelength/services/api/internal/blob"
	"github.com/esharif20/wavelength/services/api/internal/verdict"
)

// Job is one archived job Event: what search, activity and market need.
type Job struct {
	EventID     string            `json:"event_id"`
	Title       string            `json:"title"`
	URL         string            `json:"url"`
	Company     Company           `json:"company"`
	PublishedAt string            `json:"published_at"`
	ArrivedAt   time.Time         `json:"arrived_at"`
	Lifecycle   string            `json:"lifecycle"`
	Attrs       map[string]string `json:"attrs,omitempty"`
	Skills      []string          `json:"skills,omitempty"`
	Vector      []float64         `json:"vector,omitempty"`
	// Stated are the ad's stated requirements (JR-60), small enough for
	// the day packs.
	Stated []verdict.Stated `json:"stated,omitempty"`
	// FullText is the uncut ad. Put writes it to its own object
	// (fullTextName) and never into the job object or a pack, so the
	// in-memory archive stays the size it was.
	FullText string `json:"-"`
}

type Company struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Lister lists object names under a prefix. blob.Store has no listing, and
// only the archive needs it.
type Lister interface {
	List(ctx context.Context, prefix string) ([]string, error)
}

// GCSLister lists a bucket prefix.
type GCSLister struct{ Bucket *storage.BucketHandle }

func (g GCSLister) List(ctx context.Context, prefix string) ([]string, error) {
	var out []string
	q := &storage.Query{Prefix: prefix, Projection: storage.ProjectionNoACL}
	// Names only: a listing of today's ~20k objects is mostly metadata.
	if err := q.SetAttrSelection([]string{"Name"}); err != nil {
		return nil, err
	}
	it := g.Bucket.Objects(ctx, q)
	for {
		a, err := it.Next()
		if errors.Is(err, iterator.Done) {
			return out, nil
		}
		if err != nil {
			return nil, err
		}
		out = append(out, a.Name)
	}
}

// MemLister lists a blob.Mem (tests and local runs without GCS listing).
type MemLister struct{ Mem *blob.Mem }

func (m MemLister) List(_ context.Context, prefix string) ([]string, error) {
	return m.Mem.Keys(prefix), nil
}

const archivePrefix = "jobs/vectors/"

// fullTextName is where Put keeps a job's uncut ad text, by event id so a
// reader needs no arrival day.
func fullTextName(eventID string) string { return "jobs/text/" + eventID + ".txt.gz" }

// Single objects are fetched 16 at a time; a day with many uncached
// objects is read from its pack instead (pack.go).
const fetchParallel = 16

// Archive stores one small object per job Event under
// jobs/vectors/YYYY-MM-DD/{event_id}[.closed].json.gz, dated by arrival. GCS objects
// are immutable and the api scales to zero, so there is no buffering: each
// push writes its own object before it is acked, and a redelivery
// overwrites the same name.
type Archive struct {
	Blob   blob.Store
	Lister Lister
	Now    func() time.Time

	mu    sync.Mutex
	cache map[string]Job // by object name; objects are rewritten only by redelivery of the same Event
	// sealedDays holds the names of days whose pack is sealed: those days
	// never change, so they are not listed again.
	sealedDays map[string][]string

	// today caches today's listing for TodayTTL: after a backfill today holds
	// ~20k objects and listing them took 3 s on every /activity, /market and
	// /search. listMu makes concurrent callers share one listing. Put adds
	// its own names, so a job archived here shows at once.
	listMu    sync.Mutex
	todayDay  string
	todayAt   time.Time
	todayList []string

	// Recent is shared: the owner's page loads fire /inbox, /search,
	// /market, /market/next and /activity together, and twelve concurrent
	// scans OOM-killed the api (2026-12-03 13:34:51). Callers asking for the
	// same window wait for one scan (flights), scans run one at a time
	// (scanMu) so only one is ever building, and a result younger than
	// RecentTTL is reused until a Put changes the archive (gen).
	scanMu  sync.Mutex
	flights map[int]*flight
	recent  map[int]recentResult
	gen     uint64
	means   map[int]meanResult
}

type meanResult struct {
	gen  uint64
	mean []float64
}

// RecentTTL is how long a Recent result is reused.
const RecentTTL = 15 * time.Second

type flight struct {
	done chan struct{}
	jobs []Job
	err  error
}

type recentResult struct {
	at   time.Time
	gen  uint64
	jobs []Job
}

// TodayTTL is how long a listing of today's objects is reused. Only this
// api writes the archive (via Put), so the listing mainly catches objects
// another instance wrote.
const TodayTTL = time.Minute

// objectName is the archive key for j. A closed Event gets its own name:
// it carries no useful vector, and on the day a job opens and closes it
// must not overwrite the open job's object.
func objectName(j Job) string {
	name := j.EventID
	if j.Lifecycle == "closed" {
		name += ".closed"
	}
	return archivePrefix + j.ArrivedAt.UTC().Format("2006-01-02") + "/" + name + ".json.gz"
}

// Put writes j under its arrival day.
func (a *Archive) Put(ctx context.Context, j Job) error {
	if j.ArrivedAt.IsZero() {
		j.ArrivedAt = a.Now().UTC()
	}
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if err := json.NewEncoder(zw).Encode(j); err != nil {
		return err
	}
	if err := zw.Close(); err != nil {
		return err
	}
	if j.FullText != "" {
		if err := a.Blob.Put(ctx, fullTextName(j.EventID), gz([]byte(j.FullText))); err != nil {
			return err
		}
	}
	name := objectName(j)
	if err := a.Blob.Put(ctx, name, buf.Bytes()); err != nil {
		return err
	}
	a.mu.Lock()
	if a.todayDay == j.ArrivedAt.UTC().Format("2006-01-02") && !slices.Contains(a.todayList, name) {
		a.todayList = append(a.todayList, name)
	}
	a.gen++ // a reused Recent result no longer holds every job
	a.mu.Unlock()
	return nil
}

func gz(b []byte) []byte {
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	_, _ = zw.Write(b)
	_ = zw.Close()
	return buf.Bytes()
}

// FullText returns a job's uncut ad text, "" when ingest sent none (jobs
// archived before JR-60).
func (a *Archive) FullText(ctx context.Context, eventID string) (string, error) {
	b, _, err := a.Blob.Get(ctx, fullTextName(eventID))
	if errors.Is(err, blob.ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	zr, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return "", err
	}
	raw, err := io.ReadAll(zr)
	return string(raw), err
}

// listToday returns today's object names, reusing a listing younger than
// TodayTTL.
func (a *Archive) listToday(ctx context.Context, day string) ([]string, error) {
	a.listMu.Lock()
	defer a.listMu.Unlock()
	now := a.Now()
	a.mu.Lock()
	if a.todayDay == day && now.Sub(a.todayAt) < TodayTTL {
		out := slices.Clone(a.todayList)
		a.mu.Unlock()
		return out, nil
	}
	a.mu.Unlock()
	names, err := a.Lister.List(ctx, archivePrefix+day+"/")
	if err != nil {
		return nil, err
	}
	a.mu.Lock()
	a.todayDay, a.todayAt, a.todayList = day, now, slices.Clone(names)
	a.mu.Unlock()
	return names, nil
}

// Recent returns the latest state of every job that arrived in the last
// days days (today counts as one), newest arrival first. A job archived
// again later (edited or closed) is returned once, as its latest object.
func (a *Archive) Recent(ctx context.Context, days int) ([]Job, error) {
	if days < 1 {
		days = 1
	}
	a.mu.Lock()
	if r, ok := a.recent[days]; ok && r.gen == a.gen && a.Now().Sub(r.at) < RecentTTL {
		a.mu.Unlock()
		return slices.Clone(r.jobs), nil
	}
	if f, ok := a.flights[days]; ok {
		a.mu.Unlock()
		select {
		case <-f.done:
			return slices.Clone(f.jobs), f.err
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	f := &flight{done: make(chan struct{})}
	if a.flights == nil {
		a.flights = map[int]*flight{}
	}
	a.flights[days] = f
	gen, at := a.gen, a.Now()
	a.mu.Unlock()

	// The scan serves every waiter, so one caller giving up must not
	// cancel it.
	a.scanMu.Lock()
	f.jobs, f.err = a.scan(context.WithoutCancel(ctx), days)
	a.scanMu.Unlock()

	a.mu.Lock()
	delete(a.flights, days)
	if f.err == nil {
		if a.recent == nil {
			a.recent = map[int]recentResult{}
		}
		a.recent[days] = recentResult{at: at, gen: gen, jobs: f.jobs}
	}
	a.mu.Unlock()
	close(f.done)
	return slices.Clone(f.jobs), f.err
}

// scan is one uncached Recent.
func (a *Archive) scan(ctx context.Context, days int) ([]Job, error) {
	if days < 1 {
		days = 1
	}
	today := a.Now().UTC()
	var names []string
	for d := 0; d < days; d++ {
		ns, err := a.dayNames(ctx, today.AddDate(0, 0, -d).Format("2006-01-02"), d == 0)
		if err != nil {
			return nil, err
		}
		names = append(names, ns...)
	}
	byName, err := a.fetchNamed(ctx, names)
	if err != nil {
		return nil, err
	}
	jobs := make([]Job, 0, len(byName))
	for _, n := range names {
		if j, ok := byName[n]; ok {
			jobs = append(jobs, j)
		}
	}
	latest := map[string]Job{}
	for _, j := range jobs {
		prev, ok := latest[j.EventID]
		// On a tie the closing is the later state: a job closes after it opens.
		newer := !ok || j.ArrivedAt.After(prev.ArrivedAt) ||
			j.ArrivedAt.Equal(prev.ArrivedAt) && j.Lifecycle == "closed" && prev.Lifecycle != "closed"
		if newer {
			// A closed Event carries no useful vector (its text is the
			// title); keep the open job's vector and record the closing.
			if ok && j.Lifecycle == "closed" && len(j.Vector) == 0 {
				j.Vector = prev.Vector
			}
			latest[j.EventID] = j
		} else if j.Lifecycle != "closed" && len(prev.Vector) == 0 {
			prev.Vector = j.Vector
			latest[j.EventID] = prev
		}
	}
	out := make([]Job, 0, len(latest))
	for _, j := range latest {
		out = append(out, j)
	}
	sort.Slice(out, func(i, k int) bool {
		if !out[i].ArrivedAt.Equal(out[k].ArrivedAt) {
			return out[i].ArrivedAt.After(out[k].ArrivedAt)
		}
		return out[i].EventID < out[k].EventID
	})
	return out, nil
}

// dayNames returns the object names of one arrival day. A sealed pack
// answers for its day without listing, once per process. Today is listed;
// its pack is read only when enough of the listing is uncached to make
// one large GET cheaper than many small ones.
func (a *Archive) dayNames(ctx context.Context, day string, today bool) ([]string, error) {
	a.mu.Lock()
	names, ok := a.sealedDays[day]
	a.mu.Unlock()
	if ok {
		return names, nil
	}
	packRead := false
	if !today {
		p, err := a.loadPack(ctx, day)
		if err != nil {
			return nil, err
		}
		packRead = true
		if p != nil && p.Sealed {
			a.mu.Lock()
			if a.sealedDays == nil {
				a.sealedDays = map[string][]string{}
			}
			a.sealedDays[day] = p.Names
			a.mu.Unlock()
			return p.Names, nil
		}
	}
	var err error
	if today {
		names, err = a.listToday(ctx, day)
	} else {
		names, err = a.Lister.List(ctx, archivePrefix+day+"/")
	}
	if err != nil {
		return nil, err
	}
	if !packRead && a.uncached(names) > packWorth {
		if _, err := a.loadPack(ctx, day); err != nil {
			return nil, err
		}
	}
	return names, nil
}

func (a *Archive) uncached(names []string) int {
	a.mu.Lock()
	defer a.mu.Unlock()
	n := 0
	for _, name := range names {
		if _, ok := a.cache[name]; !ok {
			n++
		}
	}
	return n
}

// fetchNamed returns the archived job of each name, from the cache or
// fetched fetchParallel at a time. A name deleted since it was listed is
// left out.
func (a *Archive) fetchNamed(ctx context.Context, names []string) (map[string]Job, error) {
	return a.fetch(ctx, names, true)
}

// fetch is fetchNamed; fill says whether misses are added to the cache
// (Pack streams a whole day through and must not keep it).
func (a *Archive) fetch(ctx context.Context, names []string, fill bool) (map[string]Job, error) {
	out := make(map[string]Job, len(names))
	var mu sync.Mutex
	errs := make(chan error, 1)
	sem := make(chan struct{}, fetchParallel)
	var wg sync.WaitGroup
	for _, n := range names {
		if !strings.HasSuffix(n, ".json.gz") || strings.HasSuffix(n, ".pack.json.gz") {
			continue
		}
		a.mu.Lock()
		j, hit := a.cache[n]
		a.mu.Unlock()
		if hit {
			mu.Lock()
			out[n] = j
			mu.Unlock()
			continue
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(n string) {
			defer wg.Done()
			defer func() { <-sem }()
			j, err := a.get(ctx, n)
			if errors.Is(err, blob.ErrNotFound) {
				return
			}
			if err != nil {
				select {
				case errs <- err:
				default:
				}
				return
			}
			if fill {
				a.mu.Lock()
				if a.cache == nil {
					a.cache = map[string]Job{}
				}
				a.cache[n] = j
				a.mu.Unlock()
			}
			mu.Lock()
			out[n] = j
			mu.Unlock()
		}(n)
	}
	wg.Wait()
	select {
	case err := <-errs:
		return nil, err
	default:
	}
	return out, nil
}

func (a *Archive) get(ctx context.Context, name string) (Job, error) {
	b, _, err := a.Blob.Get(ctx, name)
	if err != nil {
		return Job{}, err
	}
	zr, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return Job{}, err
	}
	raw, err := io.ReadAll(zr)
	if err != nil {
		return Job{}, err
	}
	var j Job
	err = json.Unmarshal(raw, &j)
	return j, err
}

// Version moves whenever the archive changes (a Put); answers computed
// from it can be cached against it. The api is the only writer.
func (a *Archive) Version() uint64 {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.gen
}

// Mean is the mean vector of the open, non-junk jobs that arrived in the
// last days days: the centre the relevance gate (core.Gate) measures from.
// It reuses Recent's shared scan and is kept until a Put.
func (a *Archive) Mean(ctx context.Context, days int) ([]float64, error) {
	a.mu.Lock()
	gen := a.gen
	if m, ok := a.means[days]; ok && m.gen == gen {
		a.mu.Unlock()
		return m.mean, nil
	}
	a.mu.Unlock()
	jobs, err := a.Recent(ctx, days)
	if err != nil {
		return nil, err
	}
	var mean []float64
	n := 0
	for _, j := range jobs {
		if j.Lifecycle == "closed" || len(j.Vector) != vec.Dim || JunkTitle(j.Title) {
			continue
		}
		if mean == nil {
			mean = make([]float64, vec.Dim)
		}
		for i, x := range j.Vector {
			mean[i] += x
		}
		n++
	}
	for i := range mean {
		mean[i] /= float64(n)
	}
	a.mu.Lock()
	if a.means == nil {
		a.means = map[int]meanResult{}
	}
	a.means[days] = meanResult{gen: gen, mean: mean}
	a.mu.Unlock()
	return mean, nil
}
