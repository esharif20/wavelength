// Package blob is the object store behind the index snapshot, subscription
// base vectors and the event archive: GCS in production, memory in tests.
package blob

import (
	"context"
	"errors"
	"io"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"cloud.google.com/go/storage"
	"google.golang.org/api/googleapi"
	"google.golang.org/api/iterator"
)

var (
	ErrNotFound     = errors.New("blob: not found")
	ErrPrecondition = errors.New("blob: generation precondition failed")
)

// Store reads and writes objects. Generations let the index writer publish
// meta.json with compare-and-swap, so two writers cannot both claim v(N+1).
type Store interface {
	Get(ctx context.Context, key string) (data []byte, generation int64, err error)
	Put(ctx context.Context, key string, data []byte) error
	// PutIfGeneration writes only if the object's generation is gen;
	// gen 0 means the object must not exist yet.
	PutIfGeneration(ctx context.Context, key string, data []byte, gen int64) error
	Delete(ctx context.Context, key string) error
	// DeletePrefix removes every object whose key starts with prefix.
	DeletePrefix(ctx context.Context, prefix string) error
	URI(key string) string
	// SignedURL is a time-limited GET link to the object.
	SignedURL(ctx context.Context, key string, ttl time.Duration) (string, error)
}

// Mem is an in-memory Store for tests.
type Mem struct {
	mu   sync.Mutex
	objs map[string]memObj
	gen  int64
	// FailDelete, if set, is returned by the next Delete (tests).
	FailDelete error
}

type memObj struct {
	data []byte
	gen  int64
}

func NewMem() *Mem { return &Mem{objs: map[string]memObj{}} }

func (m *Mem) Get(_ context.Context, key string) ([]byte, int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	o, ok := m.objs[key]
	if !ok {
		return nil, 0, ErrNotFound
	}
	return append([]byte(nil), o.data...), o.gen, nil
}

func (m *Mem) Put(_ context.Context, key string, data []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.gen++
	m.objs[key] = memObj{append([]byte(nil), data...), m.gen}
	return nil
}

func (m *Mem) PutIfGeneration(_ context.Context, key string, data []byte, gen int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.objs[key].gen != gen {
		return ErrPrecondition
	}
	m.gen++
	m.objs[key] = memObj{append([]byte(nil), data...), m.gen}
	return nil
}

func (m *Mem) Delete(_ context.Context, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.FailDelete; err != nil {
		m.FailDelete = nil
		return err
	}
	delete(m.objs, key)
	return nil
}

func (m *Mem) DeletePrefix(_ context.Context, prefix string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.FailDelete; err != nil {
		m.FailDelete = nil
		return err
	}
	for k := range m.objs {
		if strings.HasPrefix(k, prefix) {
			delete(m.objs, k)
		}
	}
	return nil
}

func (m *Mem) URI(key string) string { return "mem://" + key }

func (m *Mem) SignedURL(_ context.Context, key string, ttl time.Duration) (string, error) {
	return "mem://" + key + "?expires=" + strconv.FormatInt(time.Now().Add(ttl).Unix(), 10), nil
}

// Keys lists stored keys with a prefix (tests only).
func (m *Mem) Keys(prefix string) []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []string
	for k := range m.objs {
		if strings.HasPrefix(k, prefix) {
			out = append(out, k)
		}
	}
	return out
}

// GCS stores objects in one bucket. The client honours STORAGE_EMULATOR_HOST.
type GCS struct {
	Bucket *storage.BucketHandle
	Name   string
}

func (g GCS) Get(ctx context.Context, key string) ([]byte, int64, error) {
	r, err := g.Bucket.Object(key).NewReader(ctx)
	if errors.Is(err, storage.ErrObjectNotExist) {
		return nil, 0, ErrNotFound
	}
	if err != nil {
		return nil, 0, err
	}
	defer r.Close()
	b, err := io.ReadAll(r)
	return b, r.Attrs.Generation, err
}

func (g GCS) write(ctx context.Context, o *storage.ObjectHandle, key string, data []byte) error {
	w := o.NewWriter(ctx)
	if strings.HasSuffix(key, "meta.json") {
		// Readers poll meta.json for the version; a cached copy would hide a bump.
		w.CacheControl = "no-store"
	}
	if _, err := w.Write(data); err != nil {
		_ = w.Close()
		return err
	}
	return w.Close()
}

func (g GCS) Put(ctx context.Context, key string, data []byte) error {
	return g.write(ctx, g.Bucket.Object(key), key, data)
}

func (g GCS) PutIfGeneration(ctx context.Context, key string, data []byte, gen int64) error {
	cond := storage.Conditions{GenerationMatch: gen}
	if gen == 0 {
		cond = storage.Conditions{DoesNotExist: true}
	}
	err := g.write(ctx, g.Bucket.Object(key).If(cond), key, data)
	var ge *googleapi.Error
	if errors.As(err, &ge) && ge.Code == 412 {
		return ErrPrecondition
	}
	return err
}

func (g GCS) Delete(ctx context.Context, key string) error {
	err := g.Bucket.Object(key).Delete(ctx)
	if errors.Is(err, storage.ErrObjectNotExist) {
		return nil
	}
	return err
}

func (g GCS) DeletePrefix(ctx context.Context, prefix string) error {
	it := g.Bucket.Objects(ctx, &storage.Query{Prefix: prefix})
	for {
		a, err := it.Next()
		if errors.Is(err, iterator.Done) {
			return nil
		}
		if err != nil {
			return err
		}
		if err := g.Delete(ctx, a.Name); err != nil {
			return err
		}
	}
}

func (g GCS) URI(key string) string { return "gs://" + g.Name + "/" + key }

// SignedURL signs a V4 GET URL. On Cloud Run there is no private key, so the
// client signs through the IAM credentials API: the runtime service account
// needs iam.serviceAccounts.signBlob on itself. The emulator does not check
// signatures, so locally the plain download URL is returned.
func (g GCS) SignedURL(_ context.Context, key string, ttl time.Duration) (string, error) {
	if host := os.Getenv("STORAGE_EMULATOR_HOST"); host != "" {
		if !strings.Contains(host, "://") {
			host = "http://" + host
		}
		return host + "/download/storage/v1/b/" + g.Name + "/o/" + url.PathEscape(key) + "?alt=media", nil
	}
	return g.Bucket.SignedURL(key, &storage.SignedURLOptions{
		Method: "GET", Expires: time.Now().Add(ttl), Scheme: storage.SigningSchemeV4,
	})
}
