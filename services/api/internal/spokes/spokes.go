// Package spokes adds a profile's own steering spokes (JR-49) and attaches
// the dot products the client re-ranks with on a drag.
package spokes

import (
	"context"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"maps"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/core"
	"github.com/esharif20/wavelength/services/api/internal/search"
	"github.com/esharif20/wavelength/services/api/internal/steer"
	"github.com/esharif20/wavelength/services/api/internal/store"
	"github.com/esharif20/wavelength/services/api/internal/vec"
	"github.com/esharif20/wavelength/services/api/internal/verdict"
)

type Service struct {
	Core     *core.Service
	Profiles *search.Profiles
	Archive  *search.Archive
	Embed    search.Embedder
	// Hide is the eligibility kinds that hide (VERDICT_HIDE_KINDS).
	Hide verdict.HideKinds
	// Now is the clock for the verdict cache's age; nil is time.Now.
	Now func() time.Time

	// verdicts caches the inbox re-judging per owner, keyed by the profile
	// inputs that can change a verdict (rejudgeKey) and judged again in
	// full after RecentTTL, so a GET /inbox poll does not re-judge 30 days
	// of deliveries.
	mu       sync.Mutex
	verdicts map[string]cachedVerdicts
	judged   atomic.Int64 // jobs judged by rejudge (tests)
}

type cachedVerdicts struct {
	key string
	at  time.Time
	by  map[string]store.Verdict // event id
}

// rejudgeKey names one profile version: the subscription's index version
// (rules, spokes, weights), the avoid list, and the facts and skills to
// learn. Not the archive version: it moves on every Put, so while jobs
// stream in every request re-judged all ~28k jobs, 1.5 s (e2e-live #6).
func rejudgeKey(v search.View) string {
	var ids []string
	for _, a := range v.Profile.Avoid {
		ids = append(ids, a.ID)
	}
	f, _ := json.Marshal(struct {
		F *store.Facts
		L []string
	}{v.Profile.Facts, v.Profile.Learn})
	h := fnv.New64a()
	h.Write(f)
	return fmt.Sprintf("%d|%s|%x", v.Sub.IndexVersion, strings.Join(ids, ","), h.Sum64())
}

// Verdicts is core.Service.Verdicts: the current verdict of every
// archived job for uid's profile, cached per profile version.
func (s *Service) Verdicts(ctx context.Context, uid string, ids []string) (map[string]store.Verdict, error) {
	v, err := s.Profiles.Load(ctx, uid)
	if err != nil {
		return nil, err
	}
	jobs, err := s.Archive.Recent(ctx, search.RecentDays)
	if err != nil {
		return nil, err
	}
	mean, err := s.Archive.Mean(ctx, search.RecentDays)
	if err != nil {
		return nil, err
	}
	return s.rejudge(ctx, uid, v, only(jobs, ids), mean), nil
}

// only is the jobs named by ids. The inbox needs verdicts for its own
// deliveries, not the whole archive: after a weights save the cache key
// changes, and judging all 22k jobs took 1.2 s per save (lag.md R1).
func only(jobs []search.Job, ids []string) []search.Job {
	want := make(map[string]bool, len(ids))
	for _, id := range ids {
		want[id] = true
	}
	out := make([]search.Job, 0, len(ids))
	for _, j := range jobs {
		if want[j.EventID] {
			out = append(out, j)
		}
	}
	return out
}

