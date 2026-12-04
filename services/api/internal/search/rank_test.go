package search

import (
	"fmt"
	"testing"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/store"
	"github.com/esharif20/wavelength/services/api/internal/testutil"
	"github.com/esharif20/wavelength/services/api/internal/verdict"
)

// scoreAll and kthScored give the order, the duplicates kept and the bar
// that RankJudged, dedupeResults and kthBest give, with or without a memo.
func TestScoreAllMatchesRankDedupeBar(t *testing.T) {
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	q := testutil.RandUnit(1)
	var jobs []Job
	for i := 0; i < 60; i++ {
		j := Job{EventID: fmt.Sprintf("j%d", i), Title: fmt.Sprintf("Engineer %d", i%40), Company: Company{Name: fmt.Sprintf("Co %d", i%7)},
			URL: fmt.Sprintf("https://x.example/%d", i%45), Vector: testutil.Toward(q, 0.3+float64(i%10)/20, uint64(i)),
			ArrivedAt: now.Add(-time.Duration(i) * time.Hour)}
		if i%3 == 0 {
			j.PublishedAt = now.Add(-time.Duration(i) * 24 * time.Hour).Format(time.RFC3339)
		}
		if i%11 == 0 {
			j.Lifecycle = "closed"
		}
		if i%5 == 0 {
			j.Title = "Senior " + j.Title
			j.Attrs = map[string]string{"seniority": "senior"}
		}
		jobs = append(jobs, j)
	}
	vj := verdict.WithGate(&store.Rules{SeniorityMax: "mid"}, nil)
	old := dedupeResults(RankJudged(jobs, q, 0, vj), now)
	oldBar, oldN := kthBest(old, jobs, 5, now)
	lx := NewLexicon(jobs)
	for _, memo := range []*verdictMemo{nil, {m: map[memoKey]*verdict.Verdict{}}} {
		for pass := 0; pass < 2; pass++ {
			got := scoreAll(jobs, q, vj, memo, now, lx)
			if len(got) != len(old) {
				t.Fatalf("%d kept, want %d", len(got), len(old))
			}
			for n := range got {
				j := jobs[got[n].i]
				if j.EventID != old[n].EventID || got[n].score != old[n].Score || got[n].v.Show != (old[n].Outcome != OutcomeRemoved) {
					t.Fatalf("at %d: %s %.4f, want %s %.4f", n, j.EventID, got[n].score, old[n].EventID, old[n].Score)
				}
			}
			if bar, n := kthScored(got, jobs, 5, now); bar != oldBar || n != oldN {
				t.Fatalf("bar %.4f/%d, want %.4f/%d", bar, n, oldBar, oldN)
			}
		}
	}
}
