// Package fill is the new-profile inbox fill (JR-41). Live matching only
// sees jobs as they arrive, so a profile made after the morning sweep would
// see nothing until the boards change. On a CV upload (and on demand) the
// last Days of open archived jobs are replayed through the same hard rules
// and bar as the matcher, with the JR-35 title rules applied again (the
// archived tags predate them), and the best up to the daily cap are
// delivered.
package fill

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/core"
	"github.com/esharif20/wavelength/services/api/internal/search"
	"github.com/esharif20/wavelength/services/api/internal/steer"
	"github.com/esharif20/wavelength/services/api/internal/store"
	"github.com/esharif20/wavelength/services/api/internal/vec"
	"github.com/esharif20/wavelength/services/api/internal/verdict"
)

// Days of archive replayed (by arrival day). A job is archived when first
// seen and again only when it changes, so an open posting first seen weeks
// ago is still in this window; recency is then judged by its posted date.
const Days = search.RecentDays

const defaultCap = 8

// DryRunList is how many picks a dry run lists.
const DryRunList = 20

type Filler struct {
	Profiles *search.Profiles
	Archive  *search.Archive
	Core     *core.Service
	Now      func() time.Time
	// Hide is the eligibility kinds that hide (VERDICT_HIDE_KINDS).
	Hide verdict.HideKinds

	// Queued fills (POST /push/fill) run one at a time, and a message for
	// a profile state already filled is dropped: Pub/Sub redelivers, and
	// on 2026-12-03 retries of one fill queued behind an OOM-looping api.
	mu   sync.Mutex
	done map[string]string // uid -> key of the last queued fill
}

// stateKey names the profile state a fill depends on: the profile
// subscription and its index version, which every change of rules,
// weights, bar or CV bumps.
func (f *Filler) stateKey(ctx context.Context, uid string) (string, error) {
	p, err := f.Profiles.Store.GetProfile(ctx, uid)
	if err != nil {
		return "", err
	}
	sub, err := f.Profiles.Store.GetSubscription(ctx, p.SubID)
	if err != nil {
		return "", err
	}
	// The verdict's own inputs (avoid list, facts) change no index version
	// but change what a fill picks, so they are part of the state.
	var avoid []string
	for _, a := range p.Avoid {
		avoid = append(avoid, a.ID)
	}
	facts, _ := json.Marshal(p.Facts)
	h := fnv.New64a()
	h.Write(facts)
	return fmt.Sprintf("%s@%d|%s|%x", sub.ID, sub.IndexVersion, strings.Join(avoid, ","), h.Sum64()), nil
}

// RunQueued runs a queued fill for uid unless the same profile state was
// already filled; skipped reports a dropped duplicate.
func (f *Filler) RunQueued(ctx context.Context, uid string) (res Result, skipped bool, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	key, err := f.stateKey(ctx, uid)
	if errors.Is(err, store.ErrNotFound) {
		return res, false, &core.Error{Code: "not_found", Message: "no profile"}
	}
	if err != nil {
		return res, false, err
	}
	if f.done[uid] == key {
		return res, true, nil
	}
	if res, err = f.Run(ctx, uid, true); err != nil {
		return res, false, err
	}
	if f.done == nil {
		f.done = map[string]string{}
	}
	f.done[uid] = key
	return res, false, nil
}

// Pick is a job the fill chose, as the dry run reports it.
type Pick struct {
	EventID string  `json:"event_id"`
	Title   string  `json:"title"`
	Company string  `json:"company"`
	Score   float64 `json:"score"`
}

type Result struct {
	Stats store.FillStats `json:"fill_stats"`
	Picks []Pick          `json:"picks"`
	// Delivered is how many picks became new Deliveries (0 on a dry run).
	Delivered int `json:"delivered"`
}

// Retag is search.Retag (shared with search and spokes).
func Retag(title string, attrs map[string]string) map[string]string {
	return search.Retag(title, attrs)
}

func norm(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }

