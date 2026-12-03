package posting

import "testing"

// The real 2026-12-03 pair: ingest stored the old id's URL padded by the
// Workable feed and the new id's trimmed. One normaliser for ingest, the
// api's Rekey and search dedupe makes them the same posting.
func TestURLAndKey(t *testing.T) {
	for _, c := range [][2]string{
		{"\n      https://apply.workable.com/j/85A14A8F39\n    ", "https://apply.workable.com/j/85A14A8F39"},
		{"HTTPS://Apply.Workable.com/j/85A14A8F39/#apply", "https://apply.workable.com/j/85A14A8F39"},
		{"https://x.io/jobs?id=Ab", "https://x.io/jobs?id=Ab"},
		{"  ", ""},
		{"not a url/", "not a url"},
	} {
		if got := URL(c[0]); got != c[1] {
			t.Errorf("URL(%q) = %q, want %q", c[0], got, c[1])
		}
	}
	if Key("workable:treatwell:\n      85A14A8F39\n    ") != Key("workable:treatwell:85A14A8F39") {
		t.Error("padded and trimmed keys differ")
	}
	if Key("greenhouse:monzo:1") == Key("greenhouse:monzo:2") {
		t.Error("distinct keys merged")
	}
}
