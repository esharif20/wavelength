// Package companysig is the company signal (owner ask, 2026-12-03): per
// company, facts only, never a "good company" score. From the archive:
// open roles now, roles posted in the last 30 days against the 30 before
// (hiring growth), and the boards its jobs are seen on. From Wikidata,
// when the company's name matches a business there: employee count and
// founding year, cached 30 days. From these a size band and a growth
// arrow, shown as one chip on job rows ("Scale-up ↑").
package companysig

import (
	"net/url"
	"sort"
	"strings"
	"time"
)

// Size bands. Unknown is the honest answer when Wikidata has no count.
const (
	BandStartup = "startup"  // under 50 employees
	BandScaleUp = "scale-up" // 50 to 999
	BandLarge   = "large"    // 1000 and over
	BandUnknown = "unknown"
)

// BandOf is the size band of an employee count (0: unknown).
func BandOf(employees int) string {
	switch {
	case employees <= 0:
		return BandUnknown
	case employees < 50:
		return BandStartup
	case employees < 1000:
		return BandScaleUp
	}
	return BandLarge
}

// Growth arrows.
const (
	GrowthUp   = "up"
	GrowthDown = "down"
)

// Growth thresholds. The archive holds open jobs only: a role posted 40
// days ago and already filled is gone, so the earlier window is
// undercounted and growth leans up. The bar is therefore 2x, not 1.5x,
// and a window needs MinRoles before it says anything.
const (
	MinRoles    = 5
	GrowthRatio = 2.0
)

// GrowthOf is the arrow for roles posted in the last 30 days (recent)
// against the 30 before (prior): "" when flat or too few to say.
func GrowthOf(recent, prior int) string {
	switch {
	case recent >= MinRoles && float64(recent) >= GrowthRatio*float64(prior):
		return GrowthUp
	case prior >= MinRoles && float64(recent)*GrowthRatio <= float64(prior):
		return GrowthDown
	}
	return ""
}

// Posting is the part of an archived job a signal reads.
type Posting struct {
	CompanyID, CompanyName string
	Title, URL             string
	PublishedAt            string
	Closed                 bool
}

// Signal is one company's facts. Employees and Founded are 0 when unknown.
type Signal struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Open      int      `json:"open"`
	Recent    int      `json:"posted_30d"`
	Prior     int      `json:"posted_prev_30d"`
	Boards    []string `json:"boards"`
	Employees int      `json:"employees,omitempty"`
	Founded   int      `json:"founded,omitempty"`
	Wikidata  string   `json:"wikidata,omitempty"`
	Band      string   `json:"band"`
	Growth    string   `json:"growth,omitempty"`
}

// Build computes every company's signal from the archive's jobs and the
// cached Wikidata facts (by NameKey). A company's repeated postings (the
// same title on two boards, a re-keyed twin) count once.
func Build(now time.Time, jobs []Posting, facts map[string]Facts) map[string]Signal {
	type acc struct {
		Signal
		seen   map[string]bool
		boards map[string]bool
	}
	by := map[string]*acc{}
	for _, j := range jobs {
		if j.CompanyID == "" || j.Closed {
			continue
		}
		a := by[j.CompanyID]
		if a == nil {
			a = &acc{Signal: Signal{ID: j.CompanyID, Name: strings.Join(strings.Fields(j.CompanyName), " ")}, seen: map[string]bool{}, boards: map[string]bool{}}
			by[j.CompanyID] = a
		}
		a.boards[Board(j.URL)] = true
		key := strings.ToLower(strings.Join(strings.Fields(j.Title), " "))
		if a.seen[key] {
			continue
		}
		a.seen[key] = true
		a.Open++
		if t, ok := posted(j.PublishedAt); ok {
			switch age := now.Sub(t); {
			case age <= 30*24*time.Hour:
				a.Recent++
			case age <= 60*24*time.Hour:
				a.Prior++
			}
		}
	}
	out := make(map[string]Signal, len(by))
	for id, a := range by {
		s := a.Signal
		for b := range a.boards {
			s.Boards = append(s.Boards, b)
		}
		sort.Strings(s.Boards)
		if f, ok := facts[NameKey(s.Name)]; ok && !f.Ambiguous {
			s.Employees, s.Founded, s.Wikidata = f.Employees, f.Founded, f.QID
		}
		s.Band = BandOf(s.Employees)
		s.Growth = GrowthOf(s.Recent, s.Prior)
		out[id] = s
	}
	return out
}

// posted parses a posting date; the zero time some boards send is none.
func posted(s string) (time.Time, bool) {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil || t.Year() < 2000 {
		return time.Time{}, false
	}
	return t, true
}

// Board names the job board a posting URL is on; a company's own careers
// site is "careers".
func Board(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return "careers"
	}
	h := strings.ToLower(u.Hostname())
	for _, b := range []struct{ host, name string }{
		{"greenhouse.io", "greenhouse"}, {"ashbyhq.com", "ashby"}, {"lever.co", "lever"},
		{"workable.com", "workable"}, {"ycombinator.com", "hn"}, {"smartrecruiters.com", "smartrecruiters"},
		{"workdayjobs.com", "workday"}, {"teamtailor.com", "teamtailor"}, {"recruitee.com", "recruitee"},
	} {
		if h == b.host || strings.HasSuffix(h, "."+b.host) {
			return b.name
		}
	}
	return "careers"
}

// NameKey is how a company name is looked up in the facts cache.
func NameKey(name string) string { return strings.ToLower(strings.Join(strings.Fields(name), " ")) }
