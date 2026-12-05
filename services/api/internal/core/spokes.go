package core

import (
	"context"
	"errors"
	"log/slog"
	"regexp"
	"slices"
	"strings"

	"github.com/esharif20/wavelength/services/api/internal/steer"
	"github.com/esharif20/wavelength/services/api/internal/store"
	"github.com/esharif20/wavelength/services/api/internal/vec"
)

// MaxSpokes bounds a profile's own spokes (JR-49 contract): each adds a
// row and a column to the dots every inbox and search response carries.
const MaxSpokes = 8

// OwnWeight bounds an own spoke's weight, as the contract's -1..1.
const OwnWeight = 1.0

// OwnPrefix marks an own spoke's id, so it never collides with a curated
// Concept id in the shared weights map.
const OwnPrefix = "own:"

var nonSlug = regexp.MustCompile(`[^a-z0-9]+`)

// SpokeLabel trims a label and checks the contract's 2..40 characters.
func SpokeLabel(label string) (string, error) {
	l := strings.Join(strings.Fields(label), " ")
	if n := len([]rune(l)); n < 2 || n > 40 {
		return "", errf("bad_label", "label must be 2 to 40 characters")
	}
	if strings.Trim(nonSlug.ReplaceAllString(strings.ToLower(l), "-"), "-") == "" {
		return "", errf("bad_label", "label needs a letter or digit")
	}
	return l, nil
}

// ConceptsFor is the curated Concepts plus sub's own spokes: every steer,
// explanation and index row of sub uses it, so an own spoke scores in the
// push path exactly as a curated one does.
// ConceptsFor is the set sub steers with: the Job radar dials
// (radars/tech.json) for profile and watched-search subscriptions, the
// curated Research concepts otherwise, plus sub's own spokes. The two sets
// share ids ("security"), so they are never merged.
func (s *Service) ConceptsFor(sub store.Subscription) *steer.Set {
	if sub.JobRadar() && s.JobConcepts != nil {
		return ConceptSet(s.JobConcepts, sub)
	}
	return ConceptSet(s.Concepts, sub)
}

// ConceptSet is curated plus sub's own spokes, for packages holding only
// the curated Set.
func ConceptSet(curated *steer.Set, sub store.Subscription) *steer.Set {
	if len(sub.Spokes) == 0 || curated == nil {
		return curated
	}
	// Stretch scales the own spokes (OwnScale) here, so every steer,
	// explanation, index row and the dots the web previews from agree.
	k := OwnScale(sub)
	own := make([]steer.Concept, len(sub.Spokes))
	for i, sp := range sub.Spokes {
		d := sp.Dir
		if k != 1 {
			d = make([]float64, len(sp.Dir))
			for j, x := range sp.Dir {
				d[j] = k * x
			}
		}
		own[i] = steer.Concept{ID: sp.ID, Name: sp.Label, MaxWeight: OwnWeight, Dir: d, Additive: true}
	}
	return curated.With(own)
}

// ProfileSub returns uid's profile and its subscription.
func (s *Service) ProfileSub(ctx context.Context, uid string) (store.Profile, store.Subscription, error) {
	p, err := s.Store.GetProfile(ctx, uid)
	if errors.Is(err, store.ErrNotFound) {
		return p, store.Subscription{}, s.profileNotFound(uid)
	}
	if err != nil {
		return p, store.Subscription{}, err
	}
	sub, err := s.Store.GetSubscription(ctx, p.SubID)
	if errors.Is(err, store.ErrNotFound) {
		return p, sub, errf("not_found", "profile subscription missing: upload the CV again")
	}
	p.Rules, p.OwnSpokes = sub.Rules, sub.Spokes
	return p, sub, err
}

// AddSpoke stores a new own spoke with unit direction dir and writes the
// subscription into a new index version. Its weight starts at 0, so no
// score changes until the owner moves it.
func (s *Service) AddSpoke(ctx context.Context, uid, label string, dir, phrase []float64) (store.Spoke, store.Subscription, error) {
	return s.AddSpokeText(ctx, uid, label, "", dir, phrase)
}

// AddSpokeText is AddSpoke for a phrase embedded from text rather than its
// label (text is kept on the spoke; empty means the label).
func (s *Service) AddSpokeText(ctx context.Context, uid, label, text string, dir, phrase []float64) (store.Spoke, store.Subscription, error) {
	label, err := SpokeLabel(label)
	if err != nil {
		return store.Spoke{}, store.Subscription{}, err
	}
	defer s.lockUser(uid)()
	_, sub, err := s.ProfileSub(ctx, uid)
	if err != nil {
		return store.Spoke{}, sub, err
	}
	if len(sub.Spokes) >= MaxSpokes {
		return store.Spoke{}, sub, errf("too_many_spokes", "at most %d own spokes: remove one first", MaxSpokes)
	}
	slug := strings.Trim(nonSlug.ReplaceAllString(strings.ToLower(label), "-"), "-")
	id := OwnPrefix + slug
	taken := func(id string) bool {
		return slices.ContainsFunc(sub.Spokes, func(x store.Spoke) bool { return x.ID == id })
	}
	for n := 2; taken(id); n++ {
		id = OwnPrefix + slug + "-" + itoa(n)
	}
	sp := store.Spoke{ID: id, Label: label, CreatedAt: s.now().UTC(), Dir: dir, Phrase: phrase}
	if t := strings.Join(strings.Fields(text), " "); t != "" && t != label {
		sp.Text = t
	}
	sub.Spokes = append(sub.Spokes, sp)
	sub, err = s.rewriteProfileSub(ctx, sub)
	return sp, sub, err
}

