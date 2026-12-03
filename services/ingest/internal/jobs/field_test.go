package jobs

import "testing"

func TestField(t *testing.T) {
	cases := []struct{ title, category, want string }{
		{"Backend Engineer, Payments", "", FieldSoftware},
		{"Senior Full Stack Developer", "", FieldSoftware},
		{"iOS Engineer", "", FieldSoftware},
		{"Engineering Manager, Platform", "", FieldInfra},
		{"Site Reliability Engineer", "", FieldInfra},
		{"DevOps Engineer", "", FieldInfra},
		{"Production Engineer", "", FieldInfra},
		{"Data Engineer", "", FieldData},
		{"Analytics Engineer", "", FieldData},
		{"Data Scientist", "", FieldData},
		{"Machine Learning Engineer", "", FieldML},
		{"ML Platform Engineer", "", FieldML},
		{"Research Scientist, LLM Evaluation", "", FieldML},
		{"Application Security Engineer", "", FieldSecurity},
		{"SOC Analyst", "", FieldSecurity},
		{"QA Engineer", "", FieldSoftware},
		{"Quality Assurance Analyst", "", FieldSoftware},
		{"Software Test Engineer", "", FieldSoftware},
		// The calibration's false friends: engineer in the title, not software.
		{"Mechanical Engineer", "", FieldOtherEng},
		{"Civil Engineer - Highways", "", FieldOtherEng},
		{"Electrical Design Engineer", "", FieldOtherEng},
		{"Quality Engineer (Manufacturing)", "", FieldOtherEng},
		{"Hardware Engineer, PCB", "", FieldOtherEng},
		{"Field Service Engineer", "", FieldOtherEng},
		{"Test Engineer, Propulsion", "", FieldOtherEng},
		{"Sales Engineer", "", FieldNonTech},
		{"Technical Support Engineer", "", FieldNonTech},
		{"Customer Success Manager", "", FieldNonTech},
		{"Enterprise Account Executive", "", FieldNonTech},
		{"Product Manager, Payments", "", FieldNonTech},
		{"Senior Product Designer", "", FieldNonTech},
		{"Technical Recruiter", "", FieldNonTech},
		{"Administrative Business Partner", "", FieldNonTech},
		{"AI Sales Lead", "", FieldNonTech},
		// Title says nothing; the source category decides.
		{"Associate", "Engineering", ""}, // generic category: undecided (JR-35)
		{"Associate", "Software Development", FieldSoftware},
		{"Associate", "Sales", FieldNonTech},
		{"Associate", "", ""},
	}
	for _, c := range cases {
		if got := Field(c.title, c.category); got != c.want {
			t.Errorf("Field(%q, %q) = %q, want %q", c.title, c.category, got, c.want)
		}
	}
}
