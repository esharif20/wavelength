package steer

import (
	"encoding/json"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"testing"

	"github.com/esharif20/wavelength/services/api/internal/golden"
	"github.com/esharif20/wavelength/services/api/internal/vec"
)

// additiveSet is a curated pair and one own spoke at gain 1.3, with stats
// from 400 random jobs.
func additiveSet(r *rand.Rand) (*Set, [][]float64) {
	own := randUnit(r)
	for i := range own {
		own[i] *= 1.3
	}
	s := NewSet([]Concept{
		{ID: "frontend", MaxWeight: 0.6, Dir: randUnit(r)},
		{ID: "ml_ai", MaxWeight: 0.6, Dir: randUnit(r)},
		{ID: "own", MaxWeight: 0.5, Dir: own, Additive: true, Gain: 1.3},
	})
	jobs := make([][]float64, 400)
	for i := range jobs {
		jobs[i] = randUnit(r)
	}
	return s.WithStats(s.Stats(jobs)), jobs
}

func randWeights(r *rand.Rand) map[string]float64 {
	return map[string]float64{"frontend": r.Float64()*1.2 - 0.6, "ml_ai": r.Float64()*1.2 - 0.6, "own": r.Float64() - 0.5}
}

// The parts add to the score, and the web's maths from dots (Rescore)
// gives the same score.
func TestAdditiveScoreAddsAndMatchesDots(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	s, jobs := additiveSet(r)
	base := randUnit(r)
	sub := s.SubDots(base)
	for i := 0; i < 200; i++ {
		e, w := jobs[i], randWeights(r)
		score, parts := s.Score(e, base, w)
		sum := 0.0
		for _, x := range parts {
			sum += x
		}
		if math.Abs(sum-score) > 1e-12 {
			t.Fatalf("parts %v add to %v, score %v", parts, sum, score)
		}
		if got := Rescore(s.IDs(), sub, s.EventDots(e, base), w); math.Abs(got-score) > 1e-12 {
			t.Fatalf("rescore %v, score %v", got, score)
		}
	}
}

// Radar v2's promise: raising a dial never lowers a job's score; a
// lowered dial moves only jobs on its concept side; a dial at 0 adds
// nothing.
func TestAdditiveDialsOnlyAdd(t *testing.T) {
	r := rand.New(rand.NewPCG(5, 6))
	s, jobs := additiveSet(r)
	base := randUnit(r)
	for i := 0; i < 2000; i++ {
		e, w := jobs[i%len(jobs)], randWeights(r)
		id := []string{"frontend", "ml_ai", "own"}[i%3]
		before, _ := s.Score(e, base, w)
		up := map[string]float64{}
		for k, v := range w {
			up[k] = v
		}
		up[id] += r.Float64() * 0.3
		after, _ := s.Score(e, base, up)
		if after < before-1e-12 {
			t.Fatalf("raising %s lowered %v -> %v", id, before, after)
		}
		c := s.list[s.byID[id]]
		side := (vec.Dot(e, c.Dir)/c.gain()-s.stats[id].Mu)/s.stats[id].Sigma > 0
		if !side && math.Abs(after-before) > 1e-12 {
			t.Fatalf("%s moved a job off its side: %v -> %v", id, before, after)
		}
	}
	e := jobs[0]
	cos, _ := s.Score(e, base, nil)
	if want := vec.Dot(e, base); math.Abs(cos-want) > 1e-12 {
		t.Fatalf("no dials: %v, want cos %v", cos, want)
	}
}

// A Stretch preview from dots is exact: rebasing to a new Stretch equals
// a Set built at it.
func TestAdditiveRebaseIsExact(t *testing.T) {
	r := rand.New(rand.NewPCG(7, 8))
	s, jobs := additiveSet(r)
	base := randUnit(r)
	unit := s.list[2].Dir
	k := 1.7 / 1.3
	scaled := make([]float64, len(unit))
	for i, x := range unit {
		scaled[i] = x * k
	}
	s2 := NewSet([]Concept{s.list[0], s.list[1], {ID: "own", MaxWeight: 0.5, Dir: scaled, Additive: true, Gain: 1.7}}).WithStats(s.stats)
	w := map[string]float64{"frontend": 0.2, "ml_ai": 0.4, "own": 0.5}
	for _, e := range jobs[:50] {
		sub, ev := Rebase(s.SubDots(base), MixDots{Stretch: 0.3}, s.EventDots(e, base), 0.7)
		want, _ := s2.Score(e, base, w)
		if got := Rescore(s.IDs(), sub, ev, w); math.Abs(got-want) > 1e-12 {
			t.Fatalf("rebased %v, want %v", got, want)
		}
	}
}

func TestStatsMedianAndSpread(t *testing.T) {
	d := make([]float64, vec.Dim)
	d[0] = 1
	s := NewSet([]Concept{{ID: "c", Dir: d}})
	var vs [][]float64
	for _, x := range []float64{0, 0.1, 0.2, 0.3, 0.4} {
		v := make([]float64, vec.Dim)
		v[0] = x
		vs = append(vs, v)
	}
	st := s.Stats(vs)["c"]
	if math.Abs(st.Mu-0.2) > 1e-12 || math.Abs(st.Sigma-0.2/1.349) > 1e-12 {
		t.Fatalf("stat %+v", st)
	}
}

// additiveGolden is web/src/test/fixtures/steer_additive.json: the web's
// rescore must give these scores within 1e-6 (lib.test.ts). Regenerate
// with STEER_GOLDEN_UPDATE=1.
type additiveGolden struct {
	IDs     []string             `json:"ids"`
	Sub     SubDots              `json:"sub"`
	Events  []EventDots          `json:"events"`
	Weights []map[string]float64 `json:"weights"`
	Scores  [][]float64          `json:"scores"`
	Stretch float64              `json:"stretch"`
	// Rebased are the scores of Events at Weights[0] rebased from
	// Stretch to 0.8.
	Rebased []float64 `json:"rebased"`
}

func TestAdditiveGoldenForWeb(t *testing.T) {
	r := rand.New(rand.NewPCG(9, 10))
	s, jobs := additiveSet(r)
	base := randUnit(r)
	g := additiveGolden{IDs: s.IDs(), Sub: s.SubDots(base), Stretch: 0.3}
	for _, e := range jobs[:8] {
		g.Events = append(g.Events, s.EventDots(e, base))
	}
	for i := 0; i < 4; i++ {
		g.Weights = append(g.Weights, randWeights(r))
	}
	for _, w := range g.Weights {
		var row []float64
		for _, ev := range g.Events {
			row = append(row, Rescore(g.IDs, g.Sub, ev, w))
		}
		g.Scores = append(g.Scores, row)
	}
	for _, ev := range g.Events {
		sub, e := Rebase(g.Sub, MixDots{Stretch: g.Stretch}, ev, 0.8)
		g.Rebased = append(g.Rebased, Rescore(g.IDs, sub, e, g.Weights[0]))
	}
	path := filepath.Join("..", "..", "..", "..", "web", "src", "test", "fixtures", "steer_additive.json")
	want, err := json.MarshalIndent(g, "", " ")
	if err != nil {
		t.Fatal(err)
	}
	if os.Getenv("STEER_GOLDEN_UPDATE") != "" {
		if err := os.WriteFile(path, append(want, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run with STEER_GOLDEN_UPDATE=1)", err)
	}
	if !golden.Close(got, want, 1e-9) {
		t.Fatal("steer_additive.json is stale: run with STEER_GOLDEN_UPDATE=1")
	}
}
