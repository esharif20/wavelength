package verdict

import (
	"fmt"
	"testing"

	"github.com/esharif20/wavelength/libs/go/jobclass"
)

// Title classes are memoized (judging the archive re-ran the jobclass
// regexes for every job on every judge: ~0.9 s of a 1.2 s judge of 22k
// jobs, 2026-12-03). The memo must answer exactly what jobclass does.
func TestTitleMemoMatchesJobclass(t *testing.T) {
	titles := []string{"Senior Software Engineer", "Graduate Data Scientist", "Material Artist", "ML Intern",
		"Head of Security", "", "Junior Platform Engineer (Go)", "Software Engineer, General"}
	for range 2 { // the second pass answers from the memo
		for _, ti := range titles {
			if got, want := titleSeniority(ti), jobclass.TitleSeniority(ti); got != want {
				t.Errorf("seniority %q: %q, want %q", ti, got, want)
			}
			if got, want := titleField(ti), jobclass.Field(ti, ""); got != want {
				t.Errorf("field %q: %q, want %q", ti, got, want)
			}
			for _, s := range []string{"", "grad", "senior"} {
				if got, want := roleType(ti, s), jobclass.RoleType(ti, s); got != want {
					t.Errorf("role %q %q: %q, want %q", ti, s, got, want)
				}
			}
		}
	}
	// The memo is bounded: past maxTitleMemo entries it starts again.
	defer func(n int) { maxTitleMemo = n }(maxTitleMemo)
	maxTitleMemo = 100
	for i := range maxTitleMemo + 10 {
		titleField(fmt.Sprintf("Engineer %d", i))
	}
	if n := titleMemoLen(); n > maxTitleMemo {
		t.Fatalf("memo holds %d", n)
	}
}

func BenchmarkRetag(b *testing.B) {
	attrs := map[string]string{"country": "GB"}
	for range b.N {
		Retag("Junior Platform Engineer (Go)", attrs)
	}
}
