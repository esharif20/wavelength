package steer

import (
	"encoding/json"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"testing"

	"github.com/esharif20/wavelength/services/api/internal/vec"
)

func randUnit(r *rand.Rand) []float64 {
	v := make([]float64, vec.Dim)
	for i := range v {
		v[i] = r.NormFloat64()
	}
	u, _ := vec.Normalize(v)
	return u
}

func testSet(r *rand.Rand) *Set {
	return NewSet([]Concept{
		{ID: "practical", MaxWeight: 0.6, Dir: randUnit(r)},
		{ID: "security", MaxWeight: 0.6, Dir: randUnit(r)},
	})
}

func TestSteerTwoDimsByHand(t *testing.T) {
	// base = e1, d = e2, w = 1: steered = (e1+e2)/√2, Z = √2.
	base := make([]float64, vec.Dim)
	d := make([]float64, vec.Dim)
	base[0], d[1] = 1, 1
	s := NewSet([]Concept{{ID: "c", MaxWeight: 1, Dir: d}})
	st, z := s.Steer(base, map[string]float64{"c": 1})
	if math.Abs(z-math.Sqrt2) > 1e-12 || math.Abs(st[0]-1/math.Sqrt2) > 1e-12 || math.Abs(st[1]-1/math.Sqrt2) > 1e-12 {
		t.Fatalf("steered %v %v, z %v", st[0], st[1], z)
	}
	// event = e2 scores 1/√2, all of it from the Concept.
	ev := make([]float64, vec.Dim)
	ev[1] = 1
	score, c := s.Explain(ev, base, map[string]float64{"c": 1})
	if math.Abs(score-1/math.Sqrt2) > 1e-12 || c["base"] != 0 || math.Abs(c["c"]-1/math.Sqrt2) > 1e-12 {
		t.Fatalf("score %v contributions %v", score, c)
	}
}

func TestContributionsAddToScore(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	s := testSet(r)
	for i := 0; i < 50; i++ {
		base, ev := randUnit(r), randUnit(r)
		w := map[string]float64{"practical": r.Float64()*1.2 - 0.6, "security": r.Float64()*1.2 - 0.6}
		st, _ := s.Steer(base, w)
		score, c := s.Explain(ev, base, w)
		sum := 0.0
		for _, x := range c {
			sum += x
		}
		if math.Abs(sum-score) > 1e-12 || math.Abs(score-vec.Dot(ev, st)) > 1e-12 {
			t.Fatalf("sum %v score %v dot %v", sum, score, vec.Dot(ev, st))
		}
		if math.Abs(vec.Norm(st)-1) > 1e-12 {
			t.Fatal("steered not unit")
		}
	}
}

func TestValidate(t *testing.T) {
	s := testSet(rand.New(rand.NewPCG(3, 4)))
	if err := s.Validate(map[string]float64{"practical": 0.6, "security": -0.6}); err != nil {
		t.Fatal(err)
	}
	if s.Validate(map[string]float64{"practical": 0.61}) == nil {
		t.Fatal("over max_weight accepted")
	}
	if s.Validate(map[string]float64{"nope": 0.1}) == nil {
		t.Fatal("unknown concept accepted")
	}
}

// TestGolden checks the Go maths against concepts/golden.json from GH-10, to
// 1e-5. It skips until the ml lane has committed the file.
func TestGolden(t *testing.T) {
	dir := filepath.Join("..", "..", "..", "..", "concepts")
	raw, err := os.ReadFile(filepath.Join(dir, "golden.json"))
	if os.IsNotExist(err) {
		t.Skip("concepts/golden.json not present yet (GH-10)")
	}
	if err != nil {
		t.Fatal(err)
	}
	var g struct {
		Base          []float64          `json:"base"`
		Weights       map[string]float64 `json:"weights"`
		Steered       []float64          `json:"steered"`
		Event         []float64          `json:"event"`
		Score         float64            `json:"score"`
		Contributions map[string]float64 `json:"contributions"`
	}
	if err := json.Unmarshal(raw, &g); err != nil {
		t.Fatalf("golden.json: %v", err)
	}
	s, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	st, _ := s.Steer(g.Base, g.Weights)
	for i := range st {
		if math.Abs(st[i]-g.Steered[i]) > 1e-5 {
			t.Fatalf("steered[%d] = %v, golden %v", i, st[i], g.Steered[i])
		}
	}
	score, c := s.Explain(g.Event, g.Base, g.Weights)
	if math.Abs(score-g.Score) > 1e-5 {
		t.Fatalf("score %v, golden %v", score, g.Score)
	}
	for k, want := range g.Contributions {
		if math.Abs(c[k]-want) > 1e-5 {
			t.Fatalf("contribution %s = %v, golden %v", k, c[k], want)
		}
	}
}

