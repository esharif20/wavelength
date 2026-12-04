package search

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/esharif20/wavelength/libs/go/jobclass"
	"io"
	"math"
	"sort"
	"time"

	"cloud.google.com/go/storage"

	"github.com/esharif20/wavelength/services/api/internal/blob"
)

// A pack holds every archived object of one arrival day in one object,
// jobs/vectors/DAY.pack.json.gz, so a cold read after a large backfill is
// one GET instead of thousands. It is rewritten whole (idempotent: the
// same objects give the same pack) and is sealed once the day is over and
// late pushes have landed, after which the day is never listed again.
type pack struct {
	Day    string    `json:"day"`
	Sealed bool      `json:"sealed"`
	Names  []string  `json:"names"`
	Jobs   []packJob `json:"jobs"`
}

// packJob stores the vector as base64 little-endian float32: JSON floats
// would make a 12k-job pack several times larger and slower to decode.
type packJob struct {
	Job
	V string `json:"v,omitempty"`
}

// sealAfter is how long after a day ends its pack is final. Objects are
// named by the push's own clock, so only a push in flight at midnight
// can still land in the day.
const sealAfter = time.Hour

// packWorth is how many uncached objects of today make reading today's
// pack cheaper than fetching them one by one.
const packWorth = 64

func packName(day string) string { return archivePrefix + day + ".pack.json.gz" }

func encodeVec(v []float64) string {
	if len(v) == 0 {
		return ""
	}
	b := make([]byte, 4*len(v))
	for i, x := range v {
		binary.LittleEndian.PutUint32(b[4*i:], math.Float32bits(float32(x)))
	}
	return base64.StdEncoding.EncodeToString(b)
}

func decodeVec(s string) ([]float64, error) {
	if s == "" {
		return nil, nil
	}
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil || len(b)%4 != 0 {
		return nil, errors.New("bad packed vector")
	}
	v := make([]float64, len(b)/4)
	for i := range v {
		v[i] = float64(math.Float32frombits(binary.LittleEndian.Uint32(b[4*i:])))
	}
	return v, nil
}

// objectStreamer is a blob store that can read and write one object as a
// stream. Pack uses it so a day of thousands of jobs never sits in memory
// whole; stores without it fall back to one buffered Get or Put.
type objectStreamer interface {
	NewReader(ctx context.Context, key string) (io.ReadCloser, error)
	// NewWriter's object is committed by Close; cancelling ctx before
	// Close aborts it.
	NewWriter(ctx context.Context, key string) io.WriteCloser
}

type gcsStreamer struct{ g blob.GCS }

func (s gcsStreamer) NewReader(ctx context.Context, key string) (io.ReadCloser, error) {
	r, err := s.g.Bucket.Object(key).NewReader(ctx)
	if errors.Is(err, storage.ErrObjectNotExist) {
		return nil, blob.ErrNotFound
	}
	return r, err
}

func (s gcsStreamer) NewWriter(ctx context.Context, key string) io.WriteCloser {
	return s.g.Bucket.Object(key).NewWriter(ctx)
}

func (a *Archive) streamer() objectStreamer {
	switch s := a.Blob.(type) {
	case objectStreamer:
		return s
	case blob.GCS:
		return gcsStreamer{s}
	case *blob.GCS:
		return gcsStreamer{*s}
	}
	return nil
}

func (a *Archive) openObject(ctx context.Context, key string) (io.ReadCloser, error) {
	if s := a.streamer(); s != nil {
		return s.NewReader(ctx, key)
	}
	b, _, err := a.Blob.Get(ctx, key)
	if err != nil {
		return nil, err
	}
	return io.NopCloser(bytes.NewReader(b)), nil
}

// objectWriter writes one object. Commit makes it visible; on any error the
// caller calls Abort instead, so a half-written pack never replaces a good one.
type objectWriter struct {
	io.Writer
	commit func() error
	abort  func()
}

