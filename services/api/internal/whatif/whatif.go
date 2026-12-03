// Package whatif answers two questions about the owner's profile against
// the jobs that arrived recently (JR-26):
//
//   - POST /whatif: which jobs would cross the bar if the CV had one more
//     bullet naming a skill (re-scored in vector space, not by keyword).
//   - GET /taste: what the owner's keeps and skips say about each Concept
//     dial, and which current jobs a suggested dial change would add or drop.
//
// Both rebuild the profile vector the way core does (mean of bullet
// vectors, the stretch mix with the target, then Concept steering), so a
// what-if differs from today's ranking only by the change being asked about.
package whatif

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/esharif20/wavelength/services/api/internal/blob"
	"github.com/esharif20/wavelength/services/api/internal/core"
	"github.com/esharif20/wavelength/services/api/internal/search"
	"github.com/esharif20/wavelength/services/api/internal/steer"
	"github.com/esharif20/wavelength/services/api/internal/store"
	"github.com/esharif20/wavelength/services/api/internal/vec"
)

const (
	// Days of arrivals counted as "current jobs", as in /search's default.
	CurrentDays = 7
	// TasteDays is how far back keeps and skips find their job vectors.
	TasteDays = 30
	MaxSkills = 10
	// A skill becomes this sentence, embedded like any bullet.
	bulletFormat = "Experience with %s."
	// Taste proposes a change only with this many keeps and skips each, and
	// only for a Concept whose kept and skipped means differ by minGap.
	minEach = 3
	minGap  = 0.02
	// step is one move of a dial, a quarter of the 0.6 maximum.
	step         = 0.15
	maxProposals = 3
	maxPreview   = 20
)

// Same order as the matcher's seniority_max rule (search/rules.go).
var seniorityRank = map[string]int{"intern": 0, "grad": 1, "junior": 2, "mid": 3, "senior": 4}

func invalid(format string, a ...any) error {
	return &core.Error{Code: "invalid", Message: fmt.Sprintf(format, a...)}
}

type Embedder interface {
	Embed(ctx context.Context, texts []string) ([][]float64, error)
}

type Service struct {
	Profiles *search.Profiles
	Archive  *search.Archive
	Embed    Embedder
	Concepts *steer.Set
	Store    store.Store
	Blob     blob.Store
}

// profile is what both answers need: the parts of the vector before steering.
type profile struct {
	view    search.View
	sum     []float64 // sum of the bullet vectors (not normalised)
	n       int
	target  []float64
	stretch float64
}

func (s *Service) load(ctx context.Context, uid string) (profile, error) {
	v, err := s.Profiles.Load(ctx, uid)
	if err != nil {
		return profile{}, err
	}
	if len(v.BulletVecs) == 0 {
		return profile{}, &core.Error{Code: "not_found", Message: "no bullet vectors: upload the CV again"}
	}
	p := profile{view: v, sum: make([]float64, vec.Dim), n: len(v.BulletVecs), stretch: v.Sub.Stretch}
	for _, b := range v.BulletVecs {
		for i := range p.sum {
			p.sum[i] += b[i]
		}
	}
	b, _, err := s.Blob.Get(ctx, "private/"+uid+"/target.f32")
	switch {
	case err == nil:
		rows, err := vec.DecodeF32(b, vec.Dim)
		if err != nil {
			return profile{}, err
		}
		if len(rows) == 1 {
			p.target = rows[0]
		}
	case !errors.Is(err, blob.ErrNotFound):
		return profile{}, err
	}
	return p, nil
}

// vector is the steered profile vector with extra bullet vectors added to
// the mean, under weights w.
func (s *Service) vector(p profile, w map[string]float64, extra ...[]float64) []float64 {
	sum := append([]float64(nil), p.sum...)
	for _, e := range extra {
		for i := range sum {
			sum[i] += e[i]
		}
	}
	cv, _ := vec.Normalize(sum)
	base := core.MixBase(cv, p.target, p.stretch)
	if s.Concepts == nil {
		return base
	}
	q, _ := s.Concepts.Steer(base, w)
	return q
}

