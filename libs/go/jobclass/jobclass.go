// Package jobclass reads a job's level and field from its title (JR-35).
// Ingest tags every job with it, and the api applies it again when it
// replays archived jobs whose stored tags predate a rule change (JR-41).
package jobclass

import "regexp"

var seniorityRules = []struct {
	re    *regexp.Regexp
	level string
}{
	{regexp.MustCompile(`(?i)\b(intern|internship|placement|industrial placement|spring week|summer analyst|work experience)\b`), "intern"},
	{regexp.MustCompile(`(?i)\b(graduate|grad|new grad|entry[- ]level|early careers?|apprentice|trainee)\b`), "grad"},
	{regexp.MustCompile(`(?i)\b(senior|sr\.?|staff|principal|lead|head of|director|manager|vp|architect|distinguished)\b`), "senior"},
	{regexp.MustCompile(`(?i)\b(junior|jr\.?)\b`), "junior"},
	{regexp.MustCompile(`(?i)\b(mid[- ]level|intermediate|ii|iii|2|3|postdoc\w*|post-doc\w*|postdoctoral)\b`), "mid"},
}

// TitleSeniority is the level the title's own words give, "" when the
// title names none. Order matters: "Senior Graduate Recruiter" is a senior
// role, but "Graduate Software Engineer" is grad, so intern and grad win
// only when no senior word is present.
func TitleSeniority(title string) string {
	senior := seniorityRules[2].re.MatchString(title)
	for _, r := range seniorityRules {
		if r.re.MatchString(title) {
			if senior && (r.level == "intern" || r.level == "grad") {
				return "senior"
			}
			return r.level
		}
	}
	return ""
}

var reAssociate = regexp.MustCompile(`(?i)\bassociate\b`)

// IsTech reports a field that is software, data, ml, security or infra.
func IsTech(field string) bool {
	switch field {
	case FieldSoftware, FieldData, FieldML, FieldSecurity, FieldInfra:
		return true
	}
	return false
}

// TitleSeniorityIn is TitleSeniority plus "Associate", which is a junior
// level only in a tech field: "Associate Software Engineer" is entry level,
// "Fraud Operations Associate" and "Customer Success Associate" are not
// (62 associate titles in the 2026-12-04 pack, 48 of them non-tech).
func TitleSeniorityIn(title, field string) string {
	if s := TitleSeniority(title); s != "" {
		return s
	}
	if IsTech(field) && reAssociate.MatchString(title) {
		return "junior"
	}
	return ""
}

// Fields a job is tagged with. The matcher drops non_tech and
// other_engineering for profiles that set rules.fields: in calibration 14-20%
// of tech-looking titles were mechanical, civil, sales or support roles.
const (
	FieldSoftware  = "software"
	FieldData      = "data"
	FieldML        = "ml"
	FieldSecurity  = "security"
	FieldInfra     = "infra"
	FieldOtherEng  = "other_engineering"
	FieldNonTech   = "non_tech"
	FieldUndecided = ""
)

