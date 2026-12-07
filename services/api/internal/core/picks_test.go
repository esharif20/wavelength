package core_test

import (
	"encoding/json"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"testing"

	"github.com/esharif20/wavelength/services/api/internal/core"
	"github.com/esharif20/wavelength/services/api/internal/golden"
	"github.com/esharif20/wavelength/services/api/internal/steer"
	"github.com/esharif20/wavelength/services/api/internal/testutil"
	"github.com/esharif20/wavelength/services/api/internal/vec"
)

// pickWorld is a base, three dials with archive stats, 300 jobs near the
// base and a bar at the 60th best CV match.
type pickWorld struct {
	set  *steer.Set
	base []float64
	jobs [][]float64
	bar  float64
}

func newPickWorld(seed uint64) pickWorld {
	sample := randomSample(seed, 400)
	r := rand.New(rand.NewPCG(seed, 99))
	base := sample[0]
	set := steer.NewSet([]steer.Concept{
		{ID: "a", MaxWeight: 0.6, Dir: sample[1]}, {ID: "b", MaxWeight: 0.6, Dir: sample[2]}, {ID: "c", MaxWeight: 0.6, Dir: sample[3]},
	})
	var jobs [][]float64
	var cvs []float64
	for i := 0; i < 300; i++ {
		// Near the base, pulled toward one dial or none.
		j := testutil.Toward(base, 0.55+0.2*r.Float64(), uint64(i)+seed*1000)
		if d := i % 4; d < 3 {
			dir := set.List()[d].Dir
			for k := range j {
				j[k] += 0.15 * r.Float64() * dir[k]
			}
			j, _ = vec.Normalize(j)
		}
		jobs = append(jobs, j)
		cvs = append(cvs, vec.Dot(j, base))
	}
	sort.Float64s(cvs)
	return pickWorld{set: set.WithStats(set.Stats(append(jobs, sample...))), base: base, jobs: jobs, bar: cvs[len(cvs)-60]}
}

// cands are the jobs above the bar at w, as the inbox builds them.
func (pw pickWorld) cands(w map[string]float64) []core.PickCand {
	var out []core.PickCand
	for i, j := range pw.jobs {
		sc, cv, parts := core.JobScore(pw.set, j, pw.base, w)
		if core.Above(sc, cv, pw.bar) {
			out = append(out, core.PickCand{ID: string(rune('A'+i/26)) + string(rune('a'+i%26)), Score: sc, CV: cv, Parts: parts, Tier: i % 2})
		}
	}
	return out
}

func pickIDs(cs []core.PickCand, idx []int) map[string]bool {
	out := map[string]bool{}
	for _, i := range idx {
		out[cs[i].ID] = true
	}
	return out
}

// Radar v2's promise for picks: raising dial a never drops from above the
// bar a job that clears it, and never evicts the job holding b's slot.
func TestRaisingADialKeepsAnotherDialsJobs(t *testing.T) {
	for seed := uint64(1); seed <= 20; seed++ {
		pw := newPickWorld(seed)
		r := rand.New(rand.NewPCG(seed, 5))
		w := map[string]float64{"a": 0.6 * r.Float64(), "b": 0.1 + 0.5*r.Float64()}
		before := pw.cands(w)
		bIDs, _ := core.Reserved(8, w)
		holder := ""
		picks := core.SelectPicks(before, 8, w, nil)
		// b's first slot holder: its best job on its side.
		best := -1.0
		for _, i := range picks {
			if p := before[i].Parts["b"]; p > 0 && before[i].CV+p > best {
				best, holder = before[i].CV+p, before[i].ID
			}
		}
		up := map[string]float64{"a": w["a"] + 0.3, "b": w["b"]}
		after := pw.cands(up)
		in := map[string]bool{}
		for _, c := range after {
			in[c.ID] = true
		}
		for _, c := range before {
			if !in[c.ID] {
				t.Fatalf("seed %d: raising a dropped %s from above the bar", seed, c.ID)
			}
		}
		if slices.Contains(bIDs, "b") && holder != "" && !pickIDs(after, core.SelectPicks(after, 8, up, pickIDs(before, picks)))[holder] {
			t.Fatalf("seed %d: raising a evicted b's job %s", seed, holder)
		}
	}
}

// An unrelated nudge of ±0.05 keeps at least 7 of 8 picks.
func TestNudgeKeepsPicks(t *testing.T) {
	worst := 8
	for seed := uint64(1); seed <= 20; seed++ {
		pw := newPickWorld(seed)
		w := map[string]float64{"a": 0.5, "b": 0.3, "c": 0.2}
		cs := pw.cands(w)
		prev := pickIDs(cs, core.SelectPicks(cs, 8, w, nil))
		for _, dx := range []float64{-0.05, 0.05} {
			w2 := map[string]float64{"a": 0.5, "b": 0.3, "c": 0.2 + dx}
			cs2 := pw.cands(w2)
			now := pickIDs(cs2, core.SelectPicks(cs2, 8, w2, prev))
			kept := 0
			for id := range now {
				if prev[id] {
					kept++
				}
			}
			worst = min(worst, kept)
		}
	}
	if worst < 7 {
		t.Fatalf("a ±0.05 nudge kept only %d of 8 picks", worst)
	}
}

