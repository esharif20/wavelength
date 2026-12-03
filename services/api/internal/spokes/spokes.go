// Package spokes adds a profile's own steering spokes (JR-49) and attaches
// the dot products the client re-ranks with on a drag.
package spokes

import (
	"context"
	"fmt"
	"sort"

	"github.com/esharif20/wavelength/services/api/internal/core"
	"github.com/esharif20/wavelength/services/api/internal/search"
	"github.com/esharif20/wavelength/services/api/internal/steer"
	"github.com/esharif20/wavelength/services/api/internal/store"
	"github.com/esharif20/wavelength/services/api/internal/vec"
)

// ContrastTop is how many of the profile's current top results the phrase
// is contrasted against.
const ContrastTop = 50

type Service struct {
	Core     *core.Service
	Profiles *search.Profiles
	Archive  *search.Archive
	Embed    search.Embedder
}

// Added is the POST /profile/spokes answer.
type Added struct {
	Spoke    store.Spoke   `json:"spoke"`
	SpokeIDs []string      `json:"spoke_ids"`
	Dots     steer.SubDots `json:"dots"`
}

// Add embeds label and stores normalise(phrase − mean of the profile's top
// ContrastTop results) as an own spoke. The contrast removes what the
// owner's top jobs already share, so the spoke moves the ranking towards
// what the phrase adds rather than towards "jobs like these".
func (s *Service) Add(ctx context.Context, uid, label string) (Added, error) {
	label, err := core.SpokeLabel(label)
	if err != nil {
		return Added{}, err
	}
	v, err := s.Profiles.Load(ctx, uid)
	if err != nil {
		return Added{}, err
	}
	if len(v.Sub.Spokes) >= core.MaxSpokes {
		return Added{}, &core.Error{Code: "too_many_spokes", Message: fmt.Sprintf("at most %d own spokes: remove one first", core.MaxSpokes)}
	}
	vs, err := s.Embed.Embed(ctx, []string{label})
	if err != nil {
		return Added{}, err
	}
	if len(vs) != 1 || len(vs[0]) != vec.Dim {
		return Added{}, fmt.Errorf("embed: bad vector for spoke")
	}
	jobs, err := s.Archive.Recent(ctx, search.RecentDays)
	if err != nil {
		return Added{}, err
	}
	dir := Contrast(vs[0], TopVectors(jobs, v, ContrastTop))
	sp, sub, err := s.Core.AddSpoke(ctx, uid, label, dir)
	if err != nil {
		return Added{}, err
	}
	set := core.ConceptSet(s.Profiles.Concepts, sub)
	return Added{Spoke: sp, SpokeIDs: set.IDs(), Dots: set.SubDots(v.Base)}, nil
}

// TopVectors are the vectors of the n best open jobs for the profile as it
// stands (steered, rules applied, posted within RecentDays or undated).
func TopVectors(jobs []search.Job, v search.View, n int) [][]float64 {
	type scored struct {
		v     []float64
		score float64
	}
	var xs []scored
	for _, r := range jobs {
		if r.Lifecycle == "closed" || len(r.Vector) != len(v.Vector) || search.JunkTitle(r.Title) {
			continue
		}
		if search.Removed(v.Sub.Rules, search.WithRole(r.Title, r.Attrs)) != "" {
			continue
		}
		xs = append(xs, scored{r.Vector, vec.Dot(r.Vector, v.Vector)})
	}
	sort.SliceStable(xs, func(i, k int) bool { return xs[i].score > xs[k].score })
	out := make([][]float64, 0, n)
	for i := 0; i < len(xs) && i < n; i++ {
		out = append(out, xs[i].v)
	}
	return out
}

// Contrast is normalise(phrase − mean(top)); with no top results it is the
// phrase itself.
func Contrast(phrase []float64, top [][]float64) []float64 {
	d := append([]float64(nil), phrase...)
	if len(top) > 0 {
		for _, t := range top {
			for i := range d {
				d[i] -= t[i] / float64(len(top))
			}
		}
	}
	u, _ := vec.Normalize(d)
	return u
}

// Delete removes an own spoke.
func (s *Service) Delete(ctx context.Context, uid, id string) error {
	return s.Core.DeleteSpoke(ctx, uid, id)
}

// Dots attaches spoke_ids, the profile's SubDots and each item's
// EventDots to in. Items whose job vector is not archived get none and
// keep their server score in the client.
func (s *Service) Dots(ctx context.Context, uid string, in *core.Inbox) error {
	v, err := s.Profiles.Load(ctx, uid)
	if err != nil || v.Set == nil {
		return err
	}
	jobs, err := s.Archive.Recent(ctx, search.RecentDays)
	if err != nil {
		return err
	}
	vecs := make(map[string][]float64, len(jobs))
	for _, j := range jobs {
		if len(j.Vector) == len(v.Base) {
			vecs[j.EventID] = j.Vector
		}
	}
	d := v.Set.SubDots(v.Base)
	in.SpokeIDs, in.Dots = v.Set.IDs(), &d
	for _, items := range [][]core.InboxItem{in.Top, in.Below.Items, in.Older.Items, in.FromLinkedIn.Items} {
		for i := range items {
			if e, ok := vecs[items[i].EventID]; ok {
				ed := v.Set.EventDots(e, v.Base)
				items[i].Dots = &ed
			}
		}
	}
	return nil
}
