package search

import (
	"context"
	"testing"

	"github.com/esharif20/wavelength/services/api/internal/core"
	"github.com/esharif20/wavelength/services/api/internal/testutil"
)

func coreInput(th float64) core.ProfileInput { return core.ProfileInput{Threshold: &th} }

type countEmbed struct {
	inner Embedder
	n     int
}

func (c *countEmbed) Embed(ctx context.Context, texts []string) ([][]float64, error) {
	c.n++
	return c.inner.Embed(ctx, texts)
}

// JR-66: a repeated search is answered from the results cache (cached
// true) and never re-embeds; new archive jobs, a profile change, other
// weights or filters miss; a new text re-embeds only once.
func TestSearchCaches(t *testing.T) {
	ctx := context.Background()
	e := testutil.New()
	if _, err := e.Core.UploadCV(ctx, "alice", "\\begin{document}x\\end{document}"); err != nil {
		t.Fatal(err)
	}
	e.Embed.Vectors["rust compilers"] = testutil.RandUnit(42)
	a := newArchive(e)
	if err := a.Put(ctx, Job{EventID: "a", Title: "Compiler Engineer", Vector: testutil.RandUnit(1)}); err != nil {
		t.Fatal(err)
	}
	ce := &countEmbed{inner: e.Embed}
	s := &Service{Profiles: &Profiles{Store: e.Store, Blob: e.Blob, Concepts: testutil.Concepts()}, Archive: a, Embed: ce, Concepts: testutil.Concepts()}
	q := Query{Text: "rust compilers"}
	r1, err := s.Search(ctx, "alice", q)
	if err != nil || r1.Cached {
		t.Fatalf("first: %v %v", r1.Cached, err)
	}
	r2, err := s.Search(ctx, "alice", Query{Text: "  Rust   Compilers "})
	if err != nil || !r2.Cached || ce.n != 1 || r2.IndexVersion != r1.IndexVersion {
		t.Fatalf("repeat: cached %v embeds %d versions %d %d", r2.Cached, ce.n, r1.IndexVersion, r2.IndexVersion)
	}
	// Weights within the same 0.05 step share an entry; another step misses.
	if r, _ := s.Search(ctx, "alice", Query{Text: "rust compilers", Weights: map[string]float64{"practical": 0.21}}); r.Cached {
		t.Fatal("other weights hit")
	}
	if r, _ := s.Search(ctx, "alice", Query{Text: "rust compilers", Weights: map[string]float64{"practical": 0.19}}); !r.Cached {
		t.Fatal("same weight step missed")
	}
	if r, _ := s.Search(ctx, "alice", Query{Text: "rust compilers", Days: 7}); r.Cached {
		t.Fatal("other days hit")
	}
	// A new job moves the archive version.
	if err := a.Put(ctx, Job{EventID: "b", Title: "Rust Engineer", Vector: testutil.RandUnit(2)}); err != nil {
		t.Fatal(err)
	}
	r3, _ := s.Search(ctx, "alice", q)
	if r3.Cached || r3.IndexVersion == r1.IndexVersion || len(r3.Results) != 2 {
		t.Fatalf("after put: cached %v version %d results %d", r3.Cached, r3.IndexVersion, len(r3.Results))
	}
	// A profile change (rules, bar) moves the subscription's index version.
	th := 0.5
	if _, _, err := e.Core.PatchProfile(ctx, "alice", coreInput(th)); err != nil {
		t.Fatal(err)
	}
	if r, _ := s.Search(ctx, "alice", q); r.Cached || r.Bar != 0.5 {
		t.Fatalf("after patch: %v %v", r.Cached, r.Bar)
	}
	if ce.n != 1 {
		t.Fatalf("re-embedded: %d", ce.n)
	}
	// Another owner never reads alice's entry.
	if _, err := e.Core.UploadCV(ctx, "bob", "\\begin{document}x\\end{document}"); err != nil {
		t.Fatal(err)
	}
	if r, _ := s.Search(ctx, "bob", q); r.Cached {
		t.Fatal("bob read alice's cache")
	}
}
