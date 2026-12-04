package snapshot

import "strings"

// Attribute keys carried in MatchRequest.attrs. An absent key, an empty
// value or "unknown" all mean the event does not say, and unknown passes.
const (
	AttrCountry   = "country"
	AttrSeniority = "seniority"
	AttrRemote    = "remote"
	AttrSponsor   = "sponsor"
	AttrField     = "field"
	// AttrRoleType is ingest's role type (JR-51): internship, placement,
	// graduate, junior, unstated or experienced.
	AttrRoleType = "role_type"
	// AttrKind is the Event's kind; absent means research.
	AttrKind = "kind"
)

// RadarJob marks a profile subscription's row: it sees job Events only.
// Every other row (research and sandbox subscriptions) sees research only.
const RadarJob = "job"

// radar is the row's radar. Snapshots written before rows carried one
// have rules on exactly the profile rows.
func (s Sub) radar() string {
	if s.Radar != "" {
		return s.Radar
	}
	if s.Rules != nil {
		return RadarJob
	}
	return "research"
}

// Allows reports whether an Event with attrs may be scored against s: the
// Event's kind must be s's radar (a job never reaches a research or sandbox
// subscription, nor a paper a profile), then s's rules must pass.
func (s Sub) Allows(attrs map[string]string) bool {
	kind := attrs[AttrKind]
	if kind != RadarJob {
		kind = "research"
	}
	return kind == s.radar() && s.Rules.Allows(attrs)
}

// Rules is a job subscription's hard filter, applied before scoring. Rows
// without rules (research subscriptions) are never filtered.
type Rules struct {
	Country      string `json:"country"`
	SeniorityMax string `json:"seniority_max"`
	VisaNeeded   bool   `json:"visa_needed"`
	RemoteOK     bool   `json:"remote_ok"`
	// Fields is an allow-list of job fields (software, data, ml, security,
	// infra, ...); empty allows every field.
	Fields []string `json:"fields,omitempty"`
	// RoleTypes is the profile's allow-list of role types; empty allows
	// all. "unstated" is a value here, so unlike the other rules a job that
	// names no level is dropped when the list leaves it out. An Event with
	// no role_type (sent before ingest tagged one) still passes.
	RoleTypes []string `json:"role_types,omitempty"`
}

var seniorityRank = map[string]int{"intern": 0, "grad": 1, "junior": 2, "mid": 3, "senior": 4}

// Allows reports whether an event with attrs may be matched against r. It
// fails open on anything unknown: dropping a real job because the parser
// could not read its location costs more than showing one extra.
func (r *Rules) Allows(attrs map[string]string) bool {
	if r == nil {
		return true
	}
	if max, ok := seniorityRank[strings.ToLower(r.SeniorityMax)]; ok {
		if got, ok := seniorityRank[strings.ToLower(attrs[AttrSeniority])]; ok && got > max {
			return false
		}
	}
	if c := attrs[AttrCountry]; r.Country != "" && c != "" && !strings.EqualFold(c, "unknown") && !strings.EqualFold(c, r.Country) {
		// A remote role is open to candidates outside its listed country.
		if !(r.RemoteOK && strings.EqualFold(attrs[AttrRemote], "remote")) {
			return false
		}
	}
	if r.VisaNeeded && strings.EqualFold(attrs[AttrSponsor], "false") {
		return false
	}
	f := attrs[AttrField]
	undecided := f == "" || strings.EqualFold(f, "unknown")
	// An undecided field passes, except for an entry-level job: "Associate" and intern titles with no field were
	// 44% non-tech in the 2026-12-04 pack, and a tech profile that asks for entry roles must not see them.
	if len(r.Fields) > 0 && undecided && entryLevel(attrs) {
		return false
	}
	if len(r.Fields) > 0 && !undecided {
		allowed := false
		for _, x := range r.Fields {
			allowed = allowed || strings.EqualFold(x, f)
		}
		if !allowed {
			return false
		}
	}
	if rt := attrs[AttrRoleType]; len(r.RoleTypes) > 0 && rt != "" {
		allowed := false
		for _, x := range r.RoleTypes {
			allowed = allowed || strings.EqualFold(x, rt)
		}
		if !allowed {
			return false
		}
	}
	return true
}

// entryLevel reports an intern, placement, graduate or junior job by its
// role type, else by its seniority tag.
func entryLevel(attrs map[string]string) bool {
	switch strings.ToLower(attrs[AttrRoleType]) {
	case "internship", "placement", "graduate", "junior":
		return true
	case "":
		switch strings.ToLower(attrs[AttrSeniority]) {
		case "intern", "grad", "junior":
			return true
		}
	}
	return false
}
