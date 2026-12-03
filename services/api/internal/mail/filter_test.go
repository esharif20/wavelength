package mail

import (
	"os"
	"regexp"
	"slices"
	"testing"
)

// The Gmail script applies the same pre-filter before posting; its lists
// must not drift from these.
func TestScriptCarriesTheSameFilterLists(t *testing.T) {
	src, err := os.ReadFile("../../../../tools/gmail-linkedin/Code.gs")
	if err != nil {
		t.Fatal(err)
	}
	item := regexp.MustCompile(`'([^']*)'`)
	for js, want := range map[string][]string{
		"MAIL_SUBJECT_TERMS": SubjectTerms, "MAIL_SENDER_TERMS": SenderTerms,
		"MAIL_EXCLUDE_SUBJECTS": ExcludeSubjects, "MAIL_EXCLUDE_SENDERS": ExcludeSenders,
	} {
		m := regexp.MustCompile(`(?s)var ` + js + ` = \[(.*?)\n\];`).FindSubmatch(src)
		if m == nil {
			t.Fatalf("%s not in Code.gs", js)
		}
		var got []string
		for _, x := range item.FindAllSubmatch(m[1], -1) {
			got = append(got, string(x[1]))
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s differs from Go:\n got %q\nwant %q", js, got, want)
		}
	}
}
