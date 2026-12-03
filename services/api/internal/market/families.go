package market

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/esharif20/wavelength/libs/go/jobclass"
	"github.com/esharif20/wavelength/services/api/internal/families"
	"github.com/esharif20/wavelength/services/api/internal/vec"
)

// GET /market/families is the night's role families held against one
// owner's CV, with no model: each family skill is covered when a CV bullet
// sits close to it (cover, as /market), and a missing one carries how many
// of the family's near misses one bullet naming it would lift over the bar
// (the /market/next maths).

// FamilySkill is one of a family's skills for this owner.
type FamilySkill struct {
	Skill   string  `json:"skill"`
	Jobs    int     `json:"jobs"` // the family's ads that name it
	Covered bool    `json:"covered"`
	Best    float64 `json:"best_score"`
	// Lift is how many of the family's jobs, now under the bar, one bullet
	// naming the skill puts over it; 0 for a covered skill.
	Lift   int  `json:"lift"`
	Rising bool `json:"rising"`
}

// FamilyCard is one family as one owner sees it.
type FamilyCard struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Jobs  int    `json:"jobs"`
	Week  int    `json:"week"`
	Trend []int  `json:"trend"`
	// Above is how many of the family's recent jobs pass the owner's rules
	// and score over their bar today.
	Above  int           `json:"above"`
	Skills []FamilySkill `json:"skills"`
}

// Families is GET /market/families.
type Families struct {
	Built     time.Time    `json:"built"`
	Threshold float64      `json:"threshold"`
	Families  []FamilyCard `json:"families"`
}

// Mine holds the families set against the owner's CV.
func (s *Service) Mine(ctx context.Context, uid string, set families.Set) (Families, error) {
	bs, err := s.basis(ctx, uid)
	if err != nil {
		return Families{}, err
	}
	bar := bs.v.Sub.Threshold
	q0 := bs.profile(nil)
	now := s.now()
	byID := make(map[string]int, len(bs.all))
	for i, j := range bs.all {
		byID[j.EventID] = i
	}
	out := Families{Built: set.Built, Threshold: bar, Families: []FamilyCard{}}
	// One skill list across families, so each name is embedded and covered once.
	var names []Skill
	index := map[string]int{}
	for _, f := range set.Families {
		for _, k := range skillNames(f) {
			if _, ok := index[k]; !ok {
				index[k] = len(names)
				names = append(names, Skill{Skill: k})
			}
		}
	}
	if err := s.cover(ctx, names, bs.v); err != nil {
		return Families{}, err
	}
	var missing []Skill
	missAt := map[string]int{}
	for _, n := range names {
		if !n.Covered {
			missAt[n.Skill] = len(missing)
			missing = append(missing, n)
		}
	}
	var mv [][]float64
	if len(missing) > 0 {
		if mv, err = s.bulletVecs(ctx, missing); err != nil {
			return Families{}, err
		}
	}
	for _, f := range set.Families {
		c := FamilyCard{ID: f.ID, Name: f.Name, Jobs: f.Jobs, Week: f.Week, Trend: f.Trend, Skills: []FamilySkill{}}
		type near struct {
			v     []float64
			score float64
		}
		var nears []near
		for _, id := range f.EventIDs {
			i, ok := byID[id]
			if !ok {
				continue
			}
			j := bs.all[i]
			if j.Lifecycle == "closed" || len(j.Vector) != vec.Dim || !bs.vj.Judge(j.VerdictJob()).Show ||
				jobclass.Recency(j.PublishedAt, now, NextDays) == jobclass.PostedOld {
				continue
			}
			switch sc := vec.Dot(j.Vector, q0); {
			case sc >= bar:
				c.Above++
			case sc >= bar-NearMiss:
				nears = append(nears, near{j.Vector, sc})
			}
		}
		jobs := map[string]int{}
		for _, m := range f.Must {
			jobs[m.Skill] = m.Jobs
		}
		rising := map[string]bool{}
		for _, r := range f.Rising {
			rising[r] = true
		}
		for _, k := range skillNames(f) {
			n := names[index[k]]
			fs := FamilySkill{Skill: k, Jobs: jobs[k], Covered: n.Covered, Best: round4(n.Best), Rising: rising[k]}
			if !n.Covered && len(nears) > 0 {
				q := bs.profile(mv[missAt[k]])
				for _, nj := range nears {
					if vec.Dot(nj.v, q) >= bar {
						fs.Lift++
					}
				}
			}
			c.Skills = append(c.Skills, fs)
		}
		out.Families = append(out.Families, c)
	}
	// Yours first: the families with the most jobs over your bar, then the
	// biggest.
	sort.SliceStable(out.Families, func(a, b int) bool {
		x, y := out.Families[a], out.Families[b]
		if x.Above != y.Above {
			return x.Above > y.Above
		}
		return x.Jobs > y.Jobs
	})
	return out, nil
}

// skillNames are a family's must-haves, then rising skills not among them.
func skillNames(f families.Family) []string {
	var out []string
	seen := map[string]bool{}
	for _, m := range f.Must {
		if !seen[strings.ToLower(m.Skill)] {
			seen[strings.ToLower(m.Skill)] = true
			out = append(out, m.Skill)
		}
	}
	for _, r := range f.Rising {
		if !seen[strings.ToLower(r)] {
			seen[strings.ToLower(r)] = true
			out = append(out, r)
		}
	}
	return out
}
