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
	// Location is where the ad says the job is (nil when unknown); search
	// matches place words against it. Country stays in Attrs.
	Location *Location `json:"location,omitempty"`
	// Pay is the ad's stated pay, nil when it states none (JR-59: sort and
	// a "pay not stated" label only; never estimated).
	Pay *Pay `json:"pay,omitempty"`
	// PayEstimate is ingest's estimate for a job that states no pay. It
	// stays apart from Pay so nothing that reads stated pay (the verdict,
	// salary sort, inbox fills) takes it for stated; only a Result shows it.
	PayEstimate *Pay `json:"pay_estimate,omitempty"`
	// EmbedMs is the pipeline's first hop for this job: ingest published it
	// to the embedder's stamp (trace.embedded_at), nil when either is
	// missing. The Live dock's pipeline shows it for every job that arrives,
	// not only the few the owner is delivered.
	EmbedMs *int `json:"embed_ms,omitempty"`
	// FullText is the uncut ad. Put writes it to its own object
	// (fullTextName) and never into the job object or a pack, so the
	// in-memory archive stays the size it was.
	FullText string `json:"-"`
}

// Location is a posting's place as ingest parsed it.
type Location struct {
	City string `json:"city,omitempty"`
	Raw  string `json:"raw,omitempty"`
}

// Pay is a stated pay range. Period is year|month|day|hour, "" when the
// source does not say.
type Pay struct {
	Min      *float64 `json:"min,omitempty"`
	Max      *float64 `json:"max,omitempty"`
	Currency string   `json:"currency,omitempty"`
	Period   string   `json:"period,omitempty"`
	// Layer, Source and N say where the figure comes from (ingest
	// jobs.Salary): stated_structured, stated_text or estimated; for an
	// estimate, its method ("knn", "ashe") and how many postings it rests
	// on. The web's PayLabel marks an estimate "est." from these.
	Layer      string `json:"layer,omitempty"`
	Source     string `json:"source,omitempty"`
	N          int    `json:"n,omitempty"`
	Confidence string `json:"confidence,omitempty"`
	Variable   bool   `json:"variable,omitempty"`
}

type Company struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// UnmarshalJSON collapses the name's whitespace: every Workable feed job
// archived before ingest trimmed its fields (e2e F9) carries a name padded
// with newlines, and archived jobs are only rewritten when republished.
func (c *Company) UnmarshalJSON(b []byte) error {
	type plain Company // no methods: avoids recursion
	var q plain
	if err := json.Unmarshal(b, &q); err != nil {
		return err
	}
	q.Name = strings.Join(strings.Fields(q.Name), " ")
	*c = Company(q)
	return nil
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

// lifecycleRefreshed is core.LifecycleRefreshed (search cannot import core).
const lifecycleRefreshed = "refreshed"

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
	// RecentTTL is reused. A Put no longer throws it away: the job is queued
	// on the result (pending) and merged in on the next read, so a sweep
	// arriving job by job does not force a rescan per search (JR-66).
	scanMu  sync.Mutex
	flights map[int]*flight
	recent  map[int]recentResult
	gen     uint64
	means   map[int]meanResult

	// snap is the packer's snapshot (snapshot.go), loaded once per process
	// and dropped when a real scan of its window lands.
	snapMu    sync.Mutex
	snapTried bool
	snap      *snapshotState

	// est is the pay estimates file (estimates.go), by event id.
	estMu     sync.Mutex
	est       map[string]*Pay
	estGen    int64
	estAt     time.Time
	estFileAt time.Time
	estLoaded bool

	// urls indexes open jobs by NormURL (LiveByURL); nil until first used.
	urls         map[string]*urlEntry
	urlsBuilding bool
}

type meanResult struct {
	gen  uint64
	mean []float64
}

// RecentTTL is how long a Recent result is reused. Puts are merged into
// it, so the TTL is only a backstop for objects another writer (an old
// revision during a deploy) archived; a new UTC day always rescans.
const RecentTTL = 10 * time.Minute

// maxPending bounds the jobs queued on a result between reads; a bigger
// burst (a backfill) drops the result and the next read rescans.
const maxPending = 5000

type flight struct {
	done    chan struct{}
	jobs    []Job
	err     error
	pending []Job // Puts that landed while the scan ran
}

