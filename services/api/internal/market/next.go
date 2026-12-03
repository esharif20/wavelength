package market

import (
	"context"
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/esharif20/wavelength/libs/go/jobclass"
	"github.com/esharif20/wavelength/services/api/internal/core"
	"github.com/esharif20/wavelength/services/api/internal/search"
	"github.com/esharif20/wavelength/services/api/internal/vec"
	"github.com/esharif20/wavelength/services/api/internal/verdict"
)

// GET /market/next answers "what should I learn or put on my CV next"
// (JR-54): among recent jobs that pass the owner's rules (role_types
// included) and score just under the bar, which skills the CV does not
// cover would lift the most of them over it if one bullet named the skill.

const (
	// NextDays is the window of postings counted, by the posting's own date.
	NextDays = 30
	// NearMiss is how far under the bar a job may score and still count as
	// one a single bullet could lift.
	NearMiss = 0.08
	// candidates is how many uncovered skills, most asked for by the near
	// misses first, are re-scored.
	candidates = 25
	// NextMax is how many skills the answer lists.
	NextMax   = 10
	examples  = 3
	maxGained = 20
	// A skill becomes this sentence, embedded like any bullet (as /whatif does).
	bulletFormat = "Experience with %s."
)

// JobRef is one job in a skill's preview.
type JobRef struct {
	EventID string  `json:"event_id"`
	Title   string  `json:"title"`
	Company string  `json:"company"`
	Before  float64 `json:"before"`
	After   float64 `json:"after"`
}

// NextSkill is one skill to add, with the near misses it lifts.
type NextSkill struct {
	Skill string `json:"skill"`
	// Asked is how many near misses list the skill; Lifted how many cross
	// the bar with one bullet naming it (asked or not: the bullet moves the
	// whole profile vector).
	Asked  int `json:"asked"`
	Lifted int `json:"lifted"`
	// Dropped is how many jobs over the bar today fall under it.
	Dropped  int      `json:"dropped"`
	Best     float64  `json:"best_score"` // best CV bullet against the skill name
	Examples []JobRef `json:"examples"`
	// Gained is the inline what-if preview: every lifted job, best first.
	Gained []JobRef `json:"gained"`
	// Wanted is set when the skill is on the owner's skills to learn
	// ("I want this", PUT /profile/learn).
	Wanted bool `json:"wanted"`
}

