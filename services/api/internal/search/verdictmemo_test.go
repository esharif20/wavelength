package search

import (
	"context"
	"testing"

	"github.com/esharif20/wavelength/services/api/internal/testutil"
)

// Two searches under the same rules share one memo of verdicts, whatever
// their text; other dials get their own; outcomes match judging afresh.
func TestVerdictMemoIsSharedAcrossQueries(t *testing.T) {
	ctx := context.Background()
	e := testutil.New()
	if _, err := e.Core.UploadCV(ctx, "alice", "\\begin{document}x\\end{document}"); err != nil {
		t.Fatal(err)
	}
	q := testutil.RandUnit(42)
	e.Embed.Vectors["compiler engineer"], e.Embed.Vectors["staff engineer"] = q, testutil.RandUnit(43)
	a := newArchive(e)
	for _, j := range []Job{
		{EventID: "hit", Title: "Compiler Engineer", Vector: testutil.Toward(q, 0.9, 5), Attrs: map[string]string{"seniority": "junior"}},
		{EventID: "senior", Title: "Staff Compiler Engineer", Vector: testutil.Toward(q, 0.9, 6), Attrs: map[string]string{"seniority": "senior"}},
	} {
		if err := a.Put(ctx, j); err != nil {
			t.Fatal(err)
		}
	}
	s := &Service{Profiles: &Profiles{Store: e.Store, Blob: e.Blob, Concepts: testutil.Concepts()}, Archive: a, Embed: e.Embed, Concepts: testutil.Concepts()}
	first, err := s.Search(ctx, "alice", Query{Text: "compiler engineer", All: true})
	if err != nil {
		t.Fatal(err)
	}
	v, _ := s.Profiles.Load(ctx, "alice")
	jobs, _ := a.Recent(ctx, RecentDays)
	lx := s.lexicon(jobs, a.Version())
	m := s.verdictMemo(v, Query{Text: "anything"}, v.Sub.Rules, lx)
	held := len(m.m)
	for _, v := range m.byPos {
		if v != nil {
			held++
		}
	}
	if held != 2 {
		t.Fatalf("memo holds %d verdicts, want 2", held)
	}
	if _, err := s.Search(ctx, "alice", Query{Text: "staff engineer", All: true}); err != nil {
		t.Fatal(err)
	}
	if m2 := s.verdictMemo(v, Query{Text: "other"}, v.Sub.Rules, lx); m2 != m {
		t.Fatal("same rules, new memo")
	}
	if s.verdictMemo(v, Query{Weights: map[string]float64{"practical": 0.5}}, v.Sub.Rules, lx) == m {
		t.Fatal("other dials shared the memo")
	}
	fresh := RankJudged(jobs, q, 0, JudgeFor(v, nil, nil, v.Sub.Rules, s.Hide))
	out := map[string]string{}
	for _, r := range fresh {
		out[r.EventID] = r.Outcome + r.Rule
	}
	for _, r := range first.Results {
		if r.Rule != "" && out[r.EventID] != r.Outcome+r.Rule {
			t.Errorf("%s: memo %s%s, fresh %s", r.EventID, r.Outcome, r.Rule, out[r.EventID])
		}
	}
}
