package cvedit

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/blob"
)

// Keep is how many saved versions an owner keeps; the oldest go first.
const Keep = 50

// ErrNotFound is an unknown version id (or one already pruned).
var ErrNotFound = errors.New("cvedit: version not found")

// Version is one saved .tex. Versions never change once written: restore
// moves the Active pointer, it does not copy or edit a version.
type Version struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"created_at"`
	SHA256    string    `json:"sha256"`
	Bytes     int       `json:"bytes"`
	ParentID  string    `json:"parent_id,omitempty"`
}

// Index lists an owner's versions, newest first. Active is the version
// whose source is the scored CV (private/{uid}/cv.tex).
type Index struct {
	Active   string    `json:"active"`
	Versions []Version `json:"versions"`
}

func (ix Index) find(id string) (Version, bool) {
	for _, v := range ix.Versions {
		if v.ID == id {
			return v, true
		}
	}
	return Version{}, false
}

// Versions stores sources and the index under private/{uid}/, so DELETE
// /profile (which removes that prefix) removes them with the rest.
type Versions struct {
	Blob blob.Store
	Now  func() time.Time
}

func indexKey(uid string) string   { return "private/" + uid + "/cv_versions/index.json" }
func texKey(uid, id string) string { return "private/" + uid + "/cv_versions/" + id + ".tex" }

func digest(tex string) string {
	s := sha256.Sum256([]byte(tex))
	return hex.EncodeToString(s[:])
}

func (vs *Versions) load(ctx context.Context, uid string) (Index, int64, error) {
	var ix Index
	b, gen, err := vs.Blob.Get(ctx, indexKey(uid))
	if errors.Is(err, blob.ErrNotFound) {
		return Index{Versions: []Version{}}, 0, nil
	}
	if err != nil {
		return ix, 0, err
	}
	if err := json.Unmarshal(b, &ix); err != nil {
		return ix, 0, fmt.Errorf("cv_versions index: %w", err)
	}
	if ix.Versions == nil {
		ix.Versions = []Version{}
	}
	return ix, gen, nil
}

// update applies fn to the index with compare-and-swap, so two api
// instances saving at once cannot drop each other's version.
func (vs *Versions) update(ctx context.Context, uid string, fn func(*Index) error) (Index, error) {
	for range 5 {
		ix, gen, err := vs.load(ctx, uid)
		if err != nil {
			return ix, err
		}
		if err := fn(&ix); err != nil {
			return ix, err
		}
		b, _ := json.Marshal(ix)
		err = vs.Blob.PutIfGeneration(ctx, indexKey(uid), b, gen)
		if errors.Is(err, blob.ErrPrecondition) {
			continue
		}
		return ix, err
	}
	return Index{}, errors.New("cv_versions index: too many concurrent writers")
}

// List returns the index, newest first.
func (vs *Versions) List(ctx context.Context, uid string) (Index, error) {
	ix, _, err := vs.load(ctx, uid)
	return ix, err
}

// Get returns one version and its source.
func (vs *Versions) Get(ctx context.Context, uid, id string) (Version, string, error) {
	ix, _, err := vs.load(ctx, uid)
	if err != nil {
		return Version{}, "", err
	}
	v, ok := ix.find(id)
	if !ok {
		return v, "", ErrNotFound
	}
	b, _, err := vs.Blob.Get(ctx, texKey(uid, id))
	if errors.Is(err, blob.ErrNotFound) {
		return v, "", ErrNotFound
	}
	return v, string(b), err
}

// Add stores tex as a new active version, unless it is byte for byte the
// active one already (then created is false and nothing is written).
// Versions past Keep are removed, oldest first; the active one never is.
func (vs *Versions) Add(ctx context.Context, uid, tex, name string) (v Version, created bool, err error) {
	sum := digest(tex)
	if ix, _, err := vs.load(ctx, uid); err != nil {
		return v, false, err
	} else if a, ok := ix.find(ix.Active); ok && a.SHA256 == sum {
		return a, false, nil
	}
	id, err := newID()
	if err != nil {
		return v, false, err
	}
	// The source goes first: an index entry must never point at nothing.
	if err := vs.Blob.Put(ctx, texKey(uid, id), []byte(tex)); err != nil {
		return v, false, err
	}
	var dropped []string
	_, err = vs.update(ctx, uid, func(ix *Index) error {
		dropped = dropped[:0]
		v = Version{ID: id, Name: name, CreatedAt: vs.Now().UTC(), SHA256: sum, Bytes: len(tex), ParentID: ix.Active}
		ix.Versions = append([]Version{v}, ix.Versions...)
		ix.Active = id
		for len(ix.Versions) > Keep {
			last := ix.Versions[len(ix.Versions)-1]
			dropped = append(dropped, last.ID)
			ix.Versions = ix.Versions[:len(ix.Versions)-1]
		}
		return nil
	})
	if err != nil {
		_ = vs.Blob.Delete(ctx, texKey(uid, id))
		return Version{}, false, err
	}
	for _, d := range dropped {
		// A leftover source is unreachable (no index entry) and still goes
		// with DELETE /profile, so a failed delete is not worth failing on.
		_ = vs.Blob.Delete(ctx, texKey(uid, d))
	}
	return v, true, nil
}

// SetActive points the index at an existing version.
func (vs *Versions) SetActive(ctx context.Context, uid, id string) error {
	_, err := vs.update(ctx, uid, func(ix *Index) error {
		if _, ok := ix.find(id); !ok {
			return ErrNotFound
		}
		ix.Active = id
		return nil
	})
	return err
}

func newID() (string, error) {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
