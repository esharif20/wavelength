package search

import (
	"context"
	"fmt"
	"testing"

	"github.com/esharif20/wavelength/libs/go/skills"
	"github.com/esharif20/wavelength/services/api/internal/store"
	"github.com/esharif20/wavelength/services/api/internal/testutil"
	"github.com/esharif20/wavelength/services/api/internal/vec"
)

// JR-67: the best shown jobs are ordered by evidence (the mean of the 3
// CV bullets matching each best), not by the profile score; scores do not
// change. A sits on the profile vector (the mean of six bullets) and
// scores higher; B is close to three of the bullets and comes first, with
// those three as its evidence.
func TestSearchOrdersByEvidence(t *testing.T) {
	ctx := context.Background()
	e := testutil.New()
	var bs []store.Bullet
	var bv [][]float64
	langs := []string{"Go", "Rust", "Python", "Java", "Kotlin"}
	for i := range 6 {
		// b0..b4 name a tech skill; b5 (a degree line) names none.
		text := "First class degree, captain of the rowing club"
		if i < 5 {
			text = fmt.Sprintf("Built service %d in %s", i, langs[i])
		}
		v := testutil.RandUnit(uint64(500 + i))
		e.Embed.Vectors[text] = v
		section := "Experience"
		if i == 5 {
			section = "Education"
		}
		bs = append(bs, store.Bullet{ID: fmt.Sprintf("b%d", i), Section: section, Text: text})
		bv = append(bv, v)
	}
	e.Parser.Default.Bullets = bs
	if _, err := e.Core.UploadCV(ctx, "alice", "\\begin{document}x\\end{document}"); err != nil {
		t.Fatal(err)
	}
	tax, err := skills.Load("../../../../radars/skills/tech.json")
	if err != nil {
		t.Fatal(err)
	}
	ps := &Profiles{Store: e.Store, Blob: e.Blob, Concepts: testutil.Concepts(), Skills: tax}
	v, err := ps.Load(ctx, "alice")
	if err != nil || len(v.BulletVecs) != 6 {
		t.Fatalf("%d bullets %v", len(v.BulletVecs), err)
	}
	sum := make([]float64, vec.Dim)
	for _, b := range bv[:3] {
		for i := range sum {
			sum[i] += b[i]
		}
	}
	near3, _ := vec.Normalize(sum)
	a := newArchive(e)
	for _, j := range []Job{
		{EventID: "A", Title: "Software Engineer A", Vector: testutil.Toward(v.Vector, 0.9, 61)},
		{EventID: "B", Title: "Software Engineer B", Vector: near3},
		// The degree line's own vector: it names no skill, so it is never
		// evidence, even for the job it matches best.
		{EventID: "C", Title: "Software Engineer C", Vector: bv[5]},
	} {
		if err := a.Put(ctx, j); err != nil {
			t.Fatal(err)
		}
	}
	e.Embed.Vectors["q"] = v.Vector
	s := &Service{Profiles: ps, Archive: a, Embed: e.Embed, Concepts: testutil.Concepts()}
	res, err := s.Search(ctx, "alice", Query{Text: "q"})
	for _, r := range res.Results {
		for _, b := range r.Evidence {
			if b.BulletID == "b5" {
				t.Fatalf("%s: a bullet naming no skill is evidence", r.EventID)
			}
		}
	}
	var keep []Result
	for _, r := range res.Results {
		if r.EventID != "C" {
			keep = append(keep, r)
		}
	}
	res.Results = keep
	if err != nil || len(res.Results) != 2 {
		t.Fatalf("%+v %v", res.Results, err)
	}
	first, second := res.Results[0], res.Results[1]
	if first.EventID != "B" || first.Score >= second.Score || first.EvidenceScore <= second.EvidenceScore {
		t.Fatalf("order %s (score %v ev %v), %s (score %v ev %v)", first.EventID, first.Score, first.EvidenceScore, second.EventID, second.Score, second.EvidenceScore)
	}
	got := map[string]bool{}
	for _, b := range first.Evidence {
		got[b.BulletID] = true
	}
	if len(first.Evidence) != 3 || !got["b0"] || !got["b1"] || !got["b2"] {
		t.Fatalf("evidence %+v", first.Evidence)
	}
}
