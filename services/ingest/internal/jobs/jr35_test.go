package jobs

import "testing"

// JR-35: titles misread in the 2026-12-03 live archive. The title's own
// level word beats the source's structured hint, and non-tech titles that
// carry a tech word (security, data, web, engineer) are non_tech.
func TestTitleSeniorityBeatsHint(t *testing.T) {
	for _, c := range []struct{ hint, title, want string }{
		{"Entry level", "Principal EC & I Engineer", "senior"},
		{"Associate", "Lead Data Platform Engineer", "senior"},
		{"Entry level", "Head of Engineering", "senior"},
		{"Mid-Senior level", "Graduate Software Engineer", "grad"},
		{"Mid-Senior level", "Software Engineering Intern", "intern"},
		{"Senior", "Junior Backend Developer", "junior"},
		{"Entry level", "Software Engineer", "grad"}, // title silent: the hint decides
		{"", "Software Engineer", "unknown"},
		{"", "Degree Apprentice - Software", "grad"},
		{"", "Industrial Placement - Data Science", "intern"},
		{"Associate", "Postdoctoral Researcher, AI & Robotics", "mid"},
	} {
		if got := Seniority(c.hint, c.title); got != c.want {
			t.Errorf("Seniority(%q, %q) = %s, want %s", c.hint, c.title, got, c.want)
		}
	}
}

func TestNonTechTitlesWithTechWords(t *testing.T) {
	for _, c := range []struct{ title, want string }{
		{"Residential Security Team (RST) Operator", FieldNonTech},
		{"Airport Security Agents - Part time & Full time roles available", FieldNonTech},
		{"Security Officer", FieldNonTech},
		{"Door Supervisor", FieldNonTech},
		{"iPhone Video Data Collection - Paid Task ($70)", FieldNonTech},
		{"P&C Insurance Professionals: Paid AI Training Project", FieldNonTech},
		{"AI Trainer - Mathematics", FieldNonTech},
		{"Data Annotation Specialist", FieldNonTech},
		{"Insurance Web Agent", FieldNonTech},
		{"Junior Data Protection Analyst", FieldNonTech},
		{"Graduate Underwriting Assistant Consultant", FieldNonTech},
		{"12AB Traffic Management Operative", FieldNonTech},
		{"KYC Specialist", FieldNonTech},
		{"Commercial Air Conditioning & Ventilation Engineer", FieldOtherEng},
		{"Principal EC & I Engineer", FieldOtherEng},
		{"Gas Engineer", FieldOtherEng},
		{"Day Concierge - Belle Vue", ""},
		{"Earn $70 Recording Videos at Home for AI", FieldNonTech},
		{"LQA Game Tester with Dutch", FieldNonTech},
		{"Go-to-Market Engineer (AI-first GTM Engineering)", FieldNonTech},
		{"UNPAID VOLUNTEER - Technology Officer - Internet of Things (IoT) & Data", FieldNonTech},
		{"Frontend Developer (Vue.js)", FieldSoftware},
		// Real CS roles stay CS.
		{"Software Engineer, New Grad - Query Engines", FieldSoftware},
		{"PHP Developer", FieldSoftware},
		{"Graduate Python Programmer", FieldSoftware},
		{"Junior .NET Developer", FieldSoftware},
		{"Security Engineer Intern", FieldSecurity},
		{"Graduate Cyber Security Analyst", FieldSecurity},
		{"Machine Learning Engineer Intern", FieldML},
		{"IT Data Analyst", FieldData},
		{"Junior React Developer", FieldSoftware},
		{"Graduate Java Engineer", FieldSoftware},
		{"Software Engineering Team Leader", FieldSoftware},
		{"Software Engineer - Insurance", FieldSoftware},
		{"Backend Engineer, AML", FieldSoftware},
	} {
		if got := Field(c.title, ""); got != c.want {
			t.Errorf("Field(%q) = %q, want %q", c.title, got, c.want)
		}
	}
}
