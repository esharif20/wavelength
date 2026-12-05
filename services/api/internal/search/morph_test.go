package search

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/esharif20/wavelength/services/api/internal/testutil"
)

// morphJobs is a fictional archive: AI Engineer titles and Engineering
// Manager titles about the same thing (close vectors), Product Manager and
// Production Operator titles about different things, and a few Engine
// Programmer titles close to the engineers but rarer.
func morphJobs() ([]Job, []float64) {
	eng, prod, plant, other := testutil.RandUnit(1), testutil.RandUnit(2), testutil.RandUnit(3), testutil.RandUnit(4)
	var jobs []Job
	add := func(n int, title string, dir []float64, seed uint64) {
		for i := 0; i < n; i++ {
			jobs = append(jobs, Job{EventID: fmt.Sprintf("%s-%d", strings.ReplaceAll(strings.ToLower(title), " ", "-"), i), Title: title,
				Vector: testutil.Toward(dir, 0.95, seed+uint64(i))})
		}
	}
	add(8, "AI Engineer", eng, 100)
	add(6, "Engineering Manager", eng, 200)
	add(6, "Product Manager", prod, 300)
	add(6, "Production Operator", plant, 400)
	add(5, "Engine Programmer", eng, 500)
	// AI titles of other roles, close to the query in vector.
	add(6, "AI Expert", eng, 600)
	add(10, "Support Associate", other, 700)
	return jobs, eng
}

// Word families come from the archive: a word and a longer form of it
// whose titles are about the same thing are one word; a longer form about
// something else, or a rarer shorter word, is not.
func TestLexiconWordFamilies(t *testing.T) {
	jobs, _ := morphJobs()
	lx := NewLexicon(jobs)
	for w, want := range map[string]string{
		"engineering": "engineering engineer",
		"engineer":    "engineer engineering",
		"product":     "product",
		"production":  "production",
		"manager":     "manager",
		"ai":          "ai",
	} {
		if got := strings.Join(lx.forms(w), " "); got != want {
			t.Errorf("forms(%q) = %q, want %q", w, got, want)
		}
	}
	if df := lx.family("engineering").df; df != 14 {
		t.Errorf("engineering family in %d titles, want 14", df)
	}
}

// "ai engineering" reads both words as the role (engineering's family
// holds engineer) and finds AI Engineer titles first: before, it gated on
// whichever of ai and engineering more titles used.
func TestEngineeringFindsEngineers(t *testing.T) {
	jobs, q := morphJobs()
	lx := NewLexicon(jobs)
	p := lx.Read("ai engineering")
	if p.Role != "ai engineering" {
		t.Fatalf("role %q, want ai engineering", p.Role)
	}
	ids, _, related := lx.Retrieve(p, q)
	n := 0
	for _, id := range ids[:10] {
		if strings.HasPrefix(id, "ai-engineer-") {
			n++
		}
	}
	// The vector rank is fused in, so an Engineering Manager may pass one;
	// lexically, both words beat either one.
	if n < 7 || !strings.HasPrefix(ids[0], "ai-engineer-") {
		t.Errorf("top 10 %v, want the AI Engineer titles leading", ids[:10])
	}
	bm := lx.lexScorer(p)
	at := func(id string) int { return lx.pos[id] }
	if ai, mgr, expert := bm(at("ai-engineer-0")), bm(at("engineering-manager-0")), bm(at("ai-expert-0")); !(ai > mgr && mgr > 0 && ai > expert) {
		t.Errorf("bm25 ai engineer %.2f, engineering manager %.2f, ai expert %.2f", ai, mgr, expert)
	}
	if m, ok := related["ai-engineer-0"]; !ok || strings.Join(m, " ") != "ai engineer" {
		t.Errorf("ai-engineer-0 related %v %v, want matched ai engineer", ok, m)
	}
	// The archive is smaller than relatedTop, so every job is related by
	// vector; a support associate's title still holds no role word.
	if m := related["support-associate-0"]; len(m) != 0 {
		t.Errorf("support associate matched %v", m)
	}
	if !slices.ContainsFunc(p.Chips(), func(c Chip) bool {
		return c.Kind == KindRole && c.Value == "ai engineering" && c.Source == SourceInferred
	}) {
		t.Errorf("chips %+v, want an inferred role chip", p.Chips())
	}
	// Dropped, the role gates nothing.
	if _, _, rel := lx.Retrieve(p.Adjust([]string{KindRole}, nil), q); rel != nil {
		t.Error("dropped role still gates")
	}
}
