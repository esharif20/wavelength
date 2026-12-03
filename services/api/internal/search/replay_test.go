package search

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/store"
	"github.com/esharif20/wavelength/services/api/internal/testutil"
)

// TestReplayDiffRetagJunk is the replay for the ready line: a fictional
// profile (seniority_max mid) searching a fixed archive whose tags predate
// JR-35 ("Senior ..." stored as junior) and which holds location-only and
// category-only titles. It logs the top 20 titles and counts; it asserts
// only that neither kind reaches the results.
func TestReplayDiffRetagJunk(t *testing.T) {
	ctx := context.Background()
	e := testutil.New()
	if _, err := e.Core.UploadCV(ctx, "alice", "\\begin{document}x\\end{document}"); err != nil {
		t.Fatal(err)
	}
	ps := &Profiles{Store: e.Store, Blob: e.Blob, Concepts: testutil.Concepts()}
	v, err := ps.Load(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	sub := v.Sub
	sub.Rules = &store.Rules{SeniorityMax: "mid"}
	if err := e.Store.UpdateSubscription(ctx, sub); err != nil {
		t.Fatal(err)
	}
	q := testutil.RandUnit(4242)
	e.Embed.Vectors["machine learning"] = q
	a := &Archive{Blob: e.Blob, Lister: MemLister{Mem: e.Blob}, Now: e.Clock.Now}
	titles := []string{
		"Senior Machine Learning Engineer", "Senior AI Engineer", "Senior Data Scientist", "Staff ML Engineer",
		"Remote (EU)", "Multiple Roles", "LegalTech", "Fintech", "Remote - UK",
		"Machine Learning Engineer", "Graduate ML Engineer", "Data Engineer", "Junior Data Scientist",
		"ML Platform Engineer", "Research Engineer", "AI Engineer", "Backend Engineer", "Software Engineer, ML",
		"Applied Scientist", "Analytics Engineer", "Platform Engineer", "Inference Engineer", "Data Analyst",
		"MLOps Engineer", "Computer Vision Engineer", "NLP Engineer", "Robotics Engineer", "Quant Developer",
	}
	for i, title := range titles {
		j := Job{EventID: fmt.Sprintf("j%02d", i), Title: title, Lifecycle: "opened",
			PublishedAt: e.Clock.Now().Add(-time.Duration(i) * time.Hour).Format(time.RFC3339),
			Attrs:       map[string]string{"seniority": "junior", "field": "ml"},
			Vector:      testutil.Toward(q, 0.95-float64(i)*0.01, uint64(500+i))}
		if err := a.Put(ctx, j); err != nil {
			t.Fatal(err)
		}
	}
	s := &Service{Profiles: ps, Archive: a, Embed: e.Embed, Concepts: testutil.Concepts()}
	res, err := s.Search(ctx, "alice", Query{Text: "machine learning"})
	if err != nil {
		t.Fatal(err)
	}
	var top []string
	senior, junk := 0, 0
	for i, r := range res.Results {
		if i < 20 {
			top = append(top, r.Title)
		}
		if strings.HasPrefix(r.Title, "Senior") || strings.HasPrefix(r.Title, "Staff") {
			senior++
		}
		if JunkTitle(r.Title) || r.Title == "Remote (EU)" || r.Title == "Multiple Roles" || r.Title == "LegalTech" || r.Title == "Fintech" || r.Title == "Remote - UK" {
			junk++
		}
	}
	t.Logf("REPLAY results %d (senior %d, junk %d); top 20: %s", len(res.Results), senior, junk, strings.Join(top, "; "))
	if senior != 0 || junk != 0 {
		t.Errorf("senior %d and junk %d titles reached the results", senior, junk)
	}
}