func (a *Archive) createObject(ctx context.Context, key string) *objectWriter {
	if s := a.streamer(); s != nil {
		wctx, cancel := context.WithCancel(ctx)
		w := s.NewWriter(wctx, key)
		return &objectWriter{Writer: w,
			commit: func() error { defer cancel(); return w.Close() },
			abort:  func() { cancel(); _ = w.Close() }}
	}
	var buf bytes.Buffer
	return &objectWriter{Writer: &buf,
		commit: func() error { return a.Blob.Put(ctx, key, buf.Bytes()) },
		abort:  func() {}}
}

// readPack decodes day's pack (nil if there is none). With keepJobs false
// the jobs are read past one at a time and dropped, so checking a pack's
// names costs no more memory than the names.
func (a *Archive) readPack(ctx context.Context, day string, keepJobs ...bool) (*pack, error) {
	keep := len(keepJobs) == 0 || keepJobs[0]
	r, err := a.openObject(ctx, packName(day))
	if errors.Is(err, blob.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer r.Close()
	// An unreadable pack is treated as absent: the day is listed and the
	// next Pack rewrites it. Only a storage error is returned.
	zr, err := gzip.NewReader(r)
	if err != nil {
		return nil, nil
	}
	p, err := decodePack(zr, keep)
	if err != nil {
		return nil, nil
	}
	return p, nil
}

// decodePack reads a pack token by token, in any key order: Pack writes
// jobs before names (it only knows which names it kept once it has written
// them), older packs have names first.
func decodePack(r io.Reader, keepJobs bool) (*pack, error) {
	dec := json.NewDecoder(r)
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return nil, errors.New("bad pack")
	}
	var p pack
	jobs := 0
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return nil, err
		}
		switch t {
		case "day":
			err = dec.Decode(&p.Day)
		case "sealed":
			err = dec.Decode(&p.Sealed)
		case "names":
			err = dec.Decode(&p.Names)
		case "jobs":
			if t, err := dec.Token(); err != nil || t != json.Delim('[') {
				if err == nil && t == nil {
					continue // "jobs": null
				}
				return nil, errors.New("bad pack jobs")
			}
			for dec.More() {
				var pj packJob
				if !keepJobs {
					var skip struct{}
					if err := dec.Decode(&skip); err != nil {
						return nil, err
					}
					jobs++
					continue
				}
				if err := dec.Decode(&pj); err != nil {
					return nil, err
				}
				p.Jobs = append(p.Jobs, pj)
				jobs++
			}
			_, err = dec.Token() // ]
		default:
			var skip json.RawMessage
			err = dec.Decode(&skip)
		}
		if err != nil {
			return nil, err
		}
	}
	if !keepJobs && jobs != len(p.Names) {
		return nil, errors.New("pack names and jobs differ")
	}
	return &p, nil
}

// loadPack reads day's pack into the object cache and returns it (nil if
// there is none). A pack whose objects do not line up with its names is
// ignored, so a bad pack costs speed, not correctness.
func (a *Archive) loadPack(ctx context.Context, day string) (*pack, error) {
	p, err := a.readPack(ctx, day)
	if err != nil || p == nil {
		return nil, err
	}
	if len(p.Names) != len(p.Jobs) {
		return nil, nil
	}
	jobs := make(map[string]Job, len(p.Jobs))
	for i, pj := range p.Jobs {
		v, err := decodeVec(pj.V)
		if err != nil {
			return nil, nil
		}
		j := pj.Job
		j.Vector = v
		jobs[p.Names[i]] = withField(j)
	}
	a.mu.Lock()
	if a.cache == nil {
		a.cache = map[string]Job{}
	}
	for n, j := range jobs {
		a.cache[n] = j
	}
	a.mu.Unlock()
	return p, nil
}

