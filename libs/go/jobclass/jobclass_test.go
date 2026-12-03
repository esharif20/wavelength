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
