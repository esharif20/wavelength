package core

import (
	"context"
	"fmt"
	"hash/fnv"
	"log/slog"
	"strings"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/vec"
)

// DialFloor is the centred cosine a bullet must reach on its nearest dial
// to be tagged with it. On the fictional sample CV (bge-small, the tech
// radar's directions) tagged bullets score 0.19 to 0.39 on their dial and
// the two with no clear kind of work (webhook retries, dashboards) top out
// at 0.11; below the floor a bullet is shown untagged rather than guessed.
const DialFloor = 0.15

// BulletDial is the radar dial (curated or the owner's own spoke) a CV
// bullet speaks to most, by its vector: Profile's "What we read" tags.
type BulletDial struct {
	BulletID string  `json:"bullet_id"`
	Dial     string  `json:"dial"`
	Name     string  `json:"name"`
	Cos      float64 `json:"cos"`
}

type cachedDials struct {
	key  string
	tags []BulletDial
}

// BulletDials tags each CV bullet with the dial whose direction its
// embedding is nearest, by cosine with the bullet centred on the archive
// mean (as the verdict's gate centres): every embedding shares the mean,
// and without it each dial carries its own constant offset that would
// decide the nearest one. A dial's direction is taken as a unit vector,
// so its weight and Stretch do not change which dial a bullet speaks to.
// Bullets below DialFloor on every dial are left out. Cached per CV,
// spokes and day (the mean drifts slowly).
func (s *Service) BulletDials(ctx context.Context, uid string) ([]BulletDial, error) {
	_, sub, err := s.ProfileSub(ctx, uid)
	if err != nil {
		return nil, err
	}
	bv, err := s.bulletVectors(ctx, uid)
	if err != nil || len(bv.vecs) == 0 {
		return []BulletDial{}, err
	}
	set := s.ConceptsFor(sub)
	if set == nil {
		return []BulletDial{}, nil
	}
	h := fnv.New64a()
	h.Write([]byte(strings.Join(bv.ids, ",")))
	for _, sp := range sub.Spokes {
		fmt.Fprintf(h, "|%s:%d", sp.ID, len(sp.Dir))
	}
	key := fmt.Sprintf("%x|%d|%s", h.Sum64(), sub.IndexVersion, s.now().UTC().Format(time.DateOnly))
	s.mu.Lock()
	if c, ok := s.dials[uid]; ok && c.key == key {
		s.mu.Unlock()
		return c.tags, nil
	}
	s.mu.Unlock()

	var mean []float64
	if s.Mean != nil {
		if mean, err = s.Mean(ctx); err != nil {
			slog.WarnContext(ctx, "bullet dials: archive mean", "err", err)
			mean = nil
		}
	}
	type dial struct {
		id, name string
		dir      []float64
	}
	var dials []dial
	for _, c := range set.List() {
		if d, z := vec.Normalize(c.Dir); z > 1e-9 {
			dials = append(dials, dial{c.ID, c.Name, d})
		}
	}
	tags := []BulletDial{}
	for i, b := range bv.vecs {
		c := b
		if len(mean) == len(b) {
			c = make([]float64, len(b))
			for j := range b {
				c[j] = b[j] - mean[j]
			}
		}
		u, z := vec.Normalize(c)
		if z <= 1e-9 {
			continue
		}
		best := BulletDial{Cos: DialFloor}
		for _, d := range dials {
			if len(d.dir) != len(u) {
				continue
			}
			if x := vec.Dot(u, d.dir); x >= best.Cos {
				best = BulletDial{BulletID: bv.ids[i], Dial: d.id, Name: d.name, Cos: x}
			}
		}
		if best.Dial != "" {
			tags = append(tags, best)
		}
	}
	s.mu.Lock()
	if s.dials == nil {
		s.dials = map[string]cachedDials{}
	}
	s.dials[uid] = cachedDials{key, tags}
	s.mu.Unlock()
	return tags, nil
}