func TestReservedSlots(t *testing.T) {
	ids, slots := core.Reserved(8, map[string]float64{"ml": 0.6, "fe": 0.2, "sec": -0.4, "x": 0})
	if !slices.Equal(ids, []string{"ml", "fe"}) || !slices.Equal(slots, []int{3, 1}) {
		t.Fatalf("%v %v", ids, slots)
	}
	// A dial's slots follow its own weight: raising another leaves them.
	_, s1 := core.Reserved(8, map[string]float64{"ml": 0.5, "fe": 0.1})
	_, s2 := core.Reserved(8, map[string]float64{"ml": 0.5, "fe": 0.4})
	if s1[0] != 2 || s2[0] != 2 {
		t.Fatalf("ml's slots moved with fe: %v %v", s1, s2)
	}
	ids, slots = core.Reserved(8, map[string]float64{"a": 0.1, "b": 0.1, "c": 0.1, "d": 0.1, "e": 0.1, "f": 0.1, "g": 0.1})
	if len(ids) != 6 || slices.Max(slots) != 1 {
		t.Fatalf("seven dials in six reserved slots: %v %v", ids, slots)
	}
}

// The owner's case at the picks: ML at 0.6 keeps its best job picked when
// Frontend rises to 0.6, even with eight stronger frontend jobs.
func TestOwnerCaseMLJobKeepsItsSlot(t *testing.T) {
	cs := []core.PickCand{{ID: "ml-grad", Score: 0.74, CV: 0.70, Parts: map[string]float64{"ml_ai": 0.04}, Tier: 1}}
	for i := 0; i < 8; i++ {
		cs = append(cs, core.PickCand{ID: "fe" + string(rune('0'+i)), Score: 0.80, CV: 0.72, Parts: map[string]float64{"frontend": 0.08}, Tier: 1})
	}
	w := map[string]float64{"ml_ai": 0.6, "frontend": 0.6}
	if !pickIDs(cs, core.SelectPicks(cs, 8, w, nil))["ml-grad"] {
		t.Fatal("ML Graduate lost its slot to frontend jobs")
	}
}

// picksGolden is web/src/test/fixtures/picks.json: web/src/lib/picks.ts
// must pick the same (lib.test.ts). Regenerate with STEER_GOLDEN_UPDATE=1.
type picksGolden struct {
	Cases []picksCase `json:"cases"`
}
type picksCase struct {
	Cands []goldCand         `json:"cands"`
	N     int                `json:"n"`
	W     map[string]float64 `json:"w"`
	Prev  []string           `json:"prev"`
	Picks []int              `json:"picks"`
}
type goldCand struct {
	ID    string             `json:"id"`
	Score float64            `json:"score"`
	CV    float64            `json:"cv"`
	Parts map[string]float64 `json:"parts"`
	Tier  int                `json:"tier"`
}

func TestPicksGoldenForWeb(t *testing.T) {
	var g picksGolden
	for seed := uint64(1); seed <= 4; seed++ {
		pw := newPickWorld(seed)
		w := map[string]float64{"a": 0.1 * float64(seed), "b": 0.6 - 0.1*float64(seed), "c": -0.2}
		cs := pw.cands(w)
		var prev []string
		for i := 0; i < len(cs); i += 7 {
			prev = append(prev, cs[i].ID)
		}
		pv := map[string]bool{}
		for _, id := range prev {
			pv[id] = true
		}
		c := picksCase{N: 8, W: w, Prev: prev, Picks: core.SelectPicks(cs, 8, w, pv)}
		for _, x := range cs {
			c.Cands = append(c.Cands, goldCand{x.ID, x.Score, x.CV, x.Parts, x.Tier})
		}
		g.Cases = append(g.Cases, c)
	}
	path := filepath.Join("..", "..", "..", "..", "web", "src", "test", "fixtures", "picks.json")
	want, _ := json.Marshal(g)
	if os.Getenv("STEER_GOLDEN_UPDATE") != "" {
		if err := os.WriteFile(path, append(want, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := os.ReadFile(path)
	if err != nil || !golden.Close(got, want, 1e-9) {
		t.Fatalf("picks.json missing or stale (run with STEER_GOLDEN_UPDATE=1): %v", err)
	}
}

// fill delivers the reserved slots first: only the dial jobs, best first.
func TestReservedPicksAreTheDialsBest(t *testing.T) {
	cs := []core.PickCand{
		{ID: "top", Score: 0.9, CV: 0.9},
		{ID: "ml1", Score: 0.7, CV: 0.66, Parts: map[string]float64{"ml_ai": 0.04}},
		{ID: "ml2", Score: 0.72, CV: 0.70, Parts: map[string]float64{"ml_ai": 0.02}},
	}
	got := core.ReservedPicks(cs, 2, map[string]float64{"ml_ai": 0.6})
	if len(got) != 1 || cs[got[0]].ID != "ml2" {
		t.Fatalf("reserved %v", got)
	}
}
