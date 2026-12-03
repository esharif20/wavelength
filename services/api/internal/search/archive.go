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
	"io"
	"sort"
	"strings"
	"sync"
	"time"

	"cloud.google.com/go/storage"
	"google.golang.org/api/iterator"

	"github.com/esharif20/wavelength/services/api/internal/blob"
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
	it := g.Bucket.Objects(ctx, &storage.Query{Prefix: prefix, Projection: storage.ProjectionNoACL})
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

// Fetches run 16 at a time: a week of jobs is a few thousand small objects.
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
}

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
	return a.Blob.Put(ctx, objectName(j), buf.Bytes())
}

// Recent returns the latest state of every job that arrived in the last
// days days (today counts as one), newest arrival first. A job archived
// again later (edited or closed) is returned once, as its latest object.
func (a *Archive) Recent(ctx context.Context, days int) ([]Job, error) {
	if days < 1 {
		days = 1
	}
	today := a.Now().UTC()
	var names []string
	for d := 0; d < days; d++ {
		ns, err := a.Lister.List(ctx, archivePrefix+today.AddDate(0, 0, -d).Format("2006-01-02")+"/")
		if err != nil {
			return nil, err
		}
		names = append(names, ns...)
	}
	jobs, err := a.fetch(ctx, names)
	if err != nil {
		return nil, err
	}
	latest := map[string]Job{}
	for _, j := range jobs {
		if prev, ok := latest[j.EventID]; !ok || j.ArrivedAt.After(prev.ArrivedAt) {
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

func (a *Archive) fetch(ctx context.Context, names []string) ([]Job, error) {
	out := make([]Job, len(names))
	ok := make([]bool, len(names))
	errs := make(chan error, len(names))
	sem := make(chan struct{}, fetchParallel)
	var wg sync.WaitGroup
	for i, n := range names {
		if !strings.HasSuffix(n, ".json.gz") {
			continue
		}
		a.mu.Lock()
		j, hit := a.cache[n]
		a.mu.Unlock()
		if hit {
			out[i], ok[i] = j, true
			continue
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(i int, n string) {
			defer wg.Done()
			defer func() { <-sem }()
			j, err := a.get(ctx, n)
			if errors.Is(err, blob.ErrNotFound) {
				return
			}
			if err != nil {
				errs <- err
				return
			}
			a.mu.Lock()
			if a.cache == nil {
				a.cache = map[string]Job{}
			}
			a.cache[n] = j
			a.mu.Unlock()
			out[i], ok[i] = j, true
		}(i, n)
	}
	wg.Wait()
	close(errs)
	if err := <-errs; err != nil {
		return nil, err
	}
	var jobs []Job
	for i := range out {
		if ok[i] {
			jobs = append(jobs, out[i])
		}
	}
	return jobs, nil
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
