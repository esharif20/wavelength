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
	"sort"
	"strings"
	"time"

	"github.com/esharif20/wavelength/libs/go/jobclass"
	"github.com/esharif20/wavelength/services/api/internal/core"
	"github.com/esharif20/wavelength/services/api/internal/search"
	"github.com/esharif20/wavelength/services/api/internal/store"
	"github.com/esharif20/wavelength/services/api/internal/vec"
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

// Retag applies the JR-35 title rules to an archived job's stored tags: the
// title's level and field win; a title that names neither keeps the tag.
func Retag(title string, attrs map[string]string) map[string]string {
	out := make(map[string]string, len(attrs)+2)
	for k, v := range attrs {
		out[k] = v
	}
	if s := jobclass.TitleSeniority(title); s != "" {
		out["seniority"] = s
	}
	if f := jobclass.Field(title, ""); f != "" {
		out["field"] = f
	}
	// The role type is read from the retagged level, so a stored tag that
	// predates JR-51 cannot leave a job unclassified.
	out["role_type"] = jobclass.RoleType(title, out["seniority"])
	return out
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
	bar := v.Sub.Threshold
	// The profile vector mixes in the target role only when there is one
	// (core.MixBase); say so when a stretch was set with no target.
	res.Stats.StretchIgnored = v.Profile.Stretch > 0 && v.Profile.TargetRole == ""
	now := f.Now().UTC()
	type cand struct {
		j     search.Job
		attrs map[string]string
		score float64
		dated bool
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
		attrs := Retag(j.Title, j.Attrs)
		if res.Stats.ByRoleType == nil {
			res.Stats.ByRoleType = map[string]int{}
		}
		res.Stats.ByRoleType[attrs["role_type"]]++
		if search.Removed(v.Sub.Rules, attrs) != "" {
			continue
		}
		res.Stats.PassedRules++
		sc := vec.Dot(j.Vector, v.Vector)
		if sc >= bar {
			above = append(above, cand{j, attrs, sc, rec == search.PostedRecent})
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
	limit := v.Profile.DailyCap
	if limit <= 0 {
		limit = defaultCap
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
				CompanyID: c.j.Company.ID, CompanyName: c.j.Company.Name, Attrs: c.attrs, Vector: c.j.Vector, Score: c.score})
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