// fieldRules are checked in order; the first match wins. A bare
// "engineer" decides nothing (JR-35: design, project, civils, installation
// and decommissioning engineers were all read as software); unknown passes
// the matcher, so leaving a title undecided never hides a job. Order matters:
// "Sales Engineer" and "Support Engineer" are non_tech before "engineer"
// makes them software, "Mechanical Engineer" is other_engineering, and
// "ML Platform Engineer" is ml before "platform" makes it infra.
var fieldRules = []struct {
	re    *regexp.Regexp
	field string
}{
	// Jobs that borrow a tech word (JR-35, all seen in the live archive):
	// guarding is not security engineering, AI-training and data-collection
	// gigs are not ML or data work, insurance and KYC desks are not software.
	{regexp.MustCompile(`(?i)\b(security (officers?|guards?|agents?|operatives?|operators?|team|supervisors?|patrol|stewards?|staff|assistants?)|door supervisors?|close protection|cctv|traffic management|operatives?|ai (train\w*|tutors?|raters?|evaluators?)|annotat\w*|data (collection|label\w*|annotat\w*|entry|protection)|paid (tasks?|projects?)|raters?|transcri\w*|privacy officer|insurance (\w+ )?(agents?|advis[oe]rs?|professionals?|consultants?|brokers?|executives?)|underwrit\w*|claims handler|(kyc|aml|anti-money laundering) (specialists?|analysts?|officers?|associates?|investigators?)|fraud (agent|investigator)|care (worker|assistant)|carer|support worker|cleaner|electrician|plumb\w*|forklift|cashier|barista|bartender|waiter|housekeep\w*|tutor|lecturer|ai experts?|subject matter experts?|model evaluation|protective services|protection officers?|product specialist|implementation specialist|vendor management|survey\w*|estimators?|welders?|record(ing)? videos|one-time task|game testers?|lqa|locali[sz]ation|go-to-market|gtm|volunteer|unpaid)\b`), FieldNonTech},
	{regexp.MustCompile(`(?i)\b(sales|account (executive|manager|director)|business development|bdr|sdr|pre-?sales|solutions? consultant|customer (success|support|service|experience)|support (engineer|specialist|analyst|agent)|technical support|help ?desk|service desk|recruit\w*|sourcer|sourcing|talent|people (partner|ops|operations)|hr\b|human resources|marketing|growth marketer|content|copywriter|communications|pr manager|finance|financial|account(ant|ing)|payroll|tax|legal|counsel|lawyer|paralegal|compliance (officer|manager|analyst)|office manager|administrat\w*|executive assistant|receptionist|operations (manager|associate|lead)|program manager|project manager|product manager|product owner|designer|ux researcher|community|partnerships?|procurement|buyer|teacher|nurse|driver|warehouse|chef|retail|store)\b`), FieldNonTech},
	// QA and test automation are software work, checked before "quality"
	// and "test engineer" below claim them for hardware.
	{regexp.MustCompile(`(?i)\b(quality assurance (engineer|tester|analyst)s?|qa|sdet|test automation|software (test|quality)|automation test\w*)\b`), FieldSoftware},
	{regexp.MustCompile(`(?i)\b(mechanical|civil|structural|electrical|electronics?|chemical|process|manufacturing|quality|aerospace|propulsion|avionics|hardware|pcb|fpga|asic|rf|analog|mechatronics|robotics hardware|hvac|air[- ]?con\w*|air conditioning|ventilation|refrigeration|gas engineer|instrumentation|commissioning|ec\s*&\s*i|building services|site engineer|field (service )?engineer|maintenance|technician|geotechnical|environmental|nuclear|petroleum|mining|materials|biomedical|optical|photonics|test engineer)\b`), FieldOtherEng},
	{regexp.MustCompile(`(?i)\b(security|appsec|devsecops|penetration|pentest\w*|red team|blue team|soc analyst|threat|cyber|offensive|vulnerability|iam engineer|cryptograph\w*)\b`), FieldSecurity},
	{regexp.MustCompile(`(?i)\b(machine learning|ml|ai|deep learning|nlp|computer vision|llm|genai|research (scientist|engineer)|applied scientist|mlops|reinforcement learning|perception)\b`), FieldML},
	{regexp.MustCompile(`(?i)\b(data|analytics|bi|business intelligence|etl|dbt|statistician|quantitative|quant)\b`), FieldData},
	{regexp.MustCompile(`(?i)\b(sre|site reliability|devops|platform|infrastructure|infra|cloud|network engineer|systems engineer|kubernetes|dba|database (administrator|engineer)|release engineer|build engineer|production engineer|ict|it (engineer|support|technician|analyst|operations|administrator)s?)\b`), FieldInfra},
	{regexp.MustCompile(`(?i)\b(software|developer|programmer|forward deployed|backend|back-end|frontend|front-end|full[- ]?stack|mobile|ios|android|web|sdet|qa|embedded|firmware|game|graphics|compiler|architect|cto|swe|php|python|java|javascript|typescript|golang|rust|ruby|rails|django|react|angular|vue\.?js|node(js)?|scala|kotlin|swift)\b|(^|[^\w.#+])(\.net|c#|c\+\+)([^\w#+]|$)`), FieldSoftware},
}

// Category words from the source (Workable category, Greenhouse department,
// Lever team, Ashby department) decide when the title alone does not.
// Generic ones (Engineering, Technology, IT, Development, Research) no longer
// pick a CS field: on agency and Workable boards they covered welders and
// estimators (JR-35).
var categoryRules = []struct {
	re    *regexp.Regexp
	field string
}{
	{regexp.MustCompile(`(?i)\b(security)\b`), FieldSecurity},
	{regexp.MustCompile(`(?i)\b(machine learning|ml|ai)\b`), FieldML},
	{regexp.MustCompile(`(?i)\b(data|analytics)\b`), FieldData},
	{regexp.MustCompile(`(?i)\b(infrastructure|platform|devops|sre)\b`), FieldInfra},
	{regexp.MustCompile(`(?i)\b(software)\b`), FieldSoftware},
	{regexp.MustCompile(`(?i)\b(sales|marketing|finance|legal|hr|people|operations|customer|support|design|product|admin\w*|recruit\w*|talent)\b`), FieldNonTech},
}

// Field tags a job from its title, then its source category. It returns ""
// when neither says, and unknown passes the matcher filter.
func Field(title, category string) string {
	for _, r := range fieldRules {
		if r.re.MatchString(title) {
			return r.field
		}
	}
	for _, r := range categoryRules {
		if r.re.MatchString(category) {
			return r.field
		}
	}
	return FieldUndecided
}
