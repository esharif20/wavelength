// Package steer implements embedding steering: a subscription's steered
// vector is normalise(base + Σ wᵢ·dᵢ), and an Explanation splits a score into
// base and per-Concept contributions that add exactly to it.
package steer

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"

	"github.com/esharif20/wavelength/services/api/internal/vec"
)

// Concept is one curated Concept with its embedding direction dᵢ.
type Concept struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	MaxWeight   float64   `json:"max_weight"`
	Dir         []float64 `json:"-"`
	// Additive concepts (a profile's own interest spokes) add w·(e·d) to
	// the score after the base and curated dials are normalised, so a job
	// unrelated to them keeps its score exactly (e2e-live P0 #4: two
	// interests lowered every job by renormalising).
	Additive bool `json:"-"`
}

type Set struct {
	list []Concept
	byID map[string]int
}

func NewSet(cs []Concept) *Set {
	s := &Set{list: cs, byID: map[string]int{}}
	for i, c := range cs {
		s.byID[c.ID] = i
	}
	return s
}

// Load reads dir/curated.json and dir/vectors/{id}.embed.f32.
func Load(dir string) (*Set, error) {
	b, err := os.ReadFile(filepath.Join(dir, "curated.json"))
	if err != nil {
		return nil, err
	}
	var cs []Concept
	if err := json.Unmarshal(b, &cs); err != nil {
		return nil, fmt.Errorf("curated.json: %w", err)
	}
	for i := range cs {
		raw, err := os.ReadFile(filepath.Join(dir, "vectors", cs[i].ID+".embed.f32"))
		if err != nil {
			return nil, err
		}
		rows, err := vec.DecodeF32(raw, vec.Dim)
		if err != nil || len(rows) != 1 {
			return nil, fmt.Errorf("concept %s vector: %v", cs[i].ID, err)
		}
		cs[i].Dir = rows[0]
	}
	return NewSet(cs), nil
}