func TestRescoreMatchesExplain(t *testing.T) {
	rnd := func(seed int) []float64 {
		v := make([]float64, vec.Dim)
		for i := range v {
			v[i] = math.Sin(float64(seed*7919 + i*31))
		}
		u, _ := vec.Normalize(v)
		return u
	}
	s := NewSet([]Concept{{ID: "a", MaxWeight: 1, Dir: rnd(1)}, {ID: "b", MaxWeight: 1, Dir: rnd(2)}}).
		With([]Concept{{ID: "own:x", MaxWeight: 1, Dir: rnd(3)}})
	base, ev := rnd(4), rnd(5)
	w := map[string]float64{"a": 0.4, "own:x": -0.7}
	want, _ := s.Explain(ev, base, w)
	if got := Rescore(s.IDs(), s.SubDots(base), s.EventDots(ev, base), w); math.Abs(got-want) > 1e-12 {
		t.Fatalf("rescore %v explain %v", got, want)
	}
}

// Dot lists go out as [] (a Set with no concepts), never null.
func TestDotsJSONNoNull(t *testing.T) {
	b1, _ := json.Marshal(SubDots{})
	b2, _ := json.Marshal(EventDots{})
	if string(b1) != `{"bb":0,"bd":[],"dd":[],"add":[]}` || string(b2) != `{"eb":0,"ed":[]}` {
		t.Fatalf("%s %s", b1, b2)
	}
}

// e2e-live P0 #4: two positively weighted interests took every job from
// 0.71-0.75 to about 0.59. An own (additive) spoke now leaves a job
// unrelated to it at exactly its score, lifts a job about it, and the
// client's Rescore still equals the server's Explain and the index row.
func TestOwnSpokeIsAdditive(t *testing.T) {
	r := rand.New(rand.NewPCG(5, 6))
	base, mean := randUnit(r), randUnit(r)
	curated := NewSet([]Concept{{ID: "startup", MaxWeight: 0.6, Dir: randUnit(r)}})
	d1 := OwnDir(randUnit(r), base, mean)
	d2 := OwnDir(randUnit(r), base, mean)
	if math.Abs(vec.Dot(d1, base)) > 1e-9 || math.Abs(vec.Dot(d1, mean)) > 1e-9 {
		t.Fatal("OwnDir not orthogonal to base and mean")
	}
	s := curated.With([]Concept{{ID: "own:a", MaxWeight: 1, Dir: d1, Additive: true}, {ID: "own:b", MaxWeight: 1, Dir: d2, Additive: true}})
	// A job with no part along either interest.
	job := append([]float64(nil), base...)
	for _, d := range [][]float64{d1, d2} {
		x := vec.Dot(job, d)
		for i := range job {
			job[i] -= x * d[i]
		}
	}
	for _, w0 := range []map[string]float64{{}, {"startup": 0.3}} {
		before, _ := s.Explain(job, base, w0)
		w := map[string]float64{"own:a": 0.25, "own:b": 0.25}
		for k, v := range w0 {
			w[k] = v
		}
		after, _ := s.Explain(job, base, w)
		if math.Abs(after-before) > 1e-12 {
			t.Fatalf("weights %v: unrelated job moved %v -> %v", w0, before, after)
		}
		about := append([]float64(nil), job...)
		for i := range about {
			about[i] += 0.3 * d1[i]
		}
		b0, _ := s.Explain(about, base, w0)
		b1, _ := s.Explain(about, base, w)
		if b1 <= b0 {
			t.Fatalf("job about the interest did not rise: %v -> %v", b0, b1)
		}
		q, _ := s.Steer(base, w)
		if got := Rescore(s.IDs(), s.SubDots(base), s.EventDots(about, base), w); math.Abs(got-b1) > 1e-12 || math.Abs(vec.Dot(about, q)-b1) > 1e-12 {
			t.Fatalf("rescore %v explain %v index %v", got, b1, vec.Dot(about, q))
		}
	}
}