type recentResult struct {
	at      time.Time
	day     string // UTC day of the scan: the window moves at midnight
	jobs    []Job
	pending []Job
	// fresh is a real scan; false is the snapshot's answer, served until
	// the background scan replaces it.
	fresh bool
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
	switch j.Lifecycle {
	case "closed":
		name += ".closed"
	case lifecycleRefreshed:
		// Its own name too, so a refresh never overwrites the opened
		// object of a job that arrived the same day.
		name += ".refreshed"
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
	j = withField(j) // stored as ingest tagged it; read with the vector's field
	a.mu.Lock()
	if a.todayDay == j.ArrivedAt.UTC().Format("2006-01-02") && !slices.Contains(a.todayList, name) {
		a.todayList = append(a.todayList, name)
	}
	a.gen++ // cached answers built on the archive (search results, Mean) move on
	if a.urls != nil {
		noteURL(a.urls, j)
	}
	day := a.Now().UTC().Format("2006-01-02")
	for days, r := range a.recent {
		if !inWindow(j, day, days) {
			continue
		}
		if len(r.pending) >= maxPending {
			delete(a.recent, days)
			continue
		}
		r.pending = append(r.pending, j)
		a.recent[days] = r
	}
	for days, f := range a.flights {
		if inWindow(j, day, days) {
			f.pending = append(f.pending, j)
		}
	}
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

// inWindow reports whether j arrived within the days-day window ending on
// day, as scan lists it.
func inWindow(j Job, day string, days int) bool {
	t, _ := time.Parse("2006-01-02", day)
	return j.ArrivedAt.UTC().Format("2006-01-02") >= t.AddDate(0, 0, -(max(days, 1)-1)).Format("2006-01-02")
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
	return a.recentJobs(ctx, days, false)
}

// recentJobs is Recent; fresh refuses the snapshot's answer and waits for
// a real scan (the URL index and the packer).
func (a *Archive) recentJobs(ctx context.Context, days int, fresh bool) ([]Job, error) {
	if days < 1 {
		days = 1
	}
	if !fresh {
		a.loadSnapshot(ctx)
	}
	a.mu.Lock()
	now := a.Now()
	if _, ok := a.recent[days]; !ok && !fresh && a.flights[days] == nil {
		if r, ok := a.fromSnapshot(days, now); ok {
			if a.recent == nil {
				a.recent = map[int]recentResult{}
			}
			a.recent[days] = r
		}
	}
	if r, ok := a.recent[days]; ok && r.day == now.UTC().Format("2006-01-02") && (r.fresh || !fresh) {
		if len(r.pending) > 0 {
			r.jobs, r.pending = mergeJobs(r.jobs, r.pending), nil
			a.recent[days] = r
		}
		out := slices.Clone(r.jobs)
		// Past RecentTTL the scan is refreshed in the background and this
		// caller gets the current one: Puts are already merged into it, and
		// re-listing today (33k objects on 2026-12-03) blocked whichever
		// request came first for seconds (e2e-live #6).
		// The snapshot's answer is refreshed at once: jobs archived since
		// it was written are only in a scan.
		if (!r.fresh || now.Sub(r.at) >= RecentTTL) && a.flights[days] == nil {
			f := a.newFlight(days)
			go a.fly(context.WithoutCancel(ctx), days, f, now)
		}
		a.mu.Unlock()
		return out, nil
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
	f := a.newFlight(days)
	a.mu.Unlock()
	a.fly(ctx, days, f, now)
	return slices.Clone(f.jobs), f.err
}

// Warm reports whether Recent(days) answers from memory now. When it does
// not, it starts the scan in the background, so the next caller is served.
func (a *Archive) Warm(ctx context.Context, days int) bool {
	a.mu.Lock()
	r, ok := a.recent[days]
	ok = ok && r.day == a.Now().UTC().Format("2006-01-02")
	busy := a.flights[days] != nil
	a.mu.Unlock()
	if !ok && !busy {
		go func() { _, _ = a.Recent(context.WithoutCancel(ctx), days) }()
	}
	return ok
}

// waitFlights waits for the scans running now (tests: a refresh past
// RecentTTL runs in the background).
func (a *Archive) waitFlights() {
	a.mu.Lock()
	fs := make([]*flight, 0, len(a.flights))
	for _, f := range a.flights {
		fs = append(fs, f)
	}
	a.mu.Unlock()
	for _, f := range fs {
		<-f.done
	}
}

// newFlight registers a scan of days for waiters to join; a.mu is held.
func (a *Archive) newFlight(days int) *flight {
	f := &flight{done: make(chan struct{})}
	if a.flights == nil {
		a.flights = map[int]*flight{}
	}
	a.flights[days] = f
	return f
}

// fly runs f's scan and stores it as the Recent result for days.
func (a *Archive) fly(ctx context.Context, days int, f *flight, at time.Time) {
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
		// Jobs Put while the scan ran may or may not be in it; merging is
		// by event id, so applying them again is harmless.
		f.jobs = mergeJobs(f.jobs, f.pending)
		a.recent[days] = recentResult{at: at, day: at.UTC().Format("2006-01-02"), jobs: f.jobs, fresh: true}
		if a.snap != nil && days >= a.snap.days {
			a.snap = nil // a real scan of its window: the snapshot's memory goes
		}
	}
	a.mu.Unlock()
	close(f.done)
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
	return mergeJobs(nil, jobs), nil
}

// mergeJobs folds more into base (one job per event id, its latest state)
// and returns them newest arrival first. A scan and a Put merged into a
// cached scan use the same rule, so both give the same answer.
func mergeJobs(base, more []Job) []Job {
	latest := make(map[string]Job, len(base)+len(more))
	for _, j := range base {
		latest[j.EventID] = j
	}
	var refreshed []Job
	for _, j := range more {
		if j.Lifecycle == lifecycleRefreshed {
			refreshed = append(refreshed, j)
			continue
		}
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
	// A refresh (same ad, fixed card: e2e F9) is not a new arrival: it
	// fixes the job's posted date and company and keeps everything else,
	// so it never looks new; with no open original in the window it is
	// left out. Applied after every other state, whatever order the scan
	// read the days in.
	for _, j := range refreshed {
		prev, ok := latest[j.EventID]
		if !ok || prev.Lifecycle == "closed" {
			continue
		}
		prev.PublishedAt, prev.Company = j.PublishedAt, j.Company
		if j.Location != nil {
			prev.Location = j.Location
		}
		// The stated requirements too: ingest tags them on every event since
		// 2026-12-03 ~17Z, and the refresh is how jobs archived before carry
		// them (seniority reads stated years). Never cleared by an empty one.
		if len(j.Stated) > 0 {
			prev.Stated = j.Stated
		}
		// Pay too: ingest reads pay from structured fields and the ad's text
		// since 2026-12-04, and jobs archived before get it only by refresh.
		// Never cleared by a refresh that states none.
		if j.Pay != nil {
			prev.Pay = j.Pay
		}
		latest[j.EventID] = prev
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
	return out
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
	return withField(j), err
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