// live are the current jobs the matcher could deliver: open, with a vector,
// and passing the owner's rules.
func (s *Service) live(ctx context.Context, rules *store.Rules, days int) ([]search.Job, error) {
	jobs, err := s.Archive.Recent(ctx, days)
	if err != nil {
		return nil, err
	}
	out := jobs[:0]
	for _, j := range jobs {
		if j.Lifecycle != "closed" && len(j.Vector) == vec.Dim && search.Removed(rules, j.Attrs) == "" {
			out = append(out, j)
		}
	}
	return out, nil
}

// --- what-if

type Split struct {
	Level   int `json:"level"`
	Stretch int `json:"stretch"`
}

type Skill struct {
	Skill   string `json:"skill"`
	Crosses int    `json:"crosses"`
	// Split: jobs at or below the CV's seniority (level) and above it (stretch).
	Split Split `json:"split"`
}

type WhatIfResult struct {
	Skills []Skill `json:"skills"`
}

func cleanSkills(in []string) ([]string, error) {
	var out []string
	seen := map[string]bool{}
	for _, s := range in {
		s = strings.Join(strings.Fields(s), " ")
		if s == "" || seen[strings.ToLower(s)] {
			continue
		}
		if len(s) > 40 {
			return nil, invalid("skill %q is longer than 40 characters", s[:40])
		}
		seen[strings.ToLower(s)] = true
		out = append(out, s)
	}
	if len(out) == 0 || len(out) > MaxSkills {
		return nil, invalid("give 1 to %d skills", MaxSkills)
	}
	return out, nil
}

// WhatIf counts, per skill, the current jobs below the bar today that one
// added bullet naming the skill would lift to or over it.
func (s *Service) WhatIf(ctx context.Context, uid string, skills []string) (WhatIfResult, error) {
	skills, err := cleanSkills(skills)
	if err != nil {
		return WhatIfResult{}, err
	}
	p, err := s.load(ctx, uid)
	if err != nil {
		return WhatIfResult{}, err
	}
	jobs, err := s.live(ctx, p.view.Sub.Rules, CurrentDays)
	if err != nil {
		return WhatIfResult{}, err
	}
	texts := make([]string, len(skills))
	for i, sk := range skills {
		texts[i] = fmt.Sprintf(bulletFormat, sk)
	}
	vs, err := s.Embed.Embed(ctx, texts)
	if err != nil {
		return WhatIfResult{}, fmt.Errorf("embed: %w", err)
	}
	if len(vs) != len(skills) {
		return WhatIfResult{}, fmt.Errorf("embed: %d vectors for %d skills", len(vs), len(skills))
	}
	bar, w := p.view.Sub.Threshold, p.view.Sub.Weights
	now := s.vector(p, w)
	own, ownKnown := seniorityRank[strings.ToLower(p.view.Profile.Seniority)]
	out := WhatIfResult{Skills: make([]Skill, len(skills))}
	for i, sk := range skills {
		if len(vs[i]) != vec.Dim {
			return WhatIfResult{}, fmt.Errorf("embed: %d dims", len(vs[i]))
		}
		q := s.vector(p, w, vs[i])
		r := Skill{Skill: sk}
		for _, j := range jobs {
			if vec.Dot(j.Vector, now) >= bar || vec.Dot(j.Vector, q) < bar {
				continue
			}
			r.Crosses++
			if got, ok := seniorityRank[strings.ToLower(j.Attrs["seniority"])]; ok && ownKnown && got > own {
				r.Split.Stretch++
			} else {
				r.Split.Level++ // unknown seniority counts as the owner's level
			}
		}
		out.Skills[i] = r
	}
	return out, nil
}

// --- taste mirror

type JobRef struct {
	EventID string `json:"event_id"`
	Title   string `json:"title"`
	Company string `json:"company"`
}

// Proposal is one dial change. KeptMean and SkippedMean are the mean
// alignment e·dᵢ of kept and skipped jobs with the Concept's direction: the
// Concept's contribution to a job's score per unit of weight (before the
// steered vector is normalised). Using alignment rather than the stored
// contribution means a dial at 0 still shows what it would do.
type Proposal struct {
	Concept     string   `json:"concept"`
	KeptMean    float64  `json:"kept_mean"`
	SkippedMean float64  `json:"skipped_mean"`
	From        float64  `json:"from"`
	To          float64  `json:"to"`
	Add         []JobRef `json:"add"`
	Drop        []JobRef `json:"drop"`
}

