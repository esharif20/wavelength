package core

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/esharif20/wavelength/services/api/internal/store"
)

// MaxAvoid bounds the avoid list; MaxLearn the skills to learn.
const (
	MaxAvoid = 8
	MaxLearn = 20
)

// AvoidPrefix marks an avoid phrase's id.
const AvoidPrefix = "avoid:"

func (s *Service) liveProfile(ctx context.Context, uid string) (store.Profile, error) {
	p, err := s.Store.GetProfile(ctx, uid)
	if errors.Is(err, store.ErrNotFound) || (err == nil && p.Status == store.ProfileDeleting) {
		return p, s.profileNotFound(uid)
	}
	return p, err
}

// AddAvoid stores an avoid phrase with its unit vector. No index change:
// the verdict reads it at push, fill, search and Market time.
func (s *Service) AddAvoid(ctx context.Context, uid, label string, phrase []float64) (store.Spoke, error) {
	label, err := SpokeLabel(label)
	if err != nil {
		return store.Spoke{}, err
	}
	defer s.lockUser(uid)()
	p, err := s.liveProfile(ctx, uid)
	if err != nil {
		return store.Spoke{}, err
	}
	if len(p.Avoid) >= MaxAvoid {
		return store.Spoke{}, errf("too_many_spokes", "at most %d avoid phrases: remove one first", MaxAvoid)
	}
	slug := strings.Trim(nonSlug.ReplaceAllString(strings.ToLower(label), "-"), "-")
	id := AvoidPrefix + slug
	for n := 2; slices.ContainsFunc(p.Avoid, func(x store.Spoke) bool { return x.ID == id }); n++ {
		id = AvoidPrefix + slug + "-" + itoa(n)
	}
	a := store.Spoke{ID: id, Label: label, CreatedAt: s.now().UTC(), Phrase: phrase}
	p.Avoid = append(p.Avoid, a)
	return a, s.Store.PutProfile(ctx, p)
}

// DeleteAvoid removes an avoid phrase.
func (s *Service) DeleteAvoid(ctx context.Context, uid, id string) error {
	defer s.lockUser(uid)()
	p, err := s.liveProfile(ctx, uid)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(p.Avoid, func(x store.Spoke) bool { return x.ID == id })
	if i < 0 {
		return errf("not_found", "no avoid phrase %s", id)
	}
	p.Avoid = slices.Delete(p.Avoid, i, i+1)
	return s.Store.PutProfile(ctx, p)
}

// SetLearn replaces the skills to learn. Names are matched against job
// skills case-insensitively; duplicates are dropped.
func (s *Service) SetLearn(ctx context.Context, uid string, skills []string) ([]string, error) {
	out := []string{}
	for _, k := range skills {
		k = strings.Join(strings.Fields(k), " ")
		if k == "" || len(k) > 40 {
			return nil, errf("invalid", "skills are 1 to 40 characters")
		}
		if !slices.ContainsFunc(out, func(x string) bool { return strings.EqualFold(x, k) }) {
			out = append(out, k)
		}
	}
	if len(out) > MaxLearn {
		return nil, errf("invalid", "at most %d skills to learn", MaxLearn)
	}
	defer s.lockUser(uid)()
	p, err := s.liveProfile(ctx, uid)
	if err != nil {
		return nil, err
	}
	p.Learn = out
	return out, s.Store.PutProfile(ctx, p)
}
