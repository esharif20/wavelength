package snapshot

import "testing"

func TestRulesAllows(t *testing.T) {
	gb := func(r Rules) *Rules { r.Country = "GB"; return &r }
	def := []string{"software", "data", "ml", "security", "infra"} // profile default
	tests := []struct {
		name  string
		rules *Rules
		attrs map[string]string
		want  bool
	}{
		{"role types, listed", &Rules{RoleTypes: []string{"graduate"}}, map[string]string{"role_type": "graduate"}, true},
		{"role types, not listed", &Rules{RoleTypes: []string{"graduate"}}, map[string]string{"role_type": "junior"}, false},
		{"role types, unstated not listed", &Rules{RoleTypes: []string{"graduate"}}, map[string]string{"role_type": "unstated"}, false},
		{"role types, experienced never listed", &Rules{RoleTypes: []string{"graduate", "junior", "unstated"}}, map[string]string{"role_type": "experienced"}, false},
		{"role types, untagged event passes", &Rules{RoleTypes: []string{"graduate"}}, map[string]string{"seniority": "junior"}, true},
		{"undecided field, entry-level role type, fields set: dropped", &Rules{Fields: def}, map[string]string{"role_type": "graduate"}, false},
		{"undecided field, entry-level seniority, fields set: dropped", &Rules{Fields: def}, map[string]string{"seniority": "junior"}, false},
		{"undecided field, experienced, fields set: passes", &Rules{Fields: def}, map[string]string{"role_type": "experienced"}, true},
		{"undecided field, entry-level, no fields set: passes", &Rules{}, map[string]string{"role_type": "graduate"}, true},
		{"decided tech field, entry-level: passes", &Rules{Fields: def}, map[string]string{"role_type": "graduate", "field": "ml"}, true},
		{"role types empty allows all", &Rules{}, map[string]string{"role_type": "internship"}, true},
		{"no rules never filters", nil, map[string]string{"seniority": "senior", "country": "US", "sponsor": "false"}, true},
		{"empty rules never filters", &Rules{}, map[string]string{"seniority": "senior", "country": "US"}, true},
		{"intern max, intern", &Rules{SeniorityMax: "intern"}, map[string]string{"seniority": "intern"}, true},
		{"intern max, grad", &Rules{SeniorityMax: "intern"}, map[string]string{"seniority": "grad"}, false},
		{"grad max, grad", &Rules{SeniorityMax: "grad"}, map[string]string{"seniority": "grad"}, true},
		{"grad max, junior", &Rules{SeniorityMax: "grad"}, map[string]string{"seniority": "junior"}, false},
		{"junior max, junior", &Rules{SeniorityMax: "junior"}, map[string]string{"seniority": "junior"}, true},
		{"junior max, mid", &Rules{SeniorityMax: "junior"}, map[string]string{"seniority": "mid"}, false},
		{"mid max, mid", &Rules{SeniorityMax: "mid"}, map[string]string{"seniority": "mid"}, true},
		{"mid max, senior", &Rules{SeniorityMax: "mid"}, map[string]string{"seniority": "senior"}, false},
		{"senior max, senior", &Rules{SeniorityMax: "senior"}, map[string]string{"seniority": "senior"}, true},
		{"junior max, intern", &Rules{SeniorityMax: "junior"}, map[string]string{"seniority": "intern"}, true},
		{"seniority unknown passes", &Rules{SeniorityMax: "junior"}, map[string]string{"seniority": "unknown"}, true},
		{"seniority absent passes", &Rules{SeniorityMax: "junior"}, nil, true},
		{"country match", gb(Rules{}), map[string]string{"country": "GB"}, true},
		{"country match case-insensitive", gb(Rules{}), map[string]string{"country": "gb"}, true},
		{"country mismatch", gb(Rules{}), map[string]string{"country": "US"}, false},
		{"country mismatch, remote_ok but onsite", gb(Rules{RemoteOK: true}), map[string]string{"country": "US", "remote": "onsite"}, false},
		{"country mismatch, remote but not remote_ok", gb(Rules{}), map[string]string{"country": "US", "remote": "remote"}, false},
		{"country mismatch, remote_ok and remote", gb(Rules{RemoteOK: true}), map[string]string{"country": "US", "remote": "remote"}, true},
		{"country unknown passes", gb(Rules{}), map[string]string{"country": "unknown"}, true},
		{"country absent passes", gb(Rules{}), map[string]string{"seniority": "mid"}, true},
		{"visa needed, sponsor false", &Rules{VisaNeeded: true}, map[string]string{"sponsor": "false"}, false},
		{"visa needed, sponsor true", &Rules{VisaNeeded: true}, map[string]string{"sponsor": "true"}, true},
		{"visa needed, sponsor unknown", &Rules{VisaNeeded: true}, map[string]string{"sponsor": "unknown"}, true},
		{"visa needed, sponsor absent", &Rules{VisaNeeded: true}, nil, true},
		{"visa not needed, sponsor false", &Rules{}, map[string]string{"sponsor": "false"}, true},
		{"fields allow software", &Rules{Fields: def}, map[string]string{"field": "software"}, true},
		{"fields allow ml", &Rules{Fields: def}, map[string]string{"field": "ml"}, true},
		{"fields drop non_tech", &Rules{Fields: def}, map[string]string{"field": "non_tech"}, false},
		{"fields drop other_engineering", &Rules{Fields: def}, map[string]string{"field": "other_engineering"}, false},
		{"fields allow-list drops a tech field not listed", &Rules{Fields: []string{"software"}}, map[string]string{"field": "data"}, false},
		{"fields unknown passes", &Rules{Fields: def}, map[string]string{"field": "unknown"}, true},
		{"fields absent passes", &Rules{Fields: def}, nil, true},
		{"no fields allows non_tech", &Rules{}, map[string]string{"field": "non_tech"}, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.rules.Allows(tc.attrs); got != tc.want {
				t.Fatalf("Allows(%v) = %v, want %v", tc.attrs, got, tc.want)
			}
		})
	}
}

func TestScanAppliesRules(t *testing.T) {
	s := &Shard{Dim: 2, Vecs: []float32{1, 0, 1, 0}, Subs: []Sub{
		{SubID: "research", Threshold: 0.5},
		{SubID: "job", Threshold: 0.5, Rules: &Rules{SeniorityMax: "junior"}},
	}}
	// A job Event reaches only job rows, and only where their rules pass.
	if got := s.Scan([]float32{1, 0}, map[string]string{"kind": "job", "seniority": "senior"}, nil); len(got) != 0 {
		t.Fatalf("senior job: got %+v, want none", got)
	}
	if got := s.Scan([]float32{1, 0}, map[string]string{"kind": "job"}, nil); len(got) != 1 || got[0].SubID != "job" {
		t.Fatalf("job, unknown attrs: got %+v, want only job", got)
	}
	// A research Event (no kind) reaches only research rows.
	if got := s.Scan([]float32{1, 0}, nil, nil); len(got) != 1 || got[0].SubID != "research" {
		t.Fatalf("research event: got %+v, want only research", got)
	}
}