// rejudge returns the one verdict (JR-59) for each of jobs, for the
// profile as it is now: an avoid phrase, a facts change or a new rule
// applies to deliveries already made, not only to new ones. The returned
// map may also hold jobs judged for earlier calls.
//
// For the same profile, only jobs not judged yet are judged (new
// arrivals), into a copy, since callers hold the old map. The whole set is
// judged again once the entry is RecentTTL old, which picks up the moved
// archive mean and refreshed cards.
func (s *Service) rejudge(ctx context.Context, uid string, v search.View, jobs []search.Job, mean []float64) map[string]store.Verdict {
	key, now := rejudgeKey(v), s.now()
	s.mu.Lock()
	c, ok := s.verdicts[uid]
	s.mu.Unlock()
	fresh := ok && c.key == key && now.Sub(c.at) < search.RecentTTL
	var missing []search.Job
	if fresh {
		for _, j := range jobs {
			if _, ok := c.by[j.EventID]; !ok {
				missing = append(missing, j)
			}
		}
		if len(missing) == 0 {
			return c.by
		}
	} else {
		missing, c = jobs, cachedVerdicts{key: key, at: now}
	}
	vj := search.JudgeFor(v, mean, v.Sub.Weights, v.Sub.Rules, s.Hide)
	by := make(map[string]store.Verdict, len(c.by)+len(missing))
	maps.Copy(by, c.by)
	for _, j := range missing {
		by[j.EventID] = vj.Judge(j.VerdictJob())
	}
	s.judged.Add(int64(len(missing)))
	s.mu.Lock()
	if s.verdicts == nil {
		s.verdicts = map[string]cachedVerdicts{}
	}
	s.verdicts[uid] = cachedVerdicts{key: key, at: c.at, by: by}
	s.mu.Unlock()
	return by
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// Added is the POST /profile/spokes answer.
type Added struct {
	Spoke    store.Spoke   `json:"spoke"`
	SpokeIDs []string      `json:"spoke_ids"`
	Dots     steer.SubDots `json:"dots"`
}

// Add embeds label and stores it as an own spoke. Its direction is set
// from the phrase when the profile sub is written (steer.OwnDir, against
// the CV base and the archive mean), so Add reads no archive scan.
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
	phrase, _ := vec.Normalize(vs[0])
	sp, sub, err := s.Core.AddSpoke(ctx, uid, label, phrase, phrase)
	if err != nil {
		return Added{}, err
	}
	set := core.ConceptSet(s.Profiles.Concepts, sub)
	return Added{Spoke: sp, SpokeIDs: set.IDs(), Dots: set.SubDots(v.Base)}, nil
}

// AddAvoid embeds label and stores it as an avoid phrase (JR-59). The raw
// phrase vector is kept: the verdict centres both sides itself.
func (s *Service) AddAvoid(ctx context.Context, uid, label string) (store.Spoke, error) {
	label, err := core.SpokeLabel(label)
	if err != nil {
		return store.Spoke{}, err
	}
	vs, err := s.Embed.Embed(ctx, []string{label})
	if err != nil {
		return store.Spoke{}, err
	}
	if len(vs) != 1 || len(vs[0]) != vec.Dim {
		return store.Spoke{}, fmt.Errorf("embed: bad vector for avoid phrase")
	}
	phrase, _ := vec.Normalize(vs[0])
	return s.Core.AddAvoid(ctx, uid, label, phrase)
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
	mean, err := s.Archive.Mean(ctx, search.RecentDays)
	if err != nil {
		return err
	}
	// Items carry the verdict as it is now (core.Inbox already dropped
	// those it hides, through Verdicts).
	var ids []string
	for _, g := range [][]core.InboxItem{in.Top, in.Below.Items, in.Older.Items, in.FromLinkedIn.Items} {
		for _, it := range g {
			ids = append(ids, it.EventID)
		}
	}
	verdicts := s.rejudge(ctx, uid, v, only(jobs, ids), mean)
	evVecs, bulletIDs := v.EvidenceBullets()
	d := v.Set.SubDots(v.Base)
	in.SpokeIDs, in.Dots = v.Set.IDs(), &d
	// The CV and target parts, for a live Stretch preview (lag.md R2).
	cv, target, err := s.Profiles.MixVectors(ctx, v)
	if err != nil {
		return err
	}
	if target != nil {
		m := v.Set.MixDots(cv, target, v.Profile.Stretch)
		in.Mix = &m
	}
	dot := func(items []core.InboxItem) []core.InboxItem {
		out := items[:0]
		for _, it := range items {
			if vd, ok := verdicts[it.EventID]; ok {
				vd := vd
				it.Verdict = &vd
			}
			if e, ok := vecs[it.EventID]; ok {
				ed := v.Set.EventDots(e, v.Base)
				if in.Mix != nil {
					ed.Mix = &[2]float64{vec.Dot(e, cv), vec.Dot(e, target)}
				}
				it.Dots = &ed
				it.MatchedSpoke = core.MatchedSpoke(in.SpokeIDs, ed.ED, v.Sub.Weights)
				it.EvidenceScore, it.Evidence = core.Evidence(e, evVecs, bulletIDs)
			}
			out = append(out, it)
		}
		return out
	}
	in.Top = dot(in.Top)
	in.Below.Items = dot(in.Below.Items)
	in.Older.Items = dot(in.Older.Items)
	in.FromLinkedIn.Items = dot(in.FromLinkedIn.Items)
	// JR-67: the best picks are ordered by evidence; the alert and
	// captured groups keep their own order.
	if bulletIDs != nil {
		all := func(core.InboxItem) bool { return true }
		ev := func(it core.InboxItem) float64 { return it.EvidenceScore }
		core.ReorderByEvidence(in.Top, all, ev)
		core.ReorderByEvidence(in.Older.Items, all, ev)
	}
	return nil
}

