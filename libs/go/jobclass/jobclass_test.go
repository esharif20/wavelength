package jobclass

import "testing"

// Recruiting roles that name a tech area are still non-tech (a sourcer for
// ML hires showed in the owner's fill, JR-41).
func TestSourcerIsNonTech(t *testing.T) {
	for _, title := range []string{"Technical Sourcer - Data Science/Machine Learning", "Talent Sourcer", "Sourcing Partner, Engineering"} {
		if f := Field(title, ""); f != FieldNonTech {
			t.Errorf("%q: %q", title, f)
		}
	}
	if f := Field("Machine Learning Engineer", ""); f != FieldML {
		t.Errorf("ML engineer: %q", f)
	}
}

func TestAssociateIsJuniorOnlyInTech(t *testing.T) {
	cases := []struct{ title, field, want string }{
		{"Associate Software Engineer", FieldSoftware, "junior"},
		{"Fraud Operations Associate", FieldNonTech, ""},
		{"Customer Success Associate", FieldNonTech, ""},
		{"Associate", FieldUndecided, ""},
		{"Associate Director, Data", FieldData, "senior"},
		{"Junior Executive Assistant", FieldNonTech, "junior"},
	}
	for _, c := range cases {
		if got := TitleSeniorityIn(c.title, c.field); got != c.want {
			t.Errorf("%q in %q: %q, want %q", c.title, c.field, got, c.want)
		}
	}
	if got := TitleSeniority("Associate Software Engineer"); got != "" {
		t.Errorf("TitleSeniority no longer reads associate: %q", got)
	}
}
