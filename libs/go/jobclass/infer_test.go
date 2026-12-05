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
		if got, _ := InferEntry(c.text, c.years, []string{"quote"}); got != c.role {
			t.Errorf("%q (%d): %q, want %q", c.text, c.years, got, c.role)
		}
	}
}

// A years range counts by its top: "2-4+ years" is not entry level though its low end is 2.
func TestInferEntryReadsTheTopOfARange(t *testing.T) {
	for q, want := range map[string]string{
		"2 – 4+ years of experience in an implementation role":                "",
		"1-3 years professional experience, ideally in customer-facing roles": "",
		"0-2 years of experience with Python":                                 RoleJunior,
		"1+ years of experience in a closing sales role":                      RoleJunior,
		"2+ years experience in a full-cycle role":                            RoleJunior,
	} {
		min := 1
		if got, _ := InferEntry("", min, []string{q}); got != want {
			t.Errorf("%q: %q, want %q", q, got, want)
		}
	}
	// Any essential ask that reaches past entry level rules the job out, not only the lowest.
	if got, _ := InferEntry("", 1, []string{"1+ years in sales", "5+ years in Go"}); got != "" {
		t.Errorf("mixed asks: %q", got)
	}
}
