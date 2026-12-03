package search

import (
	"slices"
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
)

// WithRole returns attrs with role_type set from the title and the stored
// seniority tag, unless the job already carries one.
func WithRole(title string, attrs map[string]string) map[string]string {
	if attrs["role_type"] != "" {
		return attrs
	}
	out := make(map[string]string, len(attrs)+1)
	for k, v := range attrs {
		out[k] = v
	}
	out["role_type"] = jobclass.RoleType(title, attrs["seniority"])
	return out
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
