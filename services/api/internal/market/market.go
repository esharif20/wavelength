// Package market answers GET /market: which skills the jobs in a scope ask
// for, ranked by how many distinct companies ask, and whether a CV bullet
// already covers each one.
package market

import (
	"context"
	"errors"
	"sort"
	"sync"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/core"
	"github.com/esharif20/wavelength/services/api/internal/search"
	"github.com/esharif20/wavelength/services/api/internal/store"
	"github.com/esharif20/wavelength/services/api/internal/vec"
	"github.com/esharif20/wavelength/services/api/internal/verdict"
)

// Scopes.
const (
	ScopeSeen      = "seen"      // jobs delivered to the owner
	ScopeKept      = "kept"      // jobs the owner kept (any application state but new or skipped)
	ScopeShortlist = "shortlist" // jobs shortlisted or further along towards applying
)

// CoverBar is the best bullet score at or above which a skill counts as
// covered by the CV.
const CoverBar = 0.6

// Days of archived jobs a scope reads; deliveries older than the archive
// window have no skills to count.
const Days = search.MaxDays

const deliveryLookup = 500

var shortlisted = map[string]bool{"shortlist": true, "tailoring": true, "ready": true, "applied": true, "assessment": true, "interview": true}

// Embedder embeds skill names to compare with bullet vectors.
type Embedder interface {
	Embed(ctx context.Context, texts []string) ([][]float64, error)
}

// Skill is one row of the market panel.
type Skill struct {
	Skill     string   `json:"skill"`
	Companies int      `json:"companies"`
	Jobs      int      `json:"jobs"`
	Repeat    bool     `json:"repeat"` // asked by two or more companies
	Covered   bool     `json:"covered"`
	BulletID  string   `json:"bullet_id,omitempty"`
	Best      float64  `json:"best_score"`
	EventIDs  []string `json:"event_ids"`
}

// Response is GET /market.
type Response struct {
	Scope  string  `json:"scope"`
	Jobs   int     `json:"jobs"`
	Skills []Skill `json:"skills"`
}

// Service answers GET /market.
type Service struct {
	Profiles *search.Profiles
	Archive  *search.Archive
	Store    store.Store
	Embed    Embedder
	// Hide is the eligibility kinds that hide (VERDICT_HIDE_KINDS).
	Hide verdict.HideKinds

	Now func() time.Time

	mu    sync.Mutex
	cache map[string][]float64 // skill name -> vector; the taxonomy is small and fixed
	// bullets caches "Experience with <skill>." vectors for /market/next.
	bullets map[string][]float64
}

func (s *Service) Market(ctx context.Context, uid, scope string) (Response, error) {
	if scope == "" {
		scope = ScopeSeen
	}
	if scope != ScopeSeen && scope != ScopeKept && scope != ScopeShortlist {
		return Response{}, &core.Error{Code: "invalid", Message: "scope must be seen, kept or shortlist"}
	}
	v, err := s.Profiles.Load(ctx, uid)
	if errors.Is(err, core.ErrNoProfile) {
		return Response{Scope: scope, Skills: []Skill{}}, nil // no CV yet (e2e-live #25)
	}
	if err != nil {
		return Response{}, err
	}
	ids, err := s.scopeIDs(ctx, uid, v.Sub.ID, scope)
	if err != nil {
		return Response{}, err
	}
	all, err := s.Archive.Recent(ctx, Days)
	if err != nil {
		return Response{}, err
	}
	var jobs []search.Job
	for _, j := range all {
		if ids[j.EventID] {
			jobs = append(jobs, j)
		}
	}
	skills := Count(jobs)
	if err := s.cover(ctx, skills, v); err != nil {
		return Response{}, err
	}
	return Response{Scope: scope, Jobs: len(jobs), Skills: skills}, nil
}

func (s *Service) scopeIDs(ctx context.Context, uid, subID, scope string) (map[string]bool, error) {
	ids := map[string]bool{}
	if scope == ScopeSeen {
		ds, err := s.Store.ListDeliveries(ctx, subID, deliveryLookup)
		if err != nil {
			return nil, err
		}
		for _, d := range ds {
			ids[d.EventID] = true
		}
		return ids, nil
	}
	apps, err := s.Store.ListApplications(ctx, uid)
	if err != nil {
		return nil, err
	}
	for _, a := range apps {
		if (scope == ScopeKept && a.State != "new" && a.State != "skipped") || (scope == ScopeShortlist && shortlisted[a.State]) {
			ids[a.EventID] = true
		}
	}
	return ids, nil
}

// Count ranks the skills of jobs by distinct companies asking, then by
// jobs asking, then by name. A company is its id, or its name when the
// source gave no id.
func Count(jobs []search.Job) []Skill {
	type acc struct {
		companies map[string]bool
		events    []string
	}
	by := map[string]*acc{}
	for _, j := range jobs {
		co := j.Company.ID
		if co == "" {
			co = j.Company.Name
		}
		for _, sk := range j.Skills {
			a := by[sk]
			if a == nil {
				a = &acc{companies: map[string]bool{}}
				by[sk] = a
			}
			a.companies[co] = true
			a.events = append(a.events, j.EventID)
		}
	}
	out := make([]Skill, 0, len(by))
	for name, a := range by {
		out = append(out, Skill{Skill: name, Companies: len(a.companies), Jobs: len(a.events),
			Repeat: len(a.companies) >= 2, EventIDs: a.events})
	}
	sort.Slice(out, func(i, k int) bool {
		if out[i].Companies != out[k].Companies {
			return out[i].Companies > out[k].Companies
		}
		if out[i].Jobs != out[k].Jobs {
			return out[i].Jobs > out[k].Jobs
		}
		return out[i].Skill < out[k].Skill
	})
	return out
}

// cover marks each skill covered when its best CV bullet scores at least
// CoverBar against the skill name's embedding.
func (s *Service) cover(ctx context.Context, skills []Skill, v search.View) error {
	if len(skills) == 0 || len(v.BulletVecs) == 0 {
		return nil
	}
	var missing []string
	s.mu.Lock()
	if s.cache == nil {
		s.cache = map[string][]float64{}
	}
	for _, sk := range skills {
		if _, ok := s.cache[sk.Skill]; !ok {
			missing = append(missing, sk.Skill)
		}
	}
	s.mu.Unlock()
	if len(missing) > 0 {
		vs, err := s.Embed.Embed(ctx, missing)
		if err != nil {
			return err
		}
		s.mu.Lock()
		for i, name := range missing {
			if i < len(vs) {
				s.cache[name] = vs[i]
			}
		}
		s.mu.Unlock()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range skills {
		sv := s.cache[skills[i].Skill]
		for b, bv := range v.BulletVecs {
			if len(bv) != len(sv) {
				continue
			}
			if sc := vec.Dot(sv, bv); sc > skills[i].Best || skills[i].BulletID == "" {
				skills[i].Best, skills[i].BulletID = sc, v.Profile.Bullets[b].ID
			}
		}
		skills[i].Best = float64(int(skills[i].Best*1e4)) / 1e4
		skills[i].Covered = skills[i].Best >= CoverBar
	}
	return nil
}
