package verdict

import (
	"slices"
	"strconv"
	"strings"

	"github.com/esharif20/wavelength/services/api/internal/store"
)

// Stated is one requirement an ad states, as ingest tags it
// (services/ingest/internal/reqs).
type Stated struct {
	Kind      string `json:"kind"`
	Value     string `json:"value"`
	Subject   string `json:"subject,omitempty"`
	Essential bool   `json:"essential"`
	Quote     string `json:"quote"`
}

// Eligibility bands (JR-60). No percentages: a band and the sentence.
const (
	Eligible   = "eligible"
	Chance     = "have_a_chance"
	Blocked    = "blocked"
	NotChecked = "not_checked"
)

// Check statuses.
const (
	Met     = "met"
	Unmet   = "unmet"
	Unknown = "unknown"
)

// Check is one stated requirement held against the owner's facts.
type Check struct {
	Stated
	Status string `json:"status"`
}

// Eligibility is a job's band, every check behind it, and the check that
// blocks it (nil unless the band is Blocked).
type Eligibility struct {
	Band    string  `json:"band"`
	Checks  []Check `json:"checks,omitempty"`
	Blocker *Check  `json:"blocker,omitempty"`
}

var degreeRank = map[string]int{"degree": 1, "bachelor": 1, "master": 2, "phd": 3}
var classRank = map[string]int{"2:2": 1, "2:1": 2, "first": 3}
var nordic = []string{"swedish", "norwegian", "danish", "finnish", "icelandic"}

// Assess bands a job's stated requirements against facts. country is the
// job's country code, for a right-to-work line that names none. Only an
// essential requirement contradicted by an answered fact blocks; an
// unanswered fact or an unparsed value is Unknown and passes, labelled.
func Assess(stated []Stated, f *store.Facts, country string) Eligibility {
	if f == nil {
		f = &store.Facts{}
	}
	var e Eligibility
	chance := false
	for _, s := range stated {
		c := Check{Stated: s, Status: status(s, f, country)}
		e.Checks = append(e.Checks, c)
		switch {
		case c.Status == Unmet && s.Essential && e.Blocker == nil:
			b := c
			e.Blocker = &b
		case c.Status == Unmet:
			chance = true
		}
		// An ad asking one year is open to a graduate with internships:
		// the "have a chance" band the owner asked to see counted.
		if s.Kind == "years" && s.Essential && s.Value == "1" && c.Status != Met {
			chance = true
		}
	}
	switch {
	case len(stated) == 0:
		e.Band = NotChecked
	case e.Blocker != nil:
		e.Band = Blocked
	case chance:
		e.Band = Chance
	default:
		e.Band = Eligible
	}
	return e
}

func status(s Stated, f *store.Facts, country string) string {
	switch s.Kind {
	case "years":
		n, err := strconv.Atoi(s.Value)
		if err != nil {
			return Unknown
		}
		if n == 0 {
			return Met
		}
		if f.YearsExperience == nil {
			return Unknown
		}
		return metIf(*f.YearsExperience >= n)
	case "degree":
		have, ok := degreeRank[f.DegreeLevel]
		want, ok2 := degreeRank[s.Value]
		if !ok || !ok2 {
			return Unknown
		}
		return metIf(have >= want)
	case "degree_class":
		have, ok := classRank[f.DegreeClass]
		want, ok2 := classRank[s.Value]
		if !ok || !ok2 {
			return Unknown
		}
		return metIf(have >= want)
	case "grad_window":
		lo, hi, ok := window(s.Value)
		if !ok || f.GradYear == 0 {
			return Unknown
		}
		return metIf(f.GradYear >= lo && f.GradYear <= hi)
	case "right_to_work":
		if f.RightToWork == nil {
			return Unknown
		}
		c := s.Value
		if c == "" {
			c = strings.ToLower(country)
		}
		if c == "" {
			return Unknown
		}
		return metIf(holds(f.RightToWork, c))
	case "sponsorship":
		if f.NeedsSponsorship != nil {
			return metIf(!*f.NeedsSponsorship)
		}
		if f.RightToWork != nil && country != "" {
			if holds(f.RightToWork, strings.ToLower(country)) {
				return Met
			}
		}
		return Unknown
	case "nationality":
		if f.Nationalities == nil {
			return Unknown
		}
		return metIf(holds(f.Nationalities, s.Value))
	case "clearance":
		// "Must be eligible for SC" turns on nationality and residence, not
		// on holding one now, so a missing clearance never blocks.
		if holds(f.Clearances, s.Value) {
			return Met
		}
		return Unknown
	case "language":
		if f.Languages == nil {
			return Unknown
		}
		if s.Value == "nordic" {
			for _, l := range nordic {
				if holds(f.Languages, l) {
					return Met
				}
			}
			return Unmet
		}
		return metIf(holds(f.Languages, s.Value))
	}
	return Unknown
}

func metIf(ok bool) string {
	if ok {
		return Met
	}
	return Unmet
}

func holds(list []string, v string) bool {
	return slices.ContainsFunc(list, func(x string) bool { return strings.EqualFold(x, v) })
}

// window reads "2026" or "2025-2026".
func window(v string) (lo, hi int, ok bool) {
	a, b, two := strings.Cut(v, "-")
	lo, err := strconv.Atoi(a)
	if err != nil {
		return 0, 0, false
	}
	hi = lo
	if two {
		if hi, err = strconv.Atoi(b); err != nil {
			return 0, 0, false
		}
	}
	return lo, hi, true
}

// HideKinds lists the requirement kinds whose block hides a job. It starts
// empty: a kind is switched on only after the labelled set shows near-zero
// false blocks for it (eval_test.go), so until then a blocked job is shown,
// banded, with its sentence.
type HideKinds map[string]bool

// ParseHideKinds reads VERDICT_HIDE_KINDS ("degree,language").
func ParseHideKinds(s string) HideKinds {
	h := HideKinds{}
	for _, k := range strings.Split(s, ",") {
		if k = strings.TrimSpace(k); k != "" {
			h[k] = true
		}
	}
	return h
}

// Hides reports whether e is hidden under h.
func (h HideKinds) Hides(e Eligibility) bool {
	return e.Blocker != nil && h[e.Blocker.Kind]
}
