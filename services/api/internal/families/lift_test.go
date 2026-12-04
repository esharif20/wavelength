package families

import (
	"testing"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/search"
)

func TestSkillsRankByLiftNotFrequency(t *testing.T) {
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	mk := func(skills ...string) search.Job {
		return search.Job{Skills: skills, PublishedAt: now.Add(-48 * time.Hour).Format(time.RFC3339)}
	}
	var group, all []search.Job
	for i := 0; i < 10; i++ { // every family job names Python; 6 name Kubernetes
		sk := []string{"Python"}
		if i < 6 {
			sk = append(sk, "Kubernetes")
		}
		group = append(group, mk(sk...))
	}
	all = append(all, group...)
	for i := 0; i < 90; i++ { // the rest of the market: Python is everywhere, Kubernetes is not
		all = append(all, mk("Python"))
	}
	cs, _, _ := skillCounts(group, baseRates(all), now)
	if len(cs) != 2 || cs[0].skill != "Kubernetes" {
		t.Fatalf("lift should put Kubernetes first, got %+v", cs)
	}
}

func TestMergeCatchAllJoinsNearestFamily(t *testing.T) {
	v := func(x, y float64) []float64 { return []float64{x, y} }
	byName := map[string][]search.Job{
		"ML Engineer":   {{EventID: "m1", Vector: v(1, 0)}, {EventID: "m2", Vector: v(0.9, 0.1)}},
		"Data Engineer": {{EventID: "d1", Vector: v(0, 1)}},
		"Engineer":      {{EventID: "x1", Vector: v(0.95, 0.05)}, {EventID: "x2", Vector: v(0.05, 0.95)}, {EventID: "x3"}},
	}
	order := mergeCatchAll(byName, []string{"ML Engineer", "Data Engineer", "Engineer"})
	if len(order) != 2 {
		t.Fatalf("order %v", order)
	}
	if _, ok := byName["Engineer"]; ok {
		t.Error("the catch-all family is still there")
	}
	if len(byName["ML Engineer"]) != 3 || len(byName["Data Engineer"]) != 2 {
		t.Errorf("ML %d, Data %d (x3 has no vector and is dropped)", len(byName["ML Engineer"]), len(byName["Data Engineer"]))
	}
}
