// Package testutil wires the api's real service code onto in-memory stores
// for tests. It is imported only from _test files.
package testutil

import (
	"context"
	"encoding/json"
	"github.com/esharif20/wavelength/libs/go/skills"
	"hash/fnv"
	"io"
	"math"
	"math/rand/v2"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/blob"
	"github.com/esharif20/wavelength/services/api/internal/core"
	"github.com/esharif20/wavelength/services/api/internal/index"
	"github.com/esharif20/wavelength/services/api/internal/lab"
	"github.com/esharif20/wavelength/services/api/internal/steer"
	"github.com/esharif20/wavelength/services/api/internal/store"
	"github.com/esharif20/wavelength/services/api/internal/tailor"
	"github.com/esharif20/wavelength/services/api/internal/vec"
)

// RandUnit is a deterministic unit vector for a seed.
func RandUnit(seed uint64) []float64 {
	r := rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15))
	v := make([]float64, vec.Dim)
	for i := range v {
		v[i] = r.NormFloat64()
	}
	u, _ := vec.Normalize(v)
	return u
}

// Embedder returns Vectors[text] if set, else a deterministic vector from
// the text's hash.
type Embedder struct {
	mu      sync.Mutex
	Vectors map[string][]float64
	Calls   int
	// Err, if set, is returned by every call (an embedder outage).
	Err error
}

func (e *Embedder) Embed(_ context.Context, texts []string) ([][]float64, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.Calls++
	if e.Err != nil {
		return nil, e.Err
	}
	out := make([][]float64, len(texts))
	for i, t := range texts {
		if v, ok := e.Vectors[t]; ok {
			out[i] = v
			continue
		}
		h := fnv.New64a()
		h.Write([]byte(t))
		out[i] = RandUnit(h.Sum64())
	}
	return out, nil
}

// Clock is a settable time source.
type Clock struct {
	mu sync.Mutex
	T  time.Time
}

func (c *Clock) Now() time.Time      { c.mu.Lock(); defer c.mu.Unlock(); return c.T }
func (c *Clock) Add(d time.Duration) { c.mu.Lock(); c.T = c.T.Add(d); c.mu.Unlock() }

type Publisher struct {
	mu   sync.Mutex
	Msgs [][]byte
}

func (p *Publisher) Publish(_ context.Context, b []byte) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.Msgs = append(p.Msgs, b)
	return nil
}

type FaultCall struct {
	Worker string
	Fault  store.Fault
}

type Faults struct {
	mu    sync.Mutex
	Calls []FaultCall
}

func (f *Faults) SetFault(_ context.Context, w string, ft store.Fault) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Calls = append(f.Calls, FaultCall{w, ft})
	return nil
}

type Env struct {
	Core   *core.Service
	Lab    *lab.Lab
	Store  *store.Mem
	Blob   *blob.Mem
	Embed  *Embedder
	Clock  *Clock
	Pub    *Publisher
	Faults *Faults
	Parser *Parser
	Render *Renderer
	Cover  *CoverFake
	// Events and TailorReq capture events.raw and tailor.requests messages.
	Events, TailorReq *Publisher
}

// Parser is a fake tailor /parse: Results[tex] if set, else Default.
type Parser struct {
	mu      sync.Mutex
	Results map[string]tailor.Parsed
	Default tailor.Parsed
	Err     error
}

func (p *Parser) Parse(_ context.Context, tex string) (tailor.Parsed, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.Err != nil {
		return tailor.Parsed{}, p.Err
	}
	if r, ok := p.Results[tex]; ok {
		return r, nil
	}
	return p.Default, nil
}

// RenderCall is one recorded Render call.
type RenderCall struct {
	UID, EventID string
	Choices      map[string]int
	Alts         map[string]int
}

// Renderer is a fake tailor /render.
type Renderer struct {
	mu    sync.Mutex
	Calls []RenderCall
	// PDF, Pages and Overflow are returned when Err is nil; PDF defaults to a
	// stub.
	PDF             []byte
	Pages, Overflow int
	Err             error
	// During, if set, runs inside each call (tests of races).
	During func()
}

// RenderCV returns the stub PDF (or Err) for the owner's own CV.
func (r *Renderer) RenderCV(_ context.Context, uid string) ([]byte, int, error) {
	r.mu.Lock()
	r.Calls = append(r.Calls, RenderCall{uid, "cv", nil, nil})
	err := r.Err
	r.mu.Unlock()
	if err != nil {
		return nil, 0, err
	}
	if r.PDF != nil {
		return r.PDF, max(r.Pages, 1), nil
	}
	return []byte("%PDF-1.4 cv"), 1, nil
}

func (r *Renderer) Render(_ context.Context, uid, eventID string, choices, alts map[string]int) ([]byte, int, int, error) {
	r.mu.Lock()
	r.Calls = append(r.Calls, RenderCall{uid, eventID, choices, alts})
	err, during := r.Err, r.During
	r.mu.Unlock()
	if during != nil {
		during()
	}
	if err != nil {
		return nil, 0, 0, err
	}
	if r.PDF != nil {
		return r.PDF, r.Pages, r.Overflow, nil
	}
	return []byte("%PDF-1.5 fake"), 1, 0, nil
}