// Next is GET /market/next.
type Next struct {
	Threshold float64     `json:"threshold"`
	Jobs      int         `json:"jobs"`      // recent jobs passing the rules
	Above     int         `json:"above"`     // of those, at or over the bar today
	NearMiss  int         `json:"near_miss"` // within NearMiss under it
	Margin    float64     `json:"margin"`
	Skills    []NextSkill `json:"skills"`
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// basis is what the what-if maths needs for one owner: their view, the
// recent jobs, the judge that applies their rules, and their profile vector
// with an extra bullet added (nil: as the CV is).
type basis struct {
	v       search.View
	all     []search.Job
	vj      *verdict.Judge
	profile func(extra []float64) []float64
}

func (s *Service) basis(ctx context.Context, uid string) (basis, error) {
	v, err := s.Profiles.Load(ctx, uid)
	if err != nil {
		return basis{}, err
	}
	if len(v.BulletVecs) == 0 {
		return basis{}, &core.Error{Code: "not_found", Message: "no bullet vectors: upload the CV again"}
	}
	all, err := s.Archive.Recent(ctx, NextDays)
	if err != nil {
		return basis{}, err
	}
	mean, err := s.Archive.Mean(ctx, search.RecentDays)
	if err != nil {
		return basis{}, err
	}
	vj := search.JudgeFor(v, mean, v.Sub.Weights, v.Sub.Rules, s.Hide)
	sum := make([]float64, vec.Dim)
	for _, b := range v.BulletVecs {
		for i := range sum {
			sum[i] += b[i]
		}
	}
	profile := func(extra []float64) []float64 {
		x := append([]float64(nil), sum...)
		if extra != nil {
			for i := range x {
				x[i] += extra[i]
			}
		}
		// The base is the CV; Stretch scales the own spokes
		// (core.OwnScale), which the set carries.
		base, _ := vec.Normalize(x)
		if s.Profiles.Concepts == nil {
			return base
		}
		q, _ := core.ConceptSet(s.Profiles.Concepts, v.Sub).Steer(base, v.Sub.Weights)
		return q
	}
	return basis{v: v, all: all, vj: vj, profile: profile}, nil
}

// Next ranks uncovered skills by how many near-miss jobs they lift.
func (s *Service) Next(ctx context.Context, uid string) (Next, error) {
	bs, err := s.basis(ctx, uid)
	if err != nil {
		return Next{}, err
	}
	v, all, vj, profile := bs.v, bs.all, bs.vj, bs.profile
	bar := v.Sub.Threshold
	q0 := profile(nil)
	now := s.now()
	type scored struct {
		j     search.Job
		score float64
	}
	var near, above []scored
	res := Next{Threshold: bar, Margin: NearMiss, Skills: []NextSkill{}}
	for _, j := range all {
		if j.Lifecycle == "closed" || len(j.Vector) != vec.Dim || !vj.Judge(j.VerdictJob()).Show ||
			jobclass.Recency(j.PublishedAt, now, NextDays) == jobclass.PostedOld {
			continue
		}
		res.Jobs++
		sc := vec.Dot(j.Vector, q0)
		switch {
		case sc >= bar:
			above = append(above, scored{j, sc})
		case sc >= bar-NearMiss:
			near = append(near, scored{j, sc})
		}
	}
	res.Above, res.NearMiss = len(above), len(near)
	if len(near) == 0 {
		return res, nil
	}
	// Candidates: skills the near misses ask for that no CV bullet covers.
	var nj []search.Job
	for _, n := range near {
		nj = append(nj, n.j)
	}
	counted := Count(nj)
	if err := s.cover(ctx, counted, v); err != nil {
		return Next{}, err
	}
	var cands []Skill
	for _, sk := range counted {
		if !sk.Covered {
			cands = append(cands, sk)
		}
		if len(cands) == candidates {
			break
		}
	}
	if len(cands) == 0 {
		return res, nil
	}
	vs, err := s.bulletVecs(ctx, cands)
	if err != nil {
		return Next{}, err
	}
	for i, sk := range cands {
		q := profile(vs[i])
		r := NextSkill{Skill: sk.Skill, Asked: sk.Jobs, Best: sk.Best, Examples: []JobRef{}, Gained: []JobRef{},
			Wanted: slices.ContainsFunc(v.Profile.Learn, func(l string) bool { return strings.EqualFold(l, sk.Skill) })}
		for _, n := range near {
			if after := vec.Dot(n.j.Vector, q); after >= bar {
				r.Lifted++
				r.Gained = append(r.Gained, JobRef{EventID: n.j.EventID, Title: n.j.Title, Company: n.j.Company.Name,
					Before: round4(n.score), After: round4(after)})
			}
		}
		for _, a := range above {
			if vec.Dot(a.j.Vector, q) < bar {
				r.Dropped++
			}
		}
		if r.Lifted == 0 {
			continue
		}
		sort.Slice(r.Gained, func(a, b int) bool {
			return r.Gained[a].After-r.Gained[a].Before > r.Gained[b].After-r.Gained[b].Before
		})
		if len(r.Gained) > maxGained {
			r.Gained = r.Gained[:maxGained]
		}
		r.Examples = append(r.Examples, r.Gained[:min(examples, len(r.Gained))]...)
		res.Skills = append(res.Skills, r)
	}
	sort.SliceStable(res.Skills, func(a, b int) bool {
		x, y := res.Skills[a], res.Skills[b]
		if x.Lifted-x.Dropped != y.Lifted-y.Dropped {
			return x.Lifted-x.Dropped > y.Lifted-y.Dropped
		}
		if x.Asked != y.Asked {
			return x.Asked > y.Asked
		}
		return x.Skill < y.Skill
	})
	if len(res.Skills) > NextMax {
		res.Skills = res.Skills[:NextMax]
	}
	return res, nil
}

// bulletVecs embeds "Experience with <skill>." once per skill per process.
func (s *Service) bulletVecs(ctx context.Context, cands []Skill) ([][]float64, error) {
	texts := make([]string, len(cands))
	var missing []string
	s.mu.Lock()
	if s.bullets == nil {
		s.bullets = map[string][]float64{}
	}
	for i, c := range cands {
		texts[i] = fmt.Sprintf(bulletFormat, c.Skill)
		if _, ok := s.bullets[texts[i]]; !ok {
			missing = append(missing, texts[i])
		}
	}
	s.mu.Unlock()
	if len(missing) > 0 {
		got, err := s.Embed.Embed(ctx, missing)
		if err != nil {
			return nil, fmt.Errorf("embed: %w", err)
		}
		if len(got) != len(missing) {
			return nil, fmt.Errorf("embed: %d vectors for %d skills", len(got), len(missing))
		}
		s.mu.Lock()
		for i, t := range missing {
			s.bullets[t] = got[i]
		}
		s.mu.Unlock()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([][]float64, len(texts))
	for i, t := range texts {
		if len(s.bullets[t]) != vec.Dim {
			return nil, fmt.Errorf("embed: %d dims for %q", len(s.bullets[t]), t)
		}
		out[i] = s.bullets[t]
	}
	return out, nil
}

func round4(x float64) float64 { return math.Round(x*1e4) / 1e4 }
