// Package steer implements embedding steering: a subscription's steered
// vector is normalise(base + Σ wᵢ·dᵢ), and an Explanation splits a score into
// base and per-Concept contributions that add exactly to it. A Set with
// Stats scores additively instead (Score): job profiles, radar v2.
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
	// Gain is how much Dir was scaled from its unit direction (an own
	// spoke's Stretch, core.OwnScale); 0 means 1. The additive score
	// (Score) measures e·d on the unit direction and multiplies the term
	// by Gain, so Stretch keeps its effect.
	Gain float64 `json:"-"`
}

// gain is c.Gain, 1 when unset.
func (c Concept) gain() float64 {
	if c.Gain == 0 {
		return 1
	}
	return c.Gain
}

type Set struct {
	list []Concept
	byID map[string]int
	// stats switch the Set to the additive score (Score); nil keeps the
	// steered-vector maths (Explain), which the Research feed uses.
	stats map[string]Stat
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

// Radar v2 (2026-12-05): a job profile's dials add, never knock out.
// Steering one normalised vector made every dial a zero-sum contrast:
// raising Frontend (frontend vs backend and systems) took score from ML
// jobs, and with a rank bar and a top-8 cut they left the picks
// (.tsf/research/radar-steer.md). The additive score is
//
//	score(e) = cos(e, b) + κ·Σᵢ wᵢ·gᵢ·max(0, sᵢ(e)),  sᵢ(e) = (e·dᵢ − μᵢ)/σᵢ
//
// with dᵢ the unit direction, gᵢ its gain (Concept.Gain) and μᵢ, σᵢ the
// median and spread of e·dᵢ over the archive (Stats). A raised dial lifts
// only jobs on its concept side, a lowered one sinks only those, and a
// job on neither side keeps its score: ∂score/∂wᵢ = κ·gᵢ·max(0, sᵢ) ≥ 0.

// Kappa scales a dial's term: a job 2σ along a dial at weight 0.6 gains
// 0.06, about the spread of a profile's cosines to its top jobs.
const Kappa = 0.05

// Stat is a Concept's e·d (unit direction) over the archive: its median
// and a robust spread (IQR / 1.349).
type Stat struct {
	Mu    float64 `json:"mu"`
	Sigma float64 `json:"sigma"`
}

// minSigma keeps a Concept no job varies along from dividing by zero.
const minSigma = 1e-3

// Stats measures each Concept's e·d over vectors (job embeddings).
func (s *Set) Stats(vectors [][]float64) map[string]Stat {
	out := make(map[string]Stat, len(s.list))
	xs := make([]float64, 0, len(vectors))
	for _, c := range s.list {
		xs = xs[:0]
		g := c.gain()
		for _, v := range vectors {
			if len(v) == len(c.Dir) {
				xs = append(xs, vec.Dot(v, c.Dir)/g)
			}
		}
		if len(xs) == 0 {
			continue
		}
		sort.Float64s(xs)
		q := func(p float64) float64 { return xs[int(p*float64(len(xs)-1))] }
		out[c.ID] = Stat{Mu: q(0.5), Sigma: math.Max((q(0.75)-q(0.25))/1.349, minSigma)}
	}
	return out
}

// WithStats is s scoring additively with stats (Score, SubDots).
func (s *Set) WithStats(stats map[string]Stat) *Set {
	n := NewSet(s.list)
	n.stats = stats
	return n
}

// Additive reports whether s scores additively.
func (s *Set) Additive() bool { return s.stats != nil }

// term is one dial's additive term for e·Dir = ed.
func term(w, ed, gain float64, st Stat) float64 {
	return Kappa * w * gain * math.Max(0, (ed/gain-st.Mu)/st.Sigma)
}

// Score is the event's score and its parts: "base" = cos(e, b) and one
// term per non-zero dial, which add to it. Without stats it is Explain.
func (s *Set) Score(event, base []float64, w map[string]float64) (float64, map[string]float64) {
	if s.stats == nil {
		return s.Explain(event, base, w)
	}
	out := map[string]float64{}
	nb := vec.Norm(base)
	if nb == 0 {
		return 0, out
	}
	out["base"] = vec.Dot(event, base) / nb
	score := out["base"]
	for _, id := range s.ids(w) {
		c := s.list[s.byID[id]]
		st, ok := s.stats[id]
		if !ok {
			continue
		}
		t := term(w[id], vec.Dot(event, c.Dir), c.gain(), st)
		out[id] = t
		score += t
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
	n := NewSet(append(append([]Concept(nil), s.list...), extra...))
	n.stats = s.stats
	return n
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
	// Mu, Sigma and Gain, in IDs order, switch Rescore to the additive
	// score (Set.Score); a Concept with no stat has Sigma 0 and adds
	// nothing. Kappa is the term's scale. All empty for the steered maths.
	Mu    []float64 `json:"mu,omitempty"`
	Sigma []float64 `json:"sigma,omitempty"`
	Gain  []float64 `json:"gain,omitempty"`
	Kappa float64   `json:"kappa,omitempty"`
}

// additive reports whether d carries the additive score's stats.
func (d SubDots) additive() bool { return len(d.Sigma) > 0 }

// EventDots are one Event's e·base and e·dᵢ in IDs order.
type EventDots struct {
	EB float64   `json:"eb"`
	ED []float64 `json:"ed"`
}

// MixDots carry the Stretch a profile's dots were made at. Its own spokes
// count w·(1+stretch) (core.OwnScale), already in their dᵢ, so a client
// previews another Stretch by rescaling them (Rebase).
type MixDots struct {
	Stretch float64 `json:"stretch"`
}

// Rebase is sub and ev as they would be at stretch: each additive
// (own-spoke) e·dᵢ times (1+stretch)/(1+m.Stretch). Additive concepts are
// out of Z, so this is exact. web/src/lib/rescore.ts rebase mirrors it.
func Rebase(sub SubDots, m MixDots, ev EventDots, stretch float64) (SubDots, EventDots) {
	k := (1 + max(stretch, 0)) / (1 + max(m.Stretch, 0))
	e := ev
	e.ED = append([]float64(nil), ev.ED...)
	for i := range e.ED {
		if i < len(sub.Add) && sub.Add[i] {
			e.ED[i] *= k
		}
	}
	// Additive: the gain scales with e·d, so e·d over the gain (the unit
	// direction's dot) is unchanged and the term scales by k.
	if sub.additive() {
		sub.Gain = append([]float64(nil), sub.Gain...)
		for i := range sub.Gain {
			if i < len(sub.Add) && sub.Add[i] {
				sub.Gain[i] *= k
			}
		}
	}
	return sub, e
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
	if s.stats != nil {
		d.Mu, d.Sigma, d.Gain, d.Kappa = make([]float64, n), make([]float64, n), make([]float64, n), Kappa
		for i, c := range s.list {
			d.Gain[i] = c.gain()
			if st, ok := s.stats[c.ID]; ok {
				d.Mu[i], d.Sigma[i] = st.Mu, st.Sigma
			}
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
	if sub.additive() {
		score := ev.EB / math.Sqrt(math.Max(sub.BB, 1e-12))
		for i, a := range ids {
			if w[a] == 0 || i >= len(sub.Sigma) || sub.Sigma[i] == 0 {
				continue
			}
			score += sub.Kappa / Kappa * term(w[a], ev.ED[i], sub.Gain[i], Stat{sub.Mu[i], sub.Sigma[i]})
		}
		return score
	}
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
