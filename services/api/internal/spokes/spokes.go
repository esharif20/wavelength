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

	"github.com/esharif20/wavelength/services/api/internal/aim"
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

// Add embeds text (label when empty) and stores it as an own spoke named
// label. Its direction is set from the phrase when the profile sub is
// written (steer.OwnDir, against the CV base and the archive mean), so Add
// reads no archive scan.
func (s *Service) Add(ctx context.Context, uid, label, text string) (Added, error) {
	label, err := core.SpokeLabel(label)
	if err != nil {
		return Added{}, err
	}
	text, err = embedText(label, text)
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
	vs, err := s.Embed.Embed(ctx, []string{text})
	if err != nil {
		return Added{}, err
	}
	if len(vs) != 1 || len(vs[0]) != vec.Dim {
		return Added{}, fmt.Errorf("embed: bad vector for spoke")
	}
	phrase, _ := vec.Normalize(vs[0])
	sp, sub, err := s.Core.AddSpokeText(ctx, uid, label, text, phrase, phrase)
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
	at := make(map[string]int, len(jobs))
	for i, j := range jobs {
		if len(j.Vector) == len(v.Base) {
			vecs[j.EventID] = j.Vector
		}
		at[j.EventID] = i
	}
	// The label must agree with the job's field (core.MatchedSpoke).
	field := func(id string) string { return search.RetagJob(jobs[at[id]])["field"] }
	spokeFields := core.SpokeFields(v.Sub.Spokes)
	mean, err := s.Archive.Mean(ctx, search.RecentDays)
	if err != nil {
		return err
	}
	// Items carry the verdict as it is now (core.Inbox already dropped
	// those it hides, through Verdicts).
	var ids []string
	for _, g := range [][]core.InboxItem{in.Top, in.Below.Items, in.Older.Items, in.FromLinkedIn.Items, in.UnderBar.Items} {
		for _, it := range g {
			ids = append(ids, it.EventID)
		}
	}
	verdicts := s.rejudge(ctx, uid, v, only(jobs, ids), mean)
	evVecs, bulletIDs := v.EvidenceBullets()
	// The dots carry the dials' stats, so the client scores additively.
	set := s.jobSet(ctx, v)
	if set == nil {
		set = v.Set
	}
	d := set.SubDots(v.Base)
	in.SpokeIDs, in.Dots = set.IDs(), &d
	// The Stretch the dots were made at, for a live Stretch preview
	// (lag.md R2, steer.Rebase).
	in.Mix = &steer.MixDots{Stretch: v.Sub.Stretch}
	dot := func(items []core.InboxItem) []core.InboxItem {
		out := items[:0]
		for _, it := range items {
			if vd, ok := verdicts[it.EventID]; ok {
				vd := vd
				it.Verdict = &vd
			}
			if e, ok := vecs[it.EventID]; ok {
				ed := set.EventDots(e, v.Base)
				it.Dots = &ed
				it.MatchedSpoke = core.MatchedSpoke(in.SpokeIDs, ed.ED, v.Sub.Weights, spokeFields, field(it.EventID))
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
	in.UnderBar.Items = dot(in.UnderBar.Items)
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

// MaxText bounds a spoke's embedded text.
const MaxText = 200

// embedText is what to embed for label: text when given, else label.
func embedText(label, text string) (string, error) {
	t := strings.Join(strings.Fields(text), " ")
	if t == "" {
		return label, nil
	}
	if len([]rune(t)) > MaxText {
		return "", &core.Error{Code: "bad_label", Message: fmt.Sprintf("text is at most %d characters", MaxText)}
	}
	return t, nil
}

// Preview embeds label once and reads the shared archive scan; it writes
// nothing. The web debounces it while the phrase is typed. The phrase is
// previewed at the weight a typed interest starts at (aim.Open).
func (s *Service) Preview(ctx context.Context, uid, label string) (Preview, error) {
	label, err := core.SpokeLabel(label)
	if err != nil {
		return Preview{}, err
	}
	v, err := s.Profiles.Load(ctx, uid)
	if err != nil {
		return Preview{}, err
	}
	ph, err := s.embed(ctx, []string{label})
	if err != nil {
		return Preview{}, err
	}
	sc, err := s.scan(ctx)
	if err != nil {
		return Preview{}, err
	}
	out := sc.preview(v, ph[0], aim.Open.Weight())
	out.Label = label
	return out, nil
}

// embed returns the unit vectors of texts, in order.
func (s *Service) embed(ctx context.Context, texts []string) ([][]float64, error) {
	vs, err := s.Embed.Embed(ctx, texts)
	if err != nil {
		return nil, err
	}
	if len(vs) != len(texts) {
		return nil, fmt.Errorf("embed: %d vectors for %d texts", len(vs), len(texts))
	}
	for i, x := range vs {
		if len(x) != vec.Dim {
			return nil, fmt.Errorf("embed: bad vector for preview")
		}
		vs[i], _ = vec.Normalize(x)
	}
	return vs, nil
}

// scanned is the archive scan one request previews against.
type scanned struct {
	jobs []search.Job
	mean []float64
	now  time.Time
}

func (s *Service) scan(ctx context.Context) (scanned, error) {
	jobs, err := s.Archive.Recent(ctx, search.RecentDays)
	if err != nil {
		return scanned{}, err
	}
	mean, err := s.Archive.Mean(ctx, search.RecentDays)
	if err != nil {
		return scanned{}, err
	}
	return scanned{jobs: jobs, mean: mean, now: s.Archive.Now().UTC()}, nil
}

// preview is what phrase would add as an own spoke at weight w, as the
// inbox would see it: open jobs (posted within RecentDays or undated, real
// titles, passing the owner's rules) within the gate of the phrase AND
// over the owner's bar once the phrase counts w·(1+stretch) along its
// direction (core.OwnScale, steer.OwnDir). Top are the closest titles.
func (sc scanned) preview(v search.View, phrase []float64, w float64) Preview {
	out := Preview{Top: []string{}}
	g := core.NewGate(sc.mean, []store.Spoke{{ID: "preview", Phrase: phrase}}, map[string]float64{"preview": 1})
	if g == nil {
		return out
	}
	rules := search.GateRules(v.Sub.Rules, g)
	dir := steer.OwnDir(phrase, v.Base, sc.mean)
	k := w * core.OwnScale(v.Sub)
	bar := v.Sub.Threshold
	type near struct {
		title string
		c     float64
	}
	var hits []near
	seen := map[string]bool{}
	for _, j := range sc.jobs {
		if j.Lifecycle == "closed" || len(j.Vector) != vec.Dim || len(v.Vector) != vec.Dim || search.JunkTitle(j.Title) ||
			search.Recency(j.PublishedAt, sc.now, search.RecentDays) == search.PostedOld ||
			search.Removed(rules, search.RetagJob(j)) != "" {
			continue
		}
		c := g.Near(j.Vector)
		key := strings.ToLower(strings.Join(strings.Fields(j.Title+"|"+j.Company.Name), " "))
		if c < core.GateTau || seen[key] || vec.Dot(j.Vector, v.Vector)+k*vec.Dot(j.Vector, dir) < bar {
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
	return out
}

// Scorer is core.Service.LiveScore: each archived job's score for uid's
// profile as core.JobScore gives it (the additive dials, as the client's
// rescore), from the shared Recent scan.
func (s *Service) Scorer(ctx context.Context, uid string) (func(string) (core.Live, bool), error) {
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
	set := s.jobSet(ctx, v)
	return func(id string) (core.Live, bool) {
		e, ok := vecs[id]
		if !ok {
			return core.Live{}, false
		}
		if set == nil {
			x := vec.Dot(e, v.Vector)
			return core.Live{Score: x, CV: x}, true
		}
		sc, cos, parts := core.JobScore(set, e, v.Base, v.Sub.Weights)
		return core.Live{Score: sc, CV: cos, Additive: set.Additive(), Parts: parts}, true
	}, nil
}

// jobSet is the Set v's profile is scored with (core.JobSet), or v.Set
// when there is no core.
func (s *Service) jobSet(ctx context.Context, v search.View) *steer.Set {
	if s.Core == nil {
		return v.Set
	}
	if set := s.Core.JobSet(ctx, v.Sub); set != nil {
		return set
	}
	return v.Set
}