// Run replays the archive for uid's profile. With deliver false it only
// reports what it would pick.
func (f *Filler) Run(ctx context.Context, uid string, deliver bool) (Result, error) {
	var res Result
	v, err := f.Profiles.Load(ctx, uid)
	if err != nil {
		return res, err
	}
	jobs, err := f.Archive.Recent(ctx, Days)
	if err != nil {
		return res, err
	}
	mean, err := f.Archive.Mean(ctx, Days)
	if err != nil {
		return res, err
	}
	vj := search.JudgeFor(v, mean, v.Sub.Weights, v.Sub.Rules, f.Hide)
	bar := v.Sub.Threshold
	// Radar v2: the dials add to the CV match and the bar is the CV
	// match's own (core.JobSet); nil without a core keeps v.Vector.
	var set *steer.Set
	if f.Core != nil {
		set = f.Core.JobSet(ctx, v.Sub)
	}
	// Stretch scales the positively weighted interest phrases
	// (core.OwnScale); say so when one was set with none to scale.
	res.Stats.StretchIgnored = v.Profile.Stretch > 0 && !core.HasAim(v.Sub)
	now := f.Now().UTC()
	type cand struct {
		j     search.Job
		attrs map[string]string
		score float64
		cv    float64
		parts map[string]float64
		dated bool
		ev    float64
	}
	var above []cand
	for _, j := range jobs {
		if j.Lifecycle == "closed" || len(j.Vector) != len(v.Vector) {
			continue
		}
		rec := search.Recency(j.PublishedAt, now, search.RecentDays)
		if rec == search.PostedOld {
			res.Stats.TooOld++
			continue
		}
		if search.JunkTitle(j.Title) {
			res.Stats.JunkTitle++
			continue
		}
		res.Stats.Open++
		attrs := search.RetagJob(j)
		if res.Stats.ByRoleType == nil {
			res.Stats.ByRoleType = map[string]int{}
		}
		res.Stats.ByRoleType[attrs["role_type"]]++
		switch vd := vj.Judge(j.VerdictJob()); {
		case vd.Show:
		case vd.Reason == search.RuleInterest:
			res.Stats.Gated++
			continue
		case vd.Reason == search.RuleAvoid:
			res.Stats.Avoided++
			continue
		default:
			continue
		}
		res.Stats.PassedRules++
		sc, ok := vec.Dot(j.Vector, v.Vector), false
		cos, parts := sc, map[string]float64(nil)
		if set != nil {
			sc, cos, parts = core.JobScore(set, j.Vector, v.Base, v.Sub.Weights)
			ok = core.Live{Score: sc, CV: cos, Additive: set.Additive()}.Above(bar)
		} else {
			ok = sc >= bar
		}
		if ok {
			above = append(above, cand{j: j, attrs: attrs, score: sc, cv: cos, parts: parts, dated: rec == search.PostedRecent})
		}
	}
	res.Stats.AboveBar = len(above)
	// Dated postings first, then those with no usable date; best score first
	// within each.
	sort.Slice(above, func(i, k int) bool {
		if above[i].dated != above[k].dated {
			return above[i].dated
		}
		if above[i].score != above[k].score {
			return above[i].score > above[k].score
		}
		return above[i].j.EventID < above[k].j.EventID
	})
	// JR-67: the picks come from the best core.ReorderTop ordered by
	// evidence (the CV bullets matching each job best), dated ones first.
	if evVecs, ids := v.EvidenceBullets(); ids != nil {
		for i := range above {
			above[i].ev, _ = core.Evidence(above[i].j.Vector, evVecs, ids)
		}
		dated := func(c cand) bool { return c.dated }
		undated := func(c cand) bool { return !c.dated }
		ev := func(c cand) float64 { return c.ev }
		core.ReorderByEvidence(above, dated, ev)
		core.ReorderByEvidence(above, undated, ev)
	}
	limit := v.Profile.DailyCap
	if limit <= 0 {
		limit = defaultCap
	}
	// Radar v2: each raised dial's best job goes first (core.ReservedPicks,
	// the inbox's reserved slots), so a raised dial is never left without
	// its job to pick; the rest keep the evidence order above.
	pc := make([]core.PickCand, len(above))
	for i, c := range above {
		tier := 0
		if c.dated {
			tier = 1
		}
		pc[i] = core.PickCand{ID: c.j.EventID, Score: c.score, CV: c.cv, Parts: c.parts, Tier: tier}
	}
	if res := core.ReservedPicks(pc, limit, v.Sub.Weights); len(res) > 0 {
		first := make([]bool, len(above))
		ordered := make([]cand, 0, len(above))
		for _, i := range res {
			first[i], ordered = true, append(ordered, above[i])
		}
		for i, c := range above {
			if !first[i] {
				ordered = append(ordered, c)
			}
		}
		above = ordered
	}
	// A dry run lists up to DryRunList so a reviewer sees what sits just
	// below the cap too; only the first limit are ever delivered.
	list := limit
	if !deliver && DryRunList > list {
		list = DryRunList
	}
	picks := []core.FillPick{}
	res.Picks = []Pick{}
	// One job posted once per office is several Events with the same company
	// and title; the inbox should show it once, at its best score.
	seen := map[string]bool{}
	i := 0
	for _, c := range above {
		if i == list {
			break
		}
		key := norm(c.j.Company.Name) + "|" + norm(c.j.Title)
		if seen[key] {
			continue
		}
		seen[key] = true
		res.Picks = append(res.Picks, Pick{EventID: c.j.EventID, Title: c.j.Title, Company: c.j.Company.Name, Score: c.score})
		if i < limit {
			picks = append(picks, core.FillPick{EventID: c.j.EventID, Title: c.j.Title, URL: c.j.URL, PublishedAt: c.j.PublishedAt,
				CompanyID: c.j.Company.ID, CompanyName: c.j.Company.Name, Attrs: c.attrs, Vector: c.j.Vector, Score: c.score,
				Skills: c.j.Skills, Stated: c.j.Stated, Salary: payJSON(c.j.Pay)})
		}
		i++
	}
	res.Stats.Picked = len(picks)
	res.Stats.At = now
	if !deliver {
		return res, nil
	}
	if res.Delivered, err = f.Core.DeliverFill(ctx, v.Sub.ID, bar, picks); err != nil {
		return res, err
	}
	return res, f.Core.SetFillStats(ctx, uid, res.Stats)
}

func payJSON(p *search.Pay) json.RawMessage {
	if p == nil {
		return nil
	}
	b, _ := json.Marshal(p)
	return b
}