// PreviewTop is how many titles a preview lists.
const PreviewTop = 3

// Preview is what a phrase would add as an own spoke: Count open jobs
// (posted within RecentDays or undated, real titles, passing the owner's
// rules) within the gate of the phrase, and the Top closest titles.
type Preview struct {
	Label string   `json:"label"`
	Count int      `json:"count"`
	Top   []string `json:"top"`
}

// Preview embeds label once and reads the shared archive scan; it writes
// nothing. The web debounces it while the phrase is typed.
func (s *Service) Preview(ctx context.Context, uid, label string) (Preview, error) {
	label, err := core.SpokeLabel(label)
	if err != nil {
		return Preview{}, err
	}
	v, err := s.Profiles.Load(ctx, uid)
	if err != nil {
		return Preview{}, err
	}
	vs, err := s.Embed.Embed(ctx, []string{label})
	if err != nil {
		return Preview{}, err
	}
	if len(vs) != 1 || len(vs[0]) != vec.Dim {
		return Preview{}, fmt.Errorf("embed: bad vector for preview")
	}
	phrase, _ := vec.Normalize(vs[0])
	jobs, err := s.Archive.Recent(ctx, search.RecentDays)
	if err != nil {
		return Preview{}, err
	}
	mean, err := s.Archive.Mean(ctx, search.RecentDays)
	if err != nil {
		return Preview{}, err
	}
	out := Preview{Label: label, Top: []string{}}
	g := core.NewGate(mean, []store.Spoke{{ID: "preview", Phrase: phrase}}, map[string]float64{"preview": 1})
	if g == nil {
		return out, nil
	}
	rules := search.GateRules(v.Sub.Rules, g)
	now := s.Archive.Now().UTC()
	type near struct {
		title string
		c     float64
	}
	var hits []near
	seen := map[string]bool{}
	for _, j := range jobs {
		if j.Lifecycle == "closed" || len(j.Vector) != vec.Dim || search.JunkTitle(j.Title) ||
			search.Recency(j.PublishedAt, now, search.RecentDays) == search.PostedOld ||
			search.Removed(rules, search.Retag(j.Title, j.Attrs)) != "" {
			continue
		}
		c := g.Near(j.Vector)
		key := strings.ToLower(strings.Join(strings.Fields(j.Title+"|"+j.Company.Name), " "))
		if c < core.GateTau || seen[key] {
			continue
		}
		seen[key] = true
		hits = append(hits, near{strings.Join(strings.Fields(j.Title), " "), c})
	}
	sort.Slice(hits, func(i, k int) bool { return hits[i].c > hits[k].c })
	out.Count = len(hits)
	for i := 0; i < len(hits) && i < PreviewTop; i++ {
		out.Top = append(out.Top, hits[i].title)
	}
	return out, nil
}

// Scorer is core.Service.LiveScore: e·v.Vector for each archived job (the
// same steered vector search, the radar summary and the client's rescore
// use), from the shared Recent scan.
func (s *Service) Scorer(ctx context.Context, uid string) (func(string) (float64, bool), error) {
	v, err := s.Profiles.Load(ctx, uid)
	if err != nil {
		return nil, err
	}
	jobs, err := s.Archive.Recent(ctx, search.RecentDays)
	if err != nil {
		return nil, err
	}
	vecs := make(map[string][]float64, len(jobs))
	for _, j := range jobs {
		if len(j.Vector) == len(v.Vector) {
			vecs[j.EventID] = j.Vector
		}
	}
	return func(id string) (float64, bool) {
		e, ok := vecs[id]
		if !ok {
			return 0, false
		}
		return vec.Dot(e, v.Vector), true
	}, nil
}