// LoadRadar reads a radar spec (radars/tech.json: {"concepts": [...]})
// and each concept's direction from vecDir/<id>.embed.f32.
func LoadRadar(spec, vecDir string) (*Set, error) {
	b, err := os.ReadFile(spec)
	if err != nil {
		return nil, err
	}
	var r struct {
		Concepts []Concept `json:"concepts"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, fmt.Errorf("%s: %w", spec, err)
	}
	for i := range r.Concepts {
		raw, err := os.ReadFile(filepath.Join(vecDir, r.Concepts[i].ID+".embed.f32"))
		if err != nil {
			return nil, err
		}
		rows, err := vec.DecodeF32(raw, vec.Dim)
		if err != nil || len(rows) != 1 {
			return nil, fmt.Errorf("concept %s vector: %v", r.Concepts[i].ID, err)
		}
		r.Concepts[i].Dir = rows[0]
	}
	return NewSet(r.Concepts), nil
}

func (s *Set) List() []Concept { return s.list }

// Validate checks every weight names a known Concept and is within ±max_weight.
func (s *Set) Validate(w map[string]float64) error {
	for id, x := range w {
		i, ok := s.byID[id]
		if !ok {
			return fmt.Errorf("unknown concept %q", id)
		}
		if math.IsNaN(x) || math.Abs(x) > s.list[i].MaxWeight+1e-9 {
			return fmt.Errorf("weight %s=%g outside ±%g", id, x, s.list[i].MaxWeight)
		}
	}
	return nil
}

// Known returns w without the ids the set does not have, and those ids.
// A weight for an unknown id (a stale saved weight, or a dial the server
// does not steer) is dropped rather than failing the request.
func (s *Set) Known(w map[string]float64) (map[string]float64, []string) {
	if w == nil {
		return nil, nil
	}
	out := make(map[string]float64, len(w))
	var dropped []string
	for id, x := range w {
		if _, ok := s.byID[id]; ok {
			out[id] = x
		} else {
			dropped = append(dropped, id)
		}
	}
	sort.Strings(dropped)
	return out, dropped
}

func (s *Set) ids(w map[string]float64) []string {
	ids := make([]string, 0, len(w))
	for id, x := range w {
		if _, ok := s.byID[id]; ok && x != 0 {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids) // fixed summation order, so results are reproducible
	return ids
}

// Steer returns the unit steered vector and Z = ‖base + Σ wᵢ·dᵢ‖.
func (s *Set) Steer(base []float64, w map[string]float64) ([]float64, float64) {
	sum := append([]float64(nil), base...)
	var add []string
	for _, id := range s.ids(w) {
		c, x := s.list[s.byID[id]], w[id]
		if c.Additive {
			add = append(add, id)
			continue
		}
		for j := range sum {
			sum[j] += x * c.Dir[j]
		}
	}
	q, z := vec.Normalize(sum)
	for _, id := range add {
		d, x := s.list[s.byID[id]].Dir, w[id]
		for j := range q {
			q[j] += x * d[j]
		}
	}
	return q, z
}

// Explain returns score = e·steered and its decomposition:
// contributions["base"] = e·base/Z and contributions[id] = wᵢ·(e·dᵢ)/Z.
// The parts add to the score because the steered vector is linear in them.
func (s *Set) Explain(event, base []float64, w map[string]float64) (float64, map[string]float64) {
	_, z := s.Steer(base, w)
	out := map[string]float64{}
	if z == 0 {
		return 0, out
	}
	out["base"] = vec.Dot(event, base) / z
	score := out["base"]
	for _, id := range s.ids(w) {
		k := s.list[s.byID[id]]
		c := w[id] * vec.Dot(event, k.Dir)
		if !k.Additive {
			c /= z
		}
		out[id] = c
		score += c
	}
	return score, out
}

// With returns a Set of s's Concepts followed by extra (a profile's own
// spokes, JR-49). Own spokes take weights in ±their MaxWeight like curated
// ones; s itself is unchanged.
func (s *Set) With(extra []Concept) *Set {
	if len(extra) == 0 {
		return s
	}
	return NewSet(append(append([]Concept(nil), s.list...), extra...))
}

// IDs lists every Concept id in order: curated, then own spokes. It is the
// order of SubDots.BD and EventDots.ED.
func (s *Set) IDs() []string {
	out := make([]string, len(s.list))
	for i, c := range s.list {
		out[i] = c.ID
	}
	return out
}

// SubDots are a subscription's weight-independent dot products: base·base,
// base·dᵢ and dᵢ·dⱼ in IDs order (web/src/lib/rescore.ts). With them a
// client re-scores any Event for any weights without the vectors.
type SubDots struct {
	BB float64     `json:"bb"`
	BD []float64   `json:"bd"`
	DD [][]float64 `json:"dd"`
	// Add marks additive concepts (own spokes) in IDs order: they are left
	// out of Z and add w·(e·d) unscaled (Concept.Additive).
	Add []bool `json:"add"`
}

// EventDots are one Event's e·base and e·dᵢ in IDs order. Mix, when the
// profile blends a target role, is [e·cv, e·target] (Rebase).
type EventDots struct {
	EB  float64     `json:"eb"`
	ED  []float64   `json:"ed"`
	Mix *[2]float64 `json:"mix,omitempty"`
}

// MixDots are a profile's CV and target parts, so a client can preview a
// Stretch change from dot products (Rebase): the base is
// m/|m| with m = (1−s)·cv + s·target (core.MixBase). BDCV and BDT are
// cv·dᵢ and target·dᵢ in IDs order.
type MixDots struct {
	Stretch float64   `json:"stretch"`
	CC      float64   `json:"cc"`
	TT      float64   `json:"tt"`
	CT      float64   `json:"ct"`
	BDCV    []float64 `json:"bd_cv"`
	BDT     []float64 `json:"bd_t"`
}

func (s *Set) MixDots(cv, target []float64, stretch float64) MixDots {
	m := MixDots{Stretch: stretch, CC: vec.Dot(cv, cv), TT: vec.Dot(target, target), CT: vec.Dot(cv, target),
		BDCV: make([]float64, len(s.list)), BDT: make([]float64, len(s.list))}
	for i, c := range s.list {
		m.BDCV[i], m.BDT[i] = vec.Dot(cv, c.Dir), vec.Dot(target, c.Dir)
	}
	return m
}

// Rebase is sub and ev as they would be with the base blended at stretch
// (web/src/lib/rescore.ts rebase mirrors it). Own spokes' directions are
// set against the saved base, so their part is approximate until saved.
func Rebase(sub SubDots, m MixDots, ev EventDots, stretch float64) (SubDots, EventDots) {
	a, b := 1-stretch, stretch
	n := math.Sqrt(max(a*a*m.CC+b*b*m.TT+2*a*b*m.CT, 1e-12))
	out := sub
	out.BB = (a*a*m.CC + b*b*m.TT + 2*a*b*m.CT) / (n * n)
	out.BD = make([]float64, len(sub.BD))
	for i := range out.BD {
		if i < len(m.BDCV) && i < len(m.BDT) {
			out.BD[i] = (a*m.BDCV[i] + b*m.BDT[i]) / n
		}
	}
	e := ev
	if ev.Mix != nil {
		e.EB = (a*ev.Mix[0] + b*ev.Mix[1]) / n
	}
	return out, e
}

func (s *Set) SubDots(base []float64) SubDots {
	n := len(s.list)
	d := SubDots{BB: vec.Dot(base, base), BD: make([]float64, n), DD: make([][]float64, n), Add: make([]bool, n)}
	for i, c := range s.list {
		d.Add[i] = c.Additive
		d.BD[i] = vec.Dot(base, c.Dir)
		d.DD[i] = make([]float64, n)
		for j, o := range s.list {
			d.DD[i][j] = vec.Dot(c.Dir, o.Dir)
		}
	}
	return d
}

func (s *Set) EventDots(event, base []float64) EventDots {
	d := EventDots{EB: vec.Dot(event, base), ED: make([]float64, len(s.list))}
	for i, c := range s.list {
		d.ED[i] = vec.Dot(event, c.Dir)
	}
	return d
}

// Rescore is web/src/lib/rescore.ts in Go: the score of an Event against
// normalise(base + Σ wᵢdᵢ) from dots alone. Tests use it to hold the
// client's maths to the server's.
func Rescore(ids []string, sub SubDots, ev EventDots, w map[string]float64) float64 {
	add := func(i int) bool { return i < len(sub.Add) && sub.Add[i] }
	z2 := sub.BB
	for i, a := range ids {
		if add(i) {
			continue
		}
		z2 += 2 * w[a] * sub.BD[i]
		for j, b := range ids {
			if !add(j) {
				z2 += w[a] * w[b] * sub.DD[i][j]
			}
		}
	}
	z := math.Sqrt(math.Max(z2, 1e-12))
	score := ev.EB / z
	for i, a := range ids {
		if add(i) {
			score += w[a] * ev.ED[i]
		} else {
			score += w[a] * ev.ED[i] / z
		}
	}
	return score
}

// OwnDir is an own spoke's direction: the phrase with its parts along the
// profile base and the archive mean removed (Gram-Schmidt), normalised.
// Every job vector shares the mean, and the base is what the profile
// already scores, so e·d is about 0 for a job unrelated to the phrase and
// positive for one about it. (The old direction, phrase minus the mean of
// the profile's top jobs, pointed away from those jobs, so every interest
// pulled the current inbox down: e2e-live P0 #4.) A nil mean is skipped.
func OwnDir(phrase, base, mean []float64) []float64 {
	d := append([]float64(nil), phrase...)
	var basis [][]float64
	for _, v := range [][]float64{base, mean} {
		if len(v) != len(d) {
			continue
		}
		u := append([]float64(nil), v...)
		for _, b := range basis {
			x := vec.Dot(u, b)
			for i := range u {
				u[i] -= x * b[i]
			}
		}
		if n, z := vec.Normalize(u); z > 1e-9 {
			basis = append(basis, n)
		}
	}
	for _, b := range basis {
		x := vec.Dot(d, b)
		for i := range d {
			d[i] -= x * b[i]
		}
	}
	u, _ := vec.Normalize(d)
	return u
}

// Dot lists go out as [] (never null): the web reads them by index.
func (d SubDots) MarshalJSON() ([]byte, error) {
	type plain SubDots
	q := plain(d)
	if q.BD == nil {
		q.BD = []float64{}
	}
	if q.DD == nil {
		q.DD = [][]float64{}
	}
	if q.Add == nil {
		q.Add = []bool{}
	}
	return json.Marshal(q)
}

func (d EventDots) MarshalJSON() ([]byte, error) {
	type plain EventDots
	q := plain(d)
	if q.ED == nil {
		q.ED = []float64{}
	}
	return json.Marshal(q)
}