// CVBullets are the fake parser's default bullets.
var CVBullets = []store.Bullet{
	{ID: "a1b2c3d4e5f6", Section: "Experience", Text: "Built a Go service handling 2k requests per second"},
	{ID: "0f1e2d3c4b5a", Section: "Projects", Text: "Trained a PyTorch model for text classification"},
}

// Concepts are two curated-like Concepts with fixed random directions.
func Concepts() *steer.Set {
	return steer.NewSet([]steer.Concept{
		{ID: "practical", Name: "Practical implementation", MaxWeight: 0.6, Dir: RandUnit(101)},
		{ID: "security", Name: "Security", MaxWeight: 0.6, Dir: RandUnit(102)},
	})
}

// JobConcepts are the Job radar's dials (radars/tech.json ids) with fixed
// random directions (the seeds of Concepts, so geometry-tuned tests hold
// for either set): profile and watched-search subscriptions steer with
// them, research subscriptions with Concepts.
func JobConcepts() *steer.Set {
	return steer.NewSet([]steer.Concept{
		{ID: "startup", Name: "Startup vs big company", MaxWeight: 0.6, Dir: RandUnit(101)},
		{ID: "ml_ai", Name: "ML and AI", MaxWeight: 0.6, Dir: RandUnit(102)},
	})
}

func New() *Env {
	e := &Env{Store: store.NewMem(), Blob: blob.NewMem(), Embed: &Embedder{Vectors: map[string][]float64{}},
		Clock: &Clock{T: time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)}, Pub: &Publisher{}, Faults: &Faults{}, Events: &Publisher{}, TailorReq: &Publisher{},
		Parser: &Parser{Results: map[string]tailor.Parsed{}, Default: tailor.Parsed{Bullets: CVBullets, Skills: []string{"Go", "PyTorch"},
			Seniority: "grad", Locations: []string{"London, UK"}, VisaNeeded: new(bool)}}}
	idx := &index.Writer{Blob: e.Blob, Now: e.Clock.Now}
	e.Core = &core.Service{Store: e.Store, Evidence: e.Store, Blob: e.Blob, Index: idx, Concepts: Concepts(), JobConcepts: JobConcepts(), Embed: e.Embed, Now: e.Clock.Now}
	e.Core.Tailor = e.Parser
	e.Render = &Renderer{}
	e.Core.Render = e.Render
	e.Cover = &CoverFake{}
	e.Core.Skills = repoSkills()
	e.Core.Cover = e.Cover
	e.Core.Events, e.Core.TailorReq = e.Events, e.TailorReq
	idx.Drop = e.Core.SandboxExpired
	e.Lab = &lab.Lab{Store: e.Store, Pub: e.Pub, Faults: e.Faults, Now: e.Clock.Now}
	e.Core.Lab = e.Lab
	if _, err := idx.Init(context.Background()); err != nil {
		panic(err)
	}
	return e
}

// MatchIndex does what the router's exact mode does: read meta.json and
// every shard, and return the rows at or above threshold.
func (e *Env) MatchIndex(ev []float64) (version int, matches map[string]core.Match) {
	ctx := context.Background()
	w := &index.Writer{Blob: e.Blob}
	m, _, err := w.ReadMeta(ctx)
	if err != nil {
		panic(err)
	}
	matches = map[string]core.Match{}
	for _, f := range m.ShardFiles {
		rows, err := index.ReadShard(ctx, e.Blob, f)
		if err != nil {
			panic(err)
		}
		for _, r := range rows {
			if s := vec.Dot(ev, r.Vec); s >= r.Threshold {
				matches[r.SubID] = core.Match{SubID: r.SubID, Score: s, Threshold: r.Threshold}
			}
		}
	}
	return m.Version, matches
}

// Matches builds a matches message for ev as the router would.
func (e *Env) Matches(eventID string, ev []float64, published time.Time, run *core.RunInfo) core.Matches {
	version, ms := e.MatchIndex(ev)
	m := core.Matches{
		EventID: eventID, Vector: ev, Run: run, IndexVersion: version,
		Event: core.EventInfo{Source: "arxiv", SourceID: eventID, URL: "https://example.org/" + eventID, Title: "Event " + eventID,
			Text: "text", PublishedAt: published.UTC().Format(time.RFC3339Nano)},
		Route: store.Route{Mode: "sharded", Shards: []int{0, 1}, Calls: []store.Call{{Worker: "matcher-0", Shards: []int{0}, Status: "ok", LatencyUS: 900}, {Worker: "matcher-1", Shards: []int{1}, Status: "ok", LatencyUS: 1100}}},
		Trace: core.Trace{PublishedAt: published.UTC().Format(time.RFC3339Nano), EmbeddedAt: published.Add(20 * time.Millisecond).UTC().Format(time.RFC3339Nano),
			RoutedAt: published.Add(25 * time.Millisecond).UTC().Format(time.RFC3339Nano), MatchedAt: published.Add(28 * time.Millisecond).UTC().Format(time.RFC3339Nano)},
	}
	for _, mt := range ms {
		m.Matches = append(m.Matches, mt)
	}
	return m
}

