package jobclass

import "testing"

func TestInferEntry(t *testing.T) {
	for _, c := range []struct {
		text  string
		years int
		role  string
	}{
		{"We welcome recent graduates.", -1, RoleGraduate},
		{"Join our graduate scheme", -1, RoleGraduate},
		{"0-2 years of experience", -1, RoleJunior},
		{"This is an entry-level role", -1, RoleJunior},
		{"recent graduates welcome, but 5+ years of Go", -1, ""},
		{"Build things.", -1, ""},
		{"anything", 1, RoleJunior},
		{"anything", 4, ""},
	} {
		if got, _ := InferEntry(c.text, c.years, "quote"); got != c.role {
			t.Errorf("%q (%d): %q, want %q", c.text, c.years, got, c.role)
		}
	}
}
