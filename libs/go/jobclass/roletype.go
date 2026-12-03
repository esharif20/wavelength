package jobclass

import "regexp"

// Role types a profile can allow (JR-51). Experienced (mid or senior) is
// never on the list: those jobs pass only when the list is empty.
const (
	RoleInternship  = "internship"
	RolePlacement   = "placement"
	RoleGraduate    = "graduate"
	RoleJunior      = "junior"
	RoleUnstated    = "unstated"
	RoleExperienced = "experienced"
)

// RoleTypes is the allow-list vocabulary, in the order the UI shows it.
var RoleTypes = []string{RoleInternship, RolePlacement, RoleGraduate, RoleJunior, RoleUnstated}

// Checked in order. Placement comes before internship: a UK placement is a
// 9-15 month paid year inside a degree, not a summer internship, and the
// owner allows one without the other.
var roleRules = []struct {
	re   *regexp.Regexp
	role string
}{
	{regexp.MustCompile(`(?i)\b(placements?|industrial (placement|year|trainee)|year in industry|sandwich (year|placement|student)?|12[- ]month (intern\w*|student))\b`), RolePlacement},
	{regexp.MustCompile(`(?i)\b(interns?|internships?|summer (analyst|associate|student)|spring (week|insight)|insight (week|day)|work experience|vacation scheme)\b`), RoleInternship},
	{regexp.MustCompile(`(?i)\b(graduates?|grad|new grad|graduate (scheme|programme|program)|early careers?|entry[- ]level|trainee)\b`), RoleGraduate},
	{regexp.MustCompile(`(?i)\b(junior|jr\.?)\b`), RoleJunior},
}

// RoleType reads a job's role type from its title, then from the seniority
// tag ingest stored. A senior word wins over the entry words ("Senior
// Graduate Recruiter" is experienced), as in TitleSeniority.
func RoleType(title, seniority string) string {
	if seniorityRules[2].re.MatchString(title) {
		return RoleExperienced
	}
	for _, r := range roleRules {
		if r.re.MatchString(title) {
			return r.role
		}
	}
	switch TitleSeniority(title) {
	case "mid", "senior":
		return RoleExperienced
	}
	switch seniority {
	case "intern":
		return RoleInternship
	case "grad":
		return RoleGraduate
	case "junior":
		return RoleJunior
	case "mid", "senior":
		return RoleExperienced
	}
	return RoleUnstated
}

// StatedYearsFloor is the stated minimum experience that rules out an entry
// role: an ad asking "2-4 years of experience" is not Junior or Graduate,
// whatever its title or the board's tag says (owner report, 2026-12-03).
const StatedYearsFloor = 2

// WithStatedYears corrects a role type by the minimum years the ad itself
// states as essential (minYears < 0: none stated). Junior and Graduate
// become Experienced at StatedYearsFloor or more; internships and
// placements keep their type (a placement may ask for a year of coding).
func WithStatedYears(roleType string, minYears int) string {
	if minYears >= StatedYearsFloor && (roleType == RoleJunior || roleType == RoleGraduate) {
		return RoleExperienced
	}
	return roleType
}