// Toward returns a unit vector cos-similar to a by about c, built from a and
// an orthogonalised seed vector.
func Toward(a []float64, c float64, seed uint64) []float64 {
	r := RandUnit(seed)
	d := vec.Dot(r, a)
	for i := range r {
		r[i] -= d * a[i]
	}
	r, _ = vec.Normalize(r)
	out := make([]float64, len(a))
	s := 1 - c*c
	if s < 0 {
		s = 0
	}
	for i := range a {
		out[i] = c*a[i] + math.Sqrt(s)*r[i]
	}
	return out
}

// CoverBody is the fake tailor's default cover note stream: one chunk, one
// check, done.
const CoverBody = "event: chunk\ndata: {\"text\":\"Hello.\",\"para\":0}\n\n" +
	"event: check\ndata: {\"para\":0,\"sentences\":[{\"text\":\"Hello.\",\"supported\":true,\"unsupported\":[]}]}\n\n" +
	"event: done\ndata: {\"text\":\"Hello.\",\"dials\":{\"warmth\":0.5,\"technical\":0.5,\"length\":0.5},\"checks\":[{\"text\":\"Hello.\",\"supported\":true,\"unsupported\":[]}],\"model\":\"fake\"}\n\n"

// CoverFake is a fake tailor /cover/stream.
type CoverFake struct {
	mu    sync.Mutex
	Calls []tailor.CoverRequest
	// Body is the SSE text served; empty means CoverBody. Err, if set, is
	// returned before any stream starts.
	Body string
	Err  error
	// Last is the most recent body handed out, to check it was closed.
	Last *CoverReader
	// AxesAsked is each text CoverAxes measured.
	AxesAsked []string
	// ParityCalls is each Spaceship-parity call relayed: its route and the body tailor was sent.
	ParityCalls []ParityCall
}

// ParityCall is one lookahead, links, relevance or realize call.
type ParityCall struct {
	Route string
	Body  map[string]any
}

// CoverReader is a response body that records Close.
type CoverReader struct {
	*strings.Reader
	mu     sync.Mutex
	closed bool
}

func (c *CoverReader) Close() error { c.mu.Lock(); c.closed = true; c.mu.Unlock(); return nil }

// Closed reports whether Close was called.
func (c *CoverReader) Closed() bool { c.mu.Lock(); defer c.mu.Unlock(); return c.closed }

func (f *CoverFake) CoverStream(_ context.Context, req tailor.CoverRequest) (io.ReadCloser, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Calls = append(f.Calls, req)
	if f.Err != nil {
		return nil, f.Err
	}
	b := f.Body
	if b == "" {
		b = CoverBody
	}
	f.Last = &CoverReader{Reader: strings.NewReader(b)}
	return f.Last, nil
}

// repoSkills loads the repo's radars/skills/tech.json, found from this
// file's path so every package's tests get it.
func repoSkills() *skills.Taxonomy {
	_, file, _, _ := runtime.Caller(0)
	t, err := skills.Load(filepath.Join(filepath.Dir(file), "../../../../radars/skills/tech.json"))
	if err != nil {
		panic(err)
	}
	return t
}

// CoverAxes returns one canned axis and one gap, and records the text it was asked about.
func (c *CoverFake) CoverAxes(_ context.Context, uid, eventID, text string) (json.RawMessage, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.Err != nil {
		return nil, c.Err
	}
	c.AxesAsked = append(c.AxesAsked, text)
	return json.RawMessage(`{"axes":[{"id":0,"label":"Go services","value":0.2,"headroom":0.8,"para":1,"evidence":[{"bullet_id":"b1","text":"Built a Go service."}]}],"gaps":[{"id":3,"label":"Japanese"}],"dead_band":0.05}`), nil
}

// CoverCheck marks a sentence unsupported when it names "Google" (JR-52
// tests); Err, if set, is returned instead.
func (c *CoverFake) CoverCheck(_ context.Context, uid, eventID, text string) ([]store.SentenceCheck, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.Err != nil {
		return nil, c.Err
	}
	var out []store.SentenceCheck
	for _, s := range strings.Split(text, ". ") {
		bad := strings.Contains(s, "Google")
		ch := store.SentenceCheck{Text: s, Supported: !bad, Unsupported: []string{}}
		if bad {
			ch.Unsupported = []string{"Google"}
		}
		out = append(out, ch)
	}
	return out, nil
}

// CoverParity records the call and answers `{"ok":true}`; Err, if set, is returned instead.
func (c *CoverFake) CoverParity(_ context.Context, route string, body map[string]any) (json.RawMessage, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.Err != nil {
		return nil, c.Err
	}
	c.ParityCalls = append(c.ParityCalls, ParityCall{Route: route, Body: body})
	return json.RawMessage(`{"ok":true}`), nil
}
