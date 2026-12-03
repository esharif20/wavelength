package core

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/esharif20/wavelength/services/api/internal/store"
)

// Facts returns the owner's eligibility answers (JR-60), empty if none.
func (s *Service) Facts(ctx context.Context, uid string) (store.Facts, error) {
	p, err := s.Store.GetProfile(ctx, uid)
	if errors.Is(err, store.ErrNotFound) || (err == nil && p.Status == store.ProfileDeleting) {
		return store.Facts{}, s.profileNotFound(uid)
	} else if err != nil {
		return store.Facts{}, err
	}
	if p.Facts == nil {
		return store.Facts{}, nil
	}
	return *p.Facts, nil
}

var (
	factDegrees = []string{"", "bachelor", "master", "phd"}
	factClasses = []string{"", "first", "2:1", "2:2"}
)

// SetFacts saves the owner's answers. They are asked, never inferred from
// the CV, and are only read back through GET /profile/facts.
func (s *Service) SetFacts(ctx context.Context, uid string, f store.Facts) (store.Facts, error) {
	f.DegreeLevel = strings.ToLower(strings.TrimSpace(f.DegreeLevel))
	f.DegreeClass = strings.ToLower(strings.TrimSpace(f.DegreeClass))
	f.DegreeSubject = strings.TrimSpace(f.DegreeSubject)
	if !slices.Contains(factDegrees, f.DegreeLevel) {
		return f, errf("invalid", "degree_level is bachelor, master or phd")
	}
	if !slices.Contains(factClasses, f.DegreeClass) {
		return f, errf("invalid", "degree_class is first, 2:1 or 2:2")
	}
	if f.GradYear != 0 && (f.GradYear < 1980 || f.GradYear > 2040) {
		return f, errf("invalid", "grad_year is a year between 1980 and 2040")
	}
	if len(f.DegreeSubject) > 120 {
		return f, errf("invalid", "degree_subject is at most 120 characters")
	}
	if f.YearsExperience != nil && (*f.YearsExperience < 0 || *f.YearsExperience > 60) {
		return f, errf("invalid", "years_experience is 0 to 60")
	}
	for _, l := range [][]string{f.RightToWork, f.Nationalities, f.Clearances, f.Languages} {
		if len(l) > 30 {
			return f, errf("invalid", "at most 30 entries per list")
		}
		for i := range l {
			l[i] = strings.ToLower(strings.TrimSpace(l[i]))
			if l[i] == "" || len(l[i]) > 40 {
				return f, errf("invalid", "list entries are 1 to 40 characters")
			}
		}
	}
	defer s.lockUser(uid)()
	p, err := s.Store.GetProfile(ctx, uid)
	if errors.Is(err, store.ErrNotFound) || (err == nil && p.Status == store.ProfileDeleting) {
		return f, s.profileNotFound(uid)
	} else if err != nil {
		return f, err
	}
	p.Facts = &f
	return f, s.Store.PutProfile(ctx, p)
}
