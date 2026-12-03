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

// Consultant and client services roles are not tech roles, even with a
// tech word in the title (the owner's fill showed them).
func TestConsultantAndClientServicesAreNonTech(t *testing.T) {
	for _, title := range []string{
		"Graduate Technology Consultant", "Digital and AI Consultants", "Graduate Data Consultant",
		"Client Services Associate - Nordic Speaking - (Entry Level - January 2027)", "Client Success Executive",
		"Graduate Digital Consultant", "Junior Consultancy Analyst",
	} {
		if f := Field(title, ""); f != FieldNonTech {
			t.Errorf("%q: %q", title, f)
		}
	}
	for title, want := range map[string]string{
		"Graduate Software Engineer": FieldSoftware, "Data & Insights Analyst": FieldData, "Graduate Machine Learning Researcher": FieldML,
	} {
		if f := Field(title, ""); f != want {
			t.Errorf("%q: %q want %q", title, f, want)
		}
	}
}