// Pack rewrites the pack of each of the last days days that has no sealed
// pack yet, from the day's objects. It returns the days it wrote.
func (a *Archive) Pack(ctx context.Context, days int) ([]string, error) {
	now := a.Now().UTC()
	var wrote []string
	for d := 0; d < days; d++ {
		day := now.AddDate(0, 0, -d)
		key := day.Format("2006-01-02")
		old, err := a.readPack(ctx, key, false)
		if err != nil {
			return wrote, err
		}
		if old != nil && old.Sealed {
			continue
		}
		names, err := a.Lister.List(ctx, archivePrefix+key+"/")
		if err != nil {
			return wrote, err
		}
		if len(names) == 0 {
			continue
		}
		sort.Strings(names)
		if old != nil && !old.Sealed && equalNames(old.Names, names) && !a.sealed(day, now) {
			continue
		}
		if err := a.writePack(ctx, key, a.sealed(day, now), names); err != nil {
			return wrote, err
		}
		wrote = append(wrote, key)
	}
	return wrote, nil
}

// packBatch is how many objects Pack holds at once. The pack is streamed
// out as it is fetched: holding a whole 12k-job day (plus its encoded and
// gzipped copies) killed the 512Mi api.
const packBatch = 64

// writePack streams day key's pack: header, then each object fetched
// packBatch at a time and appended, then the names that were written. A
// failure aborts the upload, leaving the previous pack in place.
func (a *Archive) writePack(ctx context.Context, key string, sealed bool, names []string) (err error) {
	ow := a.createObject(ctx, packName(key))
	defer func() {
		if err != nil {
			ow.abort()
		}
	}()
	zw := gzip.NewWriter(ow)
	enc := json.NewEncoder(zw)
	head, _ := json.Marshal(key)
	if _, err = fmt.Fprintf(zw, `{"day":%s,"sealed":%t,"jobs":[`, head, sealed); err != nil {
		return err
	}
	kept := make([]string, 0, len(names))
	for start := 0; start < len(names); start += packBatch {
		batch := names[start:min(start+packBatch, len(names))]
		jobs, err := a.fetch(ctx, batch, false)
		if err != nil {
			return err
		}
		for _, n := range batch {
			j, ok := jobs[n]
			if !ok {
				continue // deleted between list and fetch
			}
			if len(kept) > 0 {
				if _, err := zw.Write([]byte{','}); err != nil {
					return err
				}
			}
			v := j.Vector
			j.Vector = nil
			if err := enc.Encode(packJob{Job: j, V: encodeVec(v)}); err != nil {
				return err
			}
			kept = append(kept, n)
		}
	}
	if _, err = zw.Write([]byte(`],"names":`)); err != nil {
		return err
	}
	if err = enc.Encode(kept); err != nil {
		return err
	}
	if _, err = zw.Write([]byte{'}'}); err != nil {
		return err
	}
	if err = zw.Close(); err != nil {
		return err
	}
	return ow.commit()
}

func (a *Archive) sealed(day, now time.Time) bool {
	end := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, 1)
	return !now.Before(end.Add(sealAfter))
}

func equalNames(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// withField fills a job's empty field from its vector's nearest field
// centroid (jobclass.FieldFromVector), when the margin decides it. Ingest
// tags the field from the title before the job is embedded, so it cannot:
// 1,430 of the 2026-12-04 pack's jobs were undecided, and the centroid
// places about 28% of them at 98% agreement with the title rules
// (.tsf/review/ingest-quality.md). The attrs map is copied, never shared.
func withField(j Job) Job {
	if j.Attrs["field"] != "" || len(j.Vector) == 0 {
		return j
	}
	f, ok := jobclass.FieldFromVector(j.Vector)
	if !ok {
		return j
	}
	attrs := make(map[string]string, len(j.Attrs)+1)
	for k, v := range j.Attrs {
		attrs[k] = v
	}
	attrs["field"] = f
	j.Attrs = attrs
	return j
}
