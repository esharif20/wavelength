package search

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/gob"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/blob"
	"github.com/esharif20/wavelength/services/api/internal/vec"
)

// Title vectors (search v4 Part 2). Each distinct job title is embedded on
// its own, so the role gate can take titles that mean the query's role in
// words no list names: "LLM Engineer" or "GenAI Developer" for "ai
// engineer". The packer embeds new titles (WriteTitleVectors); search
// reads the file and compares titles with the role phrase's embedding.

// titleVectorsName is where the packer keeps every embedded title.
const titleVectorsName = "jobs/titles/vectors.gob.gz"

// titleBatch is how many titles go to the embedder in one call.
const titleBatch = 64

// titleKey is a title as words, so case and punctuation variants share a
// vector.
func titleKey(s string) string { return strings.Join(words(s), " ") }

// titleFile is the gob in titleVectorsName: unit vectors by title key.
type titleFile struct {
	Keys []string
	Vecs [][]float32
}

// ReadTitleVectors is the embedded titles by key; empty when none were
// written yet.
func (a *Archive) ReadTitleVectors(ctx context.Context) (map[string][]float32, error) {
	b, _, err := a.Blob.Get(ctx, titleVectorsName)
	if errors.Is(err, blob.ErrNotFound) {
		return map[string][]float32{}, nil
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
	var f titleFile
	if err := gob.NewDecoder(bytes.NewReader(raw)).Decode(&f); err != nil {
		return nil, err
	}
	if len(f.Keys) != len(f.Vecs) {
		return nil, fmt.Errorf("title vectors: %d keys, %d vectors", len(f.Keys), len(f.Vecs))
	}
	m := make(map[string][]float32, len(f.Keys))
	for i, k := range f.Keys {
		m[k] = f.Vecs[i]
	}
	return m, nil
}

// WriteTitleVectors embeds the titles of the recent jobs that have no
// vector yet, for at most budget, and rewrites the file with every recent
// title's vector (titles no recent job has are dropped). The first run on
// a 24k-job archive has about 18k titles to embed, some 5 minutes, so it
// spans a few packs; after that a pack embeds the day's new titles.
func (a *Archive) WriteTitleVectors(ctx context.Context, emb Embedder, budget time.Duration) (added, total int, err error) {
	have, err := a.ReadTitleVectors(ctx)
	if err != nil {
		return 0, 0, err
	}
	jobs, err := a.Recent(ctx, RecentDays)
	if err != nil {
		return 0, 0, err
	}
	keep := make(map[string][]float32, len(have))
	var missing []string
	for _, j := range jobs {
		k := titleKey(j.Title)
		if k == "" {
			continue
		}
		if _, ok := keep[k]; ok {
			continue
		}
		if v, ok := have[k]; ok {
			keep[k] = v
			continue
		}
		keep[k] = nil
		missing = append(missing, k)
	}
	stop := time.Now().Add(budget)
	for i := 0; i < len(missing) && time.Now().Before(stop); i += titleBatch {
		b := missing[i:min(i+titleBatch, len(missing))]
		vs, err := emb.Embed(ctx, b)
		if err != nil {
			break // what is embedded is kept; the next pack goes on
		}
		if len(vs) != len(b) {
			break
		}
		for n, v := range vs {
			u, norm := vec.Normalize(v)
			if norm == 0 {
				continue
			}
			f := make([]float32, len(u))
			for x, y := range u {
				f[x] = float32(y)
			}
			keep[b[n]] = f
			added++
		}
	}
	var f titleFile
	for k, v := range keep {
		if v != nil {
			f.Keys, f.Vecs = append(f.Keys, k), append(f.Vecs, v)
		}
	}
	if added == 0 && len(f.Keys) == len(have) {
		return 0, len(f.Keys), nil
	}
	var buf bytes.Buffer
	if err := gob.NewEncoder(&buf).Encode(f); err != nil {
		return added, 0, err
	}
	if err := a.Blob.Put(ctx, titleVectorsName, gz(buf.Bytes())); err != nil {
		return added, 0, err
	}
	return added, len(f.Keys), nil
}

// titleVectors is the api's copy of the title vectors file, reloaded in
// the background when older than titleReload, and per lexicon each job's
// title vector by position.
type titleVectors struct {
	mu      sync.Mutex
	m       map[string][]float32
	at      time.Time
	loading bool
	lx      *Lexicon
	rows    [][]float32
}

// titleReload is how old the copy may get: the packer runs every 15
// minutes.
const titleReload = 15 * time.Minute

// refresh starts a background reload when the copy is missing or old.
func (t *titleVectors) refresh(a *Archive, now time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.loading || a == nil || a.Blob == nil || (t.m != nil && now.Sub(t.at) < titleReload) {
		return
	}
	t.loading = true
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		m, err := a.ReadTitleVectors(ctx)
		t.mu.Lock()
		defer t.mu.Unlock()
		t.loading = false
		if err != nil {
			return
		}
		t.m, t.at, t.lx, t.rows = m, now, nil, nil
	}()
}

// ready reports whether any title has a vector.
func (t *titleVectors) ready() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.m) > 0
}

// cosines is each lexicon job's title cosine to role (a unit vector), by
// position, noVector where the title has no vector; nil when no title
// has one yet.
func (t *titleVectors) cosines(lx *Lexicon, role []float64) []float64 {
	t.mu.Lock()
	if len(t.m) == 0 || len(role) == 0 {
		t.mu.Unlock()
		return nil
	}
	if t.lx != lx {
		t.rows = make([][]float32, len(lx.jobs))
		for i, j := range lx.jobs {
			t.rows[i] = t.m[titleKey(j.Title)]
		}
		t.lx = lx
	}
	rows := t.rows
	t.mu.Unlock()
	return titleCosines(rows, role)
}

// titleCosines is each row's cosine to role, noVector for a missing row.
func titleCosines(rows [][]float32, role []float64) []float64 {
	out := make([]float64, len(rows))
	for i, r := range rows {
		if len(r) != len(role) {
			out[i] = noVector
			continue
		}
		s := 0.0
		for x, y := range r {
			s += float64(y) * role[x]
		}
		out[i] = s
	}
	return out
}
