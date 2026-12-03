package jobclass

import "testing"

func TestRoleType(t *testing.T) {
	for _, c := range []struct{ title, seniority, want string }{
		{"Software Engineering Intern", "", RoleInternship},
		{"Summer Analyst 2027", "", RoleInternship},
		{"Spring Week: Technology", "", RoleInternship},
		{"Industrial Placement, Software", "", RolePlacement},
		{"Year in Industry - Data", "", RolePlacement},
		{"Sandwich Student, Engineering", "", RolePlacement},
		{"12-month Internship in ML", "", RolePlacement},
		{"Graduate Software Engineer", "", RoleGraduate},
		{"New Grad Backend Engineer", "", RoleGraduate},
		{"Technology Graduate Programme 2027", "", RoleGraduate},
		{"Early Careers Engineer", "", RoleGraduate},
		{"Junior Rust Developer", "", RoleJunior},
		{"Software Engineer", "", RoleUnstated},
		{"Software Engineer", "grad", RoleGraduate},
		{"Software Engineer", "intern", RoleInternship},
		{"Senior Graduate Recruiter", "", RoleExperienced},
		{"Staff Platform Engineer", "", RoleExperienced},
		{"Software Engineer II", "", RoleExperienced},
		{"Backend Engineer", "senior", RoleExperienced},
	} {
		if got := RoleType(c.title, c.seniority); got != c.want {
			t.Errorf("%q/%q: %s, want %s", c.title, c.seniority, got, c.want)
		}
	}
}

// An entry title or tag gives way to the years the ad states (owner
// report: a JUNIOR-tagged job asking "2-4 years of experience in backend
// engineering").
func TestWithStatedYears(t *testing.T) {
	for _, c := range []struct {
		rt   string
		min  int
		want string
	}{
		{RoleJunior, 2, RoleExperienced},
		{RoleGraduate, 3, RoleExperienced},
		{RoleJunior, 1, RoleJunior},
		{RoleGraduate, 0, RoleGraduate},
		{RoleJunior, -1, RoleJunior},
		{RoleInternship, 2, RoleInternship},
		{RolePlacement, 2, RolePlacement},
		{RoleUnstated, 3, RoleUnstated},
	} {
		if got := WithStatedYears(c.rt, c.min); got != c.want {
			t.Errorf("%s with %d years = %s, want %s", c.rt, c.min, got, c.want)
		}
	}
}
