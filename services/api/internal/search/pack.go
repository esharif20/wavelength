package search

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"math"
	"sort"
	"time"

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

func (a *Archive) readPack(ctx context.Context, day string) (*pack, error) {
	b, _, err := a.Blob.Get(ctx, packName(day))
	if errors.Is(err, blob.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	// An unreadable pack is treated as absent: the day is listed and the
	// next Pack rewrites it. Only a storage error is returned.
	zr, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return nil, nil
	}
	var p pack
	if err := json.NewDecoder(zr).Decode(&p); err != nil {
		return nil, nil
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
		jobs[p.Names[i]] = j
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
		old, err := a.loadPack(ctx, key)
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
		jobs, err := a.fetchNamed(ctx, names)
		if err != nil {
			return wrote, err
		}
		p := pack{Day: key, Sealed: a.sealed(day, now)}
		for _, n := range names {
			j, ok := jobs[n]
			if !ok {
				continue // deleted between list and fetch
			}
			v := j.Vector
			j.Vector = nil
			p.Names = append(p.Names, n)
			p.Jobs = append(p.Jobs, packJob{Job: j, V: encodeVec(v)})
		}
		var buf bytes.Buffer
		zw := gzip.NewWriter(&buf)
		if err := json.NewEncoder(zw).Encode(p); err != nil {
			return wrote, err
		}
		if err := zw.Close(); err != nil {
			return wrote, err
		}
		if err := a.Blob.Put(ctx, packName(key), buf.Bytes()); err != nil {
			return wrote, err
		}
		wrote = append(wrote, key)
	}
	return wrote, nil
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