type TasteResult struct {
	// Kept and Skipped count the decisions whose job vector was found.
	Kept      int        `json:"kept"`
	Skipped   int        `json:"skipped"`
	Proposals []Proposal `json:"proposals"`
}

var keptStates = map[string]bool{"shortlist": true, "tailoring": true, "ready": true, "applied": true, "assessment": true, "interview": true}

func round2(x float64) float64 { return math.Round(x*100) / 100 }
func round4(x float64) float64 { return math.Round(x*1e4) / 1e4 }

// Taste reads the owner's keeps (shortlisted or further) and skips, and for
// each Concept whose kept jobs align with it differently from skipped ones,
// proposes moving its dial one step that way, with the current jobs the
// move would add to or drop from the inbox.
func (s *Service) Taste(ctx context.Context, uid string) (TasteResult, error) {
	p, err := s.load(ctx, uid)
	if err != nil {
		return TasteResult{}, err
	}
	apps, err := s.Store.ListApplications(ctx, uid)
	if err != nil {
		return TasteResult{}, err
	}
	past, err := s.Archive.Recent(ctx, TasteDays)
	if err != nil {
		return TasteResult{}, err
	}
	vecs := map[string][]float64{}
	for _, j := range past {
		if len(j.Vector) == vec.Dim {
			vecs[j.EventID] = j.Vector
		}
	}
	var kept, skipped [][]float64
	for _, a := range apps {
		v, ok := vecs[a.EventID]
		switch {
		case !ok:
		case keptStates[a.State]:
			kept = append(kept, v)
		case a.State == "skipped":
			skipped = append(skipped, v)
		}
	}
	res := TasteResult{Kept: len(kept), Skipped: len(skipped), Proposals: []Proposal{}}
	if s.Concepts == nil || len(kept) < minEach || len(skipped) < minEach {
		return res, nil
	}
	w := p.view.Sub.Weights
	var props []Proposal
	for _, c := range s.Concepts.List() {
		km, sm := meanDot(kept, c.Dir), meanDot(skipped, c.Dir)
		gap := km - sm
		if math.Abs(gap) < minGap {
			continue
		}
		from := w[c.ID]
		to := round2(math.Max(-c.MaxWeight, math.Min(c.MaxWeight, from+math.Copysign(step, gap))))
		if to == from {
			continue // already at the limit in that direction
		}
		props = append(props, Proposal{Concept: c.ID, KeptMean: round4(km), SkippedMean: round4(sm), From: from, To: to})
	}
	sort.SliceStable(props, func(i, k int) bool {
		return math.Abs(props[i].KeptMean-props[i].SkippedMean) > math.Abs(props[k].KeptMean-props[k].SkippedMean)
	})
	if len(props) > maxProposals {
		props = props[:maxProposals]
	}
	if len(props) == 0 {
		return res, nil
	}
	jobs, err := s.live(ctx, p.view.Sub.Rules, CurrentDays)
	if err != nil {
		return TasteResult{}, err
	}
	bar := p.view.Sub.Threshold
	now := s.vector(p, w)
	for i := range props {
		w2 := map[string]float64{}
		for k, x := range w {
			w2[k] = x
		}
		w2[props[i].Concept] = props[i].To
		q := s.vector(p, w2)
		props[i].Add, props[i].Drop = []JobRef{}, []JobRef{}
		for _, j := range jobs {
			before, after := vec.Dot(j.Vector, now) >= bar, vec.Dot(j.Vector, q) >= bar
			ref := JobRef{EventID: j.EventID, Title: j.Title, Company: j.Company.Name}
			if !before && after && len(props[i].Add) < maxPreview {
				props[i].Add = append(props[i].Add, ref)
			} else if before && !after && len(props[i].Drop) < maxPreview {
				props[i].Drop = append(props[i].Drop, ref)
			}
		}
	}
	res.Proposals = props
	return res, nil
}

func meanDot(vs [][]float64, d []float64) float64 {
	t := 0.0
	for _, v := range vs {
		t += vec.Dot(v, d)
	}
	return t / float64(len(vs))
}
