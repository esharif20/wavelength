package search

import (
	"strings"

	"github.com/esharif20/wavelength/services/api/internal/store"
	"github.com/esharif20/wavelength/services/api/internal/verdict"
)

// Rule names reported for a job a hard rule removed; verdict owns them.
const (
	RuleSeniority = verdict.RuleSeniority
	RuleCountry   = verdict.RuleCountry
	RuleVisa      = verdict.RuleVisa
	RuleField     = verdict.RuleField
	RuleRoleType  = verdict.RuleRoleType
	RuleInterest  = verdict.RuleInterest
	RuleAvoid     = verdict.RuleAvoid
	RuleEligible  = verdict.RuleEligible
)

// Retag is verdict.Retag.
func Retag(title string, attrs map[string]string) map[string]string {
	return verdict.Retag(title, attrs)
}

// RetagJob is verdict.RetagStated for an archived job.
func RetagJob(j Job) map[string]string {
	return verdict.RetagStated(j.Title, j.Attrs, j.Stated)
}

// Removed is verdict.Removed: the hard rules alone, for callers that judge
// bare attrs (what-if). Whole-job decisions go through verdict.Judge.
func Removed(r *store.Rules, attrs map[string]string) string { return verdict.Removed(r, attrs) }

func known(v string) bool { return v != "" && !strings.EqualFold(v, "unknown") }