// DeleteSpoke removes an own spoke and its weight.
func (s *Service) DeleteSpoke(ctx context.Context, uid, id string) error {
	defer s.lockUser(uid)()
	p, sub, err := s.ProfileSub(ctx, uid)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(sub.Spokes, func(x store.Spoke) bool { return x.ID == id })
	if i < 0 {
		return errf("not_found", "no own spoke %s", id)
	}
	sub.Spokes = slices.Delete(sub.Spokes, i, i+1)
	delete(sub.Weights, id)
	if _, ok := p.Weights[id]; ok {
		delete(p.Weights, id)
		if err := s.Store.PutProfile(ctx, p); err != nil {
			return err
		}
	}
	_, err = s.rewriteProfileSub(ctx, sub)
	return err
}

// rewriteProfileSub re-indexes sub. The base is the CV vector (a base
// stored when Stretch still blended a target role is replaced); without a
// stored CV vector it keeps the stored base. The write recalibrates the
// bar, and the profile shows it too.
func (s *Service) rewriteProfileSub(ctx context.Context, sub store.Subscription) (store.Subscription, error) {
	out, err := s.reindexProfileSub(ctx, sub)
	if err != nil || out.Threshold == sub.Threshold {
		return out, err
	}
	p, err := s.Store.GetProfile(ctx, out.OwnerUID)
	if err != nil || p.SubID != out.ID {
		return out, err
	}
	p.Threshold = out.Threshold
	return out, s.Store.PutProfile(ctx, p)
}

func (s *Service) reindexProfileSub(ctx context.Context, sub store.Subscription) (store.Subscription, error) {
	if cv, err := s.getVec(ctx, cvVecKey(sub.OwnerUID)); err != nil {
		return sub, err
	} else if cv != nil {
		return s.putProfileSub(ctx, sub, cv, false, false)
	}
	b, _, err := s.Blob.Get(ctx, baseKey(sub.ID))
	if err != nil {
		return sub, err
	}
	rows, err := vec.DecodeF32(b, vec.Dim)
	if err != nil || len(rows) != 1 {
		return sub, errf("not_found", "profile base vector missing: upload the CV again")
	}
	return s.putProfileSub(ctx, sub, rows[0], false, false)
}

func itoa(n int) string {
	if n < 10 {
		return string(rune('0' + n))
	}
	return itoa(n/10) + string(rune('0'+n%10))
}

// ownDirs sets each own spoke's direction from its phrase (steer.OwnDir)
// against base and the archive mean, on every write of the profile sub, so
// the directions follow the CV. A spoke without a phrase keeps its Dir.
func (s *Service) ownDirs(ctx context.Context, sub *store.Subscription, base []float64) {
	if len(sub.Spokes) == 0 {
		return
	}
	var mean []float64
	if s.Mean != nil {
		if m, err := s.Mean(ctx); err == nil {
			mean = m
		} else {
			slog.WarnContext(ctx, "spokes: archive mean", "err", err)
		}
	}
	for i, sp := range sub.Spokes {
		if len(sp.Phrase) == len(base) {
			sub.Spokes[i].Dir, sub.Spokes[i].DirV = steer.OwnDir(sp.Phrase, base, mean), store.SpokeDirV
		}
	}
}

// MigrateSpokes rewrites every profile sub whose own spokes predate
// steer.OwnDir (e2e-live P0 #4), so their index rows and dots use it, and
// every one whose base is not its CV (Stretch blended a target role before
// 2026-12-03; it now scales the own spokes). It is run once at start; a
// sub it cannot rewrite is logged and left.
func (s *Service) MigrateSpokes(ctx context.Context) (int, error) {
	subs, err := s.Store.ListSubscriptionsByKind(ctx, store.KindProfile)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, sub := range subs {
		stale := slices.ContainsFunc(sub.Spokes, func(x store.Spoke) bool { return x.DirV < store.SpokeDirV && len(x.Phrase) > 0 })
		if !stale && !s.blendedBase(ctx, sub) {
			continue
		}
		unlock := s.lockUser(sub.OwnerUID)
		_, err := s.rewriteProfileSub(ctx, sub)
		unlock()
		if err != nil {
			slog.WarnContext(ctx, "spokes: migrate", "sub", sub.ID, "err", err)
			continue
		}
		n++
	}
	return n, nil
}

// blendedBase reports whether sub's stored base differs from its CV vector
// (beyond float32 rounding). Unknown counts as not blended.
func (s *Service) blendedBase(ctx context.Context, sub store.Subscription) bool {
	cv, err := s.getVec(ctx, cvVecKey(sub.OwnerUID))
	if err != nil || cv == nil {
		return false
	}
	base, err := s.loadBase(ctx, sub.ID)
	if err != nil || len(base) != len(cv) {
		return false
	}
	return vec.Dot(base, cv) < 1-1e-5
}
