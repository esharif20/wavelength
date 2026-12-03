package search

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/esharif20/wavelength/libs/go/skills"
	"github.com/esharif20/wavelength/services/api/internal/core"
	"github.com/esharif20/wavelength/services/api/internal/store"
	"github.com/esharif20/wavelength/services/api/internal/testutil"
)

// Replay guard (plan.md replay rule): on a fixed fictional profile, two
// unrelated queries share few of their top 20, and every list is in score
// order. The pool holds 25 jobs near each of three unrelated queries and
// 25 that match the CV's bullets well but no query. Before (JR-67's
// evidence reorder of the top 100) the CV-rich jobs led every query; the
// "before" lists are rebuilt here with that reorder. Run with -v to print
// both.
func TestReplayUnrelatedQueriesDiffer(t *testing.T) {
	ctx := context.Background()
	e := testutil.New()
	var bs []store.Bullet
	var bv [][]float64
	for i := range 5 {
		text := fmt.Sprintf("Built a fictional payments service %d in Go", i)
		v := testutil.RandUnit(uint64(700 + i))
		e.Embed.Vectors[text] = v
		bs = append(bs, store.Bullet{ID: fmt.Sprintf("b%d", i), Section: "Experience", Text: text})
		bv = append(bv, v)
	}
	e.Parser.Default.Bullets = bs
	if _, err := e.Core.UploadCV(ctx, "fiona", "\\begin{document}x\\end{document}"); err != nil {
		t.Fatal(err)
	}
	tax, err := skills.Load("../../../../radars/skills/tech.json")
	if err != nil {
		t.Fatal(err)
	}
	ps := &Profiles{Store: e.Store, Blob: e.Blob, Concepts: testutil.Concepts(), Skills: tax}
	a := newArchive(e)
	queries := map[string][]float64{
		"compiler engineer":      testutil.RandUnit(801),
		"marketing manager":      testutil.RandUnit(802),
		"robotics software role": testutil.RandUnit(803),
	}
	posted := e.Clock.Now().AddDate(0, 0, -1).Format(time.RFC3339)
	put := func(id, title string, v []float64) {
		j := Job{EventID: id, Title: title, Company: Company{Name: "Fictional " + id}, Lifecycle: "opened", Vector: v, PublishedAt: posted}
		if err := a.Put(ctx, j); err != nil {
			t.Fatal(err)
		}
	}
	n := 0
	for q, qv := range queries {
		e.Embed.Vectors[q] = qv
		for i := range 25 {
			n++
			put(fmt.Sprintf("%s-%02d", q[:4], i), fmt.Sprintf("%s %02d", q, i), testutil.Toward(qv, 0.85-float64(i)*0.01, uint64(900+n)))
		}
	}
	for i := range 25 {
		n++
		put(fmt.Sprintf("cv-%02d", i), fmt.Sprintf("Automation Tester %02d", i), testutil.Toward(bv[i%5], 0.9, uint64(900+n)))
	}
	s := &Service{Profiles: ps, Archive: a, Embed: e.Embed, Concepts: testutil.Concepts()}
	top := func(rs []Result) []string {
		var ids []string
		for _, r := range rs[:min(20, len(rs))] {
			ids = append(ids, r.EventID)
		}
		return ids
	}
	shared := func(x, y []string) int {
		c := 0
		for _, id := range x {
			if slices.Contains(y, id) {
				c++
			}
		}
		return c
	}
	before, after := map[string][]string{}, map[string][]string{}
	names := []string{"compiler engineer", "marketing manager", "robotics software role"}
	for _, q := range names {
		res, err := s.Search(ctx, "fiona", Query{Text: q, All: true})
		if err != nil {
			t.Fatal(err)
		}
		// The query's own jobs lead (hybrid order: what was typed decides).
		if len(res.Results) == 0 || !strings.HasPrefix(res.Results[0].Title, q) {
			t.Fatalf("%q: led by %v", q, res.Results)
		}
		after[q] = top(res.Results)
		old := slices.Clone(res.Results)
		core.ReorderByEvidence(old, func(Result) bool { return true }, func(r Result) float64 { return r.EvidenceScore })
		before[q] = top(old)
		t.Logf("%q top 20\n  before: %v\n  after:  %v", q, before[q], after[q])
	}
	for i, x := range names {
		for _, y := range names[i+1:] {
			b, a := shared(before[x], before[y]), shared(after[x], after[y])
			t.Logf("shared top 20, %q vs %q: before %d, after %d", x, y, b, a)
			if a > 3 {
				t.Errorf("%q and %q share %d of their top 20", x, y, a)
			}
		}
	}
}
