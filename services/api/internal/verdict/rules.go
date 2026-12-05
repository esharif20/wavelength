package verdict

import (
	"slices"
	"strconv"
	"strings"

	"github.com/esharif20/wavelength/libs/go/jobclass"

	"github.com/esharif20/wavelength/services/api/internal/store"
)

// Rule names reported for a job a hard rule removed.
const (
	RuleSeniority = "seniority"
	RuleCountry   = "country"
	RuleVisa      = "visa"
	RuleField     = "field"
	RuleRoleType  = "role_type"
	// RuleInterest: the relevance gate (Gate) found the job near none
	// of the profile's positively weighted own spokes, with no tech title.
	RuleInterest = "interest"
	// RuleAvoid: the job is near one of the profile's avoid phrases.
	RuleAvoid = "avoid"
	// RuleEligible: the ad states a must-have the owner's facts contradict,
	// and hiding is switched on for that kind.
	RuleEligible = "eligibility"
)

// Retag applies the JR-35 title rules to a job's stored tags: the title's
// level and field win, a title that names neither keeps the stored tag,
// and the role type is read from the result. Archived tags predate JR-35
// (a "Senior ..." job stored as junior), so the fill, search and spokes
// all judge rules on Retag's attrs, as the matcher does on fresh tags.
func Retag(title string, attrs map[string]string) map[string]string {
	return RetagStated(title, attrs, nil)
}

// RetagStated is Retag that also holds the role type to the years the ad
// states: a Junior or Graduate title asking 2+ years is Experienced
// (jobclass.WithStatedYears). Archived jobs carry Stated since ingest
// tagged it, so search and the fill apply the rule ingest now applies.
func RetagStated(title string, attrs map[string]string, stated []Stated) map[string]string {
	out := make(map[string]string, len(attrs)+3)
	for k, v := range attrs {
		out[k] = v
	}
	if s := titleSeniority(title); s != "" {
		out["seniority"] = s
	}
	if f := titleField(title); f != "" {
		out["field"] = f
	}
	rt := jobclass.WithStatedYears(roleType(title, out["seniority"]), MinYears(stated))
	// Ingest read an unstated job as entry level from its ad (level_source
	// "inferred"): keep that type while the title still states no level and
	// the ad asks at most jobclass.EntryMaxYears. Otherwise the inference
	// no longer holds, and its source and evidence go with it.
	if attrs["level_source"] == jobclass.LevelInferred {
		if inf := attrs["role_type"]; rt == jobclass.RoleUnstated && (inf == jobclass.RoleGraduate || inf == jobclass.RoleJunior) &&
			MinYears(stated) <= jobclass.EntryMaxYears && !AsksMore(stated) {
			rt = inf
		} else {
			delete(out, "level_source")
			delete(out, "level_evidence")
		}
	}
	out["role_type"] = rt
	return out
}

// AsksMore reports whether an essential years ask of the ad reaches past
// entry level by its top ("2-4+ years"), though MinYears reads its low end.
func AsksMore(stated []Stated) bool {
	for _, s := range stated {
		if s.Kind == "years" && s.Essential && jobclass.AsksExperienced(s.Quote) {
			return true
		}
	}
	return false
}

// MinYears is the smallest essential years-of-experience the ad states, or
// -1 when it states none (ingest's reqs.MinYears).
func MinYears(stated []Stated) int {
	min := -1
	for _, s := range stated {
		if s.Kind != "years" || !s.Essential {
			continue
		}
		if n, err := strconv.Atoi(s.Value); err == nil && (min < 0 || n < min) {
			min = n
		}
	}
	return min
}

var seniorityRank = map[string]int{"intern": 0, "grad": 1, "junior": 2, "mid": 3, "senior": 4}

func known(v string) bool { return v != "" && !strings.EqualFold(v, "unknown") }

// Removed returns the hard rule that drops a job with attrs for rules r, or
// "" if the job passes. It is the matcher's filter
// (services/matcher/internal/snapshot/rules.go) restated, checked in the
// same order, so search and activity explain exactly what the matcher did.
// Unknown attrs pass; nil rules never filter.
func Removed(r *store.Rules, attrs map[string]string) string {
	if r == nil {
		return ""
	}
	if max, ok := seniorityRank[strings.ToLower(r.SeniorityMax)]; ok {
		if got, ok := seniorityRank[strings.ToLower(attrs["seniority"])]; ok && got > max {
			return RuleSeniority
		}
	}
	if len(r.RoleTypes) > 0 {
		rt := attrs["role_type"]
		if rt == "" {
			// No title here (what-if passes bare attrs): the seniority tag decides.
			rt = jobclass.RoleType("", attrs["seniority"])
		}
		if !slices.Contains(r.RoleTypes, rt) {
			return RuleRoleType
		}
	}
	if c := attrs["country"]; r.Country != "" && known(c) && !strings.EqualFold(c, r.Country) {
		if !(r.RemoteOK && strings.EqualFold(attrs["remote"], "remote")) {
			return RuleCountry
		}
	}
	if r.VisaNeeded && strings.EqualFold(attrs["sponsor"], "false") {
		return RuleVisa
	}
	if f := attrs["field"]; len(r.Fields) > 0 && known(f) {
		for _, x := range r.Fields {
			if strings.EqualFold(x, f) {
				return ""
			}
		}
		return RuleField
	}
	return ""
}
