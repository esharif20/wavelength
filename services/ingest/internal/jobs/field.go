package jobs

import "regexp"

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
	fieldUndecided = ""
)

// fieldRules are checked in order; the first match wins. Order matters:
// "Sales Engineer" and "Support Engineer" are non_tech before "engineer"
// makes them software, "Mechanical Engineer" is other_engineering, and
// "ML Platform Engineer" is ml before "platform" makes it infra.
var fieldRules = []struct {
	re    *regexp.Regexp
	field string
}{
	{regexp.MustCompile(`(?i)\b(sales|account (executive|manager|director)|business development|bdr|sdr|pre-?sales|solutions? consultant|customer (success|support|service|experience)|support (engineer|specialist|analyst|agent)|technical support|help ?desk|service desk|recruit\w*|talent|people (partner|ops|operations)|hr\b|human resources|marketing|growth marketer|content|copywriter|communications|pr manager|finance|financial|account(ant|ing)|payroll|tax|legal|counsel|lawyer|paralegal|compliance (officer|manager|analyst)|office manager|administrat\w*|executive assistant|receptionist|operations (manager|associate|lead)|program manager|project manager|product manager|product owner|designer|ux researcher|community|partnerships?|procurement|buyer|teacher|nurse|driver|warehouse|chef|retail|store)\b`), FieldNonTech},
	// QA and test automation are software work, checked before "quality"
	// and "test engineer" below claim them for hardware.
	{regexp.MustCompile(`(?i)\b(quality assurance|qa|sdet|test automation|software (test|quality)|automation test)\b`), FieldSoftware},
	{regexp.MustCompile(`(?i)\b(mechanical|civil|structural|electrical|electronics?|chemical|process|manufacturing|quality|aerospace|propulsion|avionics|hardware|pcb|fpga|asic|rf|analog|mechatronics|robotics hardware|hvac|building services|site engineer|field (service )?engineer|maintenance|technician|geotechnical|environmental|nuclear|petroleum|mining|materials|biomedical|optical|photonics|test engineer)\b`), FieldOtherEng},
	{regexp.MustCompile(`(?i)\b(security|appsec|devsecops|penetration|pentest\w*|red team|blue team|soc analyst|threat|cyber|offensive|vulnerability|iam engineer|cryptograph\w*)\b`), FieldSecurity},
	{regexp.MustCompile(`(?i)\b(machine learning|ml|ai|deep learning|nlp|computer vision|llm|genai|research (scientist|engineer)|applied scientist|mlops|reinforcement learning|perception)\b`), FieldML},
	{regexp.MustCompile(`(?i)\b(data|analytics|bi|business intelligence|etl|dbt|statistician|quantitative|quant)\b`), FieldData},
	{regexp.MustCompile(`(?i)\b(sre|site reliability|devops|platform|infrastructure|infra|cloud|network engineer|systems engineer|kubernetes|dba|database (administrator|engineer)|release engineer|build engineer|production engineer)\b`), FieldInfra},
	{regexp.MustCompile(`(?i)\b(software|developer|programmer|engineer(ing)?|backend|back-end|frontend|front-end|full[- ]?stack|mobile|ios|android|web|sdet|qa|embedded|firmware|game|graphics|compiler|architect|cto|swe)\b`), FieldSoftware},
}

// Category words from the source (Workable category, Greenhouse department,
// Lever team, Ashby department) decide when the title alone does not.
var categoryRules = []struct {
	re    *regexp.Regexp
	field string
}{
	{regexp.MustCompile(`(?i)\b(security)\b`), FieldSecurity},
	{regexp.MustCompile(`(?i)\b(machine learning|ml|ai|research)\b`), FieldML},
	{regexp.MustCompile(`(?i)\b(data|analytics)\b`), FieldData},
	{regexp.MustCompile(`(?i)\b(infrastructure|platform|devops|sre)\b`), FieldInfra},
	{regexp.MustCompile(`(?i)\b(engineering|software|development|technology|it)\b`), FieldSoftware},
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
	return fieldUndecided
}
