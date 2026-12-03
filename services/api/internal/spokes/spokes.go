// Package spokes adds a profile's own steering spokes (JR-49) and attaches
// the dot products the client re-ranks with on a drag.
package spokes

import (
	"context"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"sort"
	"strings"
	"sync"

	"github.com/esharif20/wavelength/services/api/internal/core"
	"github.com/esharif20/wavelength/services/api/internal/search"
	"github.com/esharif20/wavelength/services/api/internal/steer"
	"github.com/esharif20/wavelength/services/api/internal/store"
	"github.com/esharif20/wavelength/services/api/internal/vec"
	"github.com/esharif20/wavelength/services/api/internal/verdict"
)

// ContrastTop is how many of the profile's current top results the phrase
// is contrasted against.
const ContrastTop = 50

type Service struct {
	Core     *core.Service
	Profiles *search.Profiles
	Archive  *search.Archive
	Embed    search.Embedder
	// Hide is the eligibility kinds that hide (VERDICT_HIDE_KINDS).
	Hide verdict.HideKinds

	// verdicts caches the inbox re-judging per owner, keyed by every input
	// that can change a verdict (rejudgeKey), so a GET /inbox poll does
	// not re-judge 30 days of deliveries.
	mu       sync.Mutex
	verdicts map[string]cachedVerdicts
}

type cachedVerdicts struct {
	key string
	by  map[string]store.Verdict // event id
}

// rejudgeKey names one profile version: the subscription's index version
// (rules, spokes, weights), the avoid list, the facts and skills to learn,
// and the archive version the vectors and mean came from.
func rejudgeKey(v search.View, archiveVersion uint64) string {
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
	return fmt.Sprintf("%d|%d|%s|%x", v.Sub.IndexVersion, archiveVersion, strings.Join(ids, ","), h.Sum64())
}

// Verdicts is core.Service.Verdicts: the current verdict of every
// archived job for uid's profile, cached per profile version.
func (s *Service) Verdicts(ctx context.Context, uid string) (map[string]store.Verdict, error) {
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
	return s.rejudge(ctx, uid, v, jobs, mean), nil
}

// rejudge returns the one verdict (JR-59) for every archived job, for the
// profile as it is now: an avoid phrase, a facts change or a new rule
// applies to deliveries already made, not only to new ones.
func (s *Service) rejudge(ctx context.Context, uid string, v search.View, jobs []search.Job, mean []float64) map[string]store.Verdict {
	key := rejudgeKey(v, s.Archive.Version())
	s.mu.Lock()
	if c, ok := s.verdicts[uid]; ok && c.key == key {
		s.mu.Unlock()
		return c.by
	}
	s.mu.Unlock()
	vj := search.JudgeFor(v, mean, v.Sub.Weights, v.Sub.Rules, s.Hide)
	by := make(map[string]store.Verdict, len(jobs))
	for _, j := range jobs {
		by[j.EventID] = vj.Judge(j.VerdictJob())
	}
	s.mu.Lock()
	if s.verdicts == nil {
		s.verdicts = map[string]cachedVerdicts{}
	}
	s.verdicts[uid] = cachedVerdicts{key: key, by: by}
	s.mu.Unlock()
	return by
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
	phrase, _ := vec.Normalize(vs[0])
	sp, sub, err := s.Core.AddSpoke(ctx, uid, label, dir, phrase)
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
		if search.Removed(v.Sub.Rules, search.Retag(r.Title, r.Attrs)) != "" {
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
	mean, err := s.Archive.Mean(ctx, search.RecentDays)
	if err != nil {
		return err
	}
	// Items carry the verdict as it is now (core.Inbox already dropped
	// those it hides, through Verdicts).
	verdicts := s.rejudge(ctx, uid, v, jobs, mean)
	evVecs, bulletIDs := v.EvidenceBullets()
	d := v.Set.SubDots(v.Base)
	in.SpokeIDs, in.Dots = v.Set.IDs(), &d
	dot := func(items []core.InboxItem) []core.InboxItem {
		out := items[:0]
		for _, it := range items {
			if vd, ok := verdicts[it.EventID]; ok {
				vd := vd
				it.Verdict = &vd
			}
			if e, ok := vecs[it.EventID]; ok {
				ed := v.Set.EventDots(e, v.Base)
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
