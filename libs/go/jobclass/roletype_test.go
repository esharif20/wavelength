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
