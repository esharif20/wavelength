package search

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/testutil"
)

// replayJobs is a fixed fictional archive: 40 postings over 20 arrival
// days, some posted long before they arrived, some with zero dates, some
// senior (removed by the default rules), some junk titles.
func replayJobs(q []float64, now time.Time) []struct {
	arrive int
	j      Job
} {
	titles := []string{"Graduate Software Engineer", "Junior Backend Developer", "Staff Platform Engineer", "Full-time", "Data Engineer", "Senior ML Engineer", "Graduate Data Analyst", "Junior Rust Developer"}
	var out []struct {
		arrive int
		j      Job
	}
	for i := 0; i < 40; i++ {
		arrive := i % 20
		posted := now.Add(-time.Duration(arrive+(i%5)*6) * 24 * time.Hour).Format(time.RFC3339)
		if i%9 == 0 {
			posted = "0001-01-01T00:00:00Z"
		}
		title := titles[i%len(titles)]
		attrs := map[string]string{"seniority": "junior"}
		if strings.HasPrefix(title, "Staff") || strings.HasPrefix(title, "Senior") {
			attrs["seniority"] = "senior"
		}
		out = append(out, struct {
			arrive int
			j      Job
		}{arrive, Job{EventID: fmt.Sprintf("j%02d", i), Title: title, PublishedAt: posted, Attrs: attrs,
			Vector: testutil.Toward(q, 0.55+float64((i*7)%40)/100, uint64(100+i))}})
	}
	return out
}

// TestReplayDiffJR44 prints the top 20 before and after JR-44 for the
// fictional profile (run with -v for the ready line's replay diff).
func TestReplayDiffJR44(t *testing.T) {
	ctx := context.Background()
	e := testutil.New()
	if _, err := e.Core.UploadCV(ctx, "alice", "\\begin{document}x\\end{document}"); err != nil {
		t.Fatal(err)
	}
	q := testutil.RandUnit(42)
	e.Embed.Vectors["graduate software engineer"] = q
	a := newArchive(e)
	start := e.Clock.Now()
	jobs := replayJobs(q, start.Add(20*24*time.Hour))
	for d := 19; d >= 0; d-- {
		for _, x := range jobs {
			if x.arrive == d {
				if err := a.Put(ctx, x.j); err != nil {
					t.Fatal(err)
				}
			}
		}
		e.Clock.Add(24 * time.Hour)
	}
	s := &Service{Profiles: &Profiles{Store: e.Store, Blob: e.Blob, Concepts: testutil.Concepts()}, Archive: a, Embed: e.Embed, Concepts: testutil.Concepts()}
	v, err := s.Profiles.Load(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	// Before: 7 arrival days, every outcome listed, score order.
	recent, err := a.Recent(ctx, 7)
	if err != nil {
		t.Fatal(err)
	}
	before := Rank(recent, q, v.Sub.Threshold, v.Sub.Rules)
	after, err := s.Search(ctx, "alice", Query{Text: "graduate software engineer"})
	if err != nil {
		t.Fatal(err)
	}
	line := func(rs []Result) string {
		var b []string
		for i, r := range rs {
			if i == 20 {
				break
			}
			b = append(b, fmt.Sprintf("%s(%.2f,%s)", r.EventID, r.Score, r.Outcome))
		}
		return strings.Join(b, " ")
	}
	t.Logf("before top20: %s", line(before))
	t.Logf("after  top20: %s", line(after.Results))
	removed := 0
	for _, r := range before {
		if r.Outcome == OutcomeRemoved || JunkTitle(r.Title) {
			removed++
		}
	}
	t.Logf("counts before: shown %d (removed or junk %d); after: shown %d, older %d, hidden %d",
		len(before), removed, len(after.Results), len(after.Older), after.Hidden)
	for _, r := range after.Results {
		if r.Outcome == OutcomeRemoved || JunkTitle(r.Title) || r.Posted == PostedOld {
			t.Fatalf("after lists %+v", r)
		}
	}
}

// TestReplayDiffJR51 prints the top 20 with no role types and with the
// owner's choice (graduate only), plus counts per role type.
func TestReplayDiffJR51(t *testing.T) {
	ctx := context.Background()
	e := testutil.New()
	if _, err := e.Core.UploadCV(ctx, "alice", "\\begin{document}x\\end{document}"); err != nil {
		t.Fatal(err)
	}
	q := testutil.RandUnit(42)
	e.Embed.Vectors["graduate software engineer"] = q
	a := newArchive(e)
	jobs := replayJobs(q, e.Clock.Now().Add(20*24*time.Hour))
	for d := 19; d >= 0; d-- {
		for _, x := range jobs {
			if x.arrive == d {
				if err := a.Put(ctx, x.j); err != nil {
					t.Fatal(err)
				}
			}
		}
		e.Clock.Add(24 * time.Hour)
	}
	s := &Service{Profiles: &Profiles{Store: e.Store, Blob: e.Blob, Concepts: testutil.Concepts()}, Archive: a, Embed: e.Embed, Concepts: testutil.Concepts()}
	none, grad := []string{}, []string{"graduate"}
	before, err := s.Search(ctx, "alice", Query{Text: "graduate software engineer", RoleTypes: &none})
	if err != nil {
		t.Fatal(err)
	}
	after, err := s.Search(ctx, "alice", Query{Text: "graduate software engineer", RoleTypes: &grad})
	if err != nil {
		t.Fatal(err)
	}
	counts := map[string]int{}
	for _, r := range before.Results {
		counts[WithRole(r.Title, map[string]string{"seniority": "junior"})["role_type"]]++
	}
	line := func(rs []Result) string {
		var b []string
		for i, r := range rs {
			if i == 20 {
				break
			}
			b = append(b, fmt.Sprintf("%s(%.2f)", r.EventID, r.Score))
		}
		return strings.Join(b, " ")
	}
	t.Logf("no role types top20: %s", line(before.Results))
	t.Logf("graduate     top20: %s", line(after.Results))
	t.Logf("counts: shown %d -> %d, hidden %d -> %d; by role type (30d, before) %v", len(before.Results), len(after.Results), before.Hidden, after.Hidden, counts)
	for _, r := range after.Results {
		if !strings.Contains(r.Title, "Graduate") {
			t.Fatalf("graduate list shows %q", r.Title)
		}
	}
}
