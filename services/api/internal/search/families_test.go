package search

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/testutil"
	"github.com/esharif20/wavelength/services/api/internal/vec"
)

// familyJobs are n jobs of each title, their title vectors near the
// group's direction.
func familyJobs(tv map[string][]float32, dir []float64, seed uint64, n int, titles ...string) []Job {
	var out []Job
	for k, title := range titles {
		v := testutil.Toward(dir, 0.97, seed+uint64(k))
		u, _ := vec.Normalize(v)
		f := make([]float32, len(u))
		for i, x := range u {
			f[i] = float32(x)
		}
		tv[titleKey(title)] = f
		for i := 0; i < n; i++ {
			out = append(out, Job{EventID: fmt.Sprintf("%s-%d", title, i), Title: title})
		}
	}
	return out
}

func TestTitleCore(t *testing.T) {
	for in, want := range map[string]string{
		"Senior AI Engineer, Agents (London)":     "ai engineer",
		"Graduate Software Engineer - Payments":   "software engineer",
		"Forward Deployed Engineer | Palantir UK": "forward deployed engineer",
		"Product Manager":                         "product manager",
	} {
		if got := titleCore(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

// Titles cluster into families named by their commonest role; a role new
// to the archive gets its own family the next day and is emerging, and
// a query maps to its family.
func TestFamiliesLearnAndEmerge(t *testing.T) {
	tv := map[string][]float32{}
	ai, chef, quantum := testutil.RandUnit(1), testutil.RandUnit(2), testutil.RandUnit(3)
	var jobs []Job
	for i := 0; i < 60; i++ {
		jobs = append(jobs, familyJobs(tv, ai, uint64(100+i), 1, fmt.Sprintf("AI Engineer %d", i))...)
	}
	jobs = append(jobs, familyJobs(tv, ai, 500, 5, "Senior AI Engineer, Agents", "AI Engineer")...)
	for i := 0; i < 60; i++ {
		jobs = append(jobs, familyJobs(tv, chef, uint64(1000+i), 1, fmt.Sprintf("Sous Chef %d", i))...)
	}
	jobs = append(jobs, familyJobs(tv, chef, 2000, 6, "Head Chef")...)
	d1 := makeFamilies(jobs, tv, nil, "2026-12-04")
	if len(d1.Families) < 2 {
		t.Fatalf("%d families", len(d1.Families))
	}
	names := map[string]bool{}
	for _, f := range d1.Families {
		names[f.Name] = true
		if f.Emerging("2026-12-04") {
			t.Errorf("first day's family %q emerging", f.Name)
		}
	}
	if !names["ai engineer"] || !names["head chef"] {
		t.Errorf("names %v, want ai engineer and head chef", names)
	}
	// Next day: quantum engineers arrive, far from both families.
	jobs = append(jobs, familyJobs(tv, quantum, 3000, 5, "Quantum Engineer")...)
	jobs = append(jobs, familyJobs(tv, quantum, 3001, 2, "Quantum Algorithms Engineer", "Quantum Physicist")...)
	d2 := makeFamilies(jobs, tv, d1, "2026-12-05")
	rf := &roleFamilies{f: d2}
	var em []string
	for _, f := range rf.emerging() {
		em = append(em, f.Name)
	}
	if len(em) != 1 || em[0] != "quantum engineer" {
		t.Errorf("emerging %v, want quantum engineer", em)
	}
	// Ids carry over: the AI family keeps its id.
	f1, _, _ := (&roleFamilies{f: d1}).nearest(ai)
	f2, cos, ok := rf.nearest(ai)
	if !ok || f1.ID != f2.ID || cos < familyMatch || len(f2.Sizes) != 2 {
		t.Errorf("ai family %d -> %d, cos %.2f, sizes %v", f1.ID, f2.ID, cos, f2.Sizes)
	}
}

// The packer writes families once a day.
func TestWriteFamiliesOncePerDay(t *testing.T) {
	ctx := context.Background()
	e := testutil.New()
	a := newArchive(e)
	for i := 0; i < 30; i++ {
		if err := a.Put(ctx, Job{EventID: fmt.Sprintf("j%d", i), Title: fmt.Sprintf("Engineer %d", i%10), Vector: testutil.RandUnit(uint64(i))}); err != nil {
			t.Fatal(err)
		}
	}
	if _, ran, err := a.WriteFamilies(ctx, e.Clock.Now()); err != nil || ran {
		t.Fatalf("no title vectors: ran %v err %v", ran, err)
	}
	if _, _, err := a.WriteTitleVectors(ctx, &testutil.Embedder{}, time.Minute); err != nil {
		t.Fatal(err)
	}
	n, ran, err := a.WriteFamilies(ctx, e.Clock.Now())
	if err != nil || !ran || n == 0 {
		t.Fatalf("first: %d %v %v", n, ran, err)
	}
	if _, ran, _ := a.WriteFamilies(ctx, e.Clock.Now()); ran {
		t.Fatal("ran twice in a day")
	}
	f, err := a.ReadFamilies(ctx)
	if err != nil || f == nil || len(f.Families) != n {
		t.Fatalf("read %v %v", f, err)
	}
}
