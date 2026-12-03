package headings

import "testing"

func TestClassify(t *testing.T) {
	for h, want := range map[string]int{
		"What you'll do":       Resp,
		"Requirements":         Req,
		"About the benefits":   Boiler,
		"About you":            Req,
		"Our values":           Boiler,
		"Engineering at Monzo": Other,
	} {
		if got := Classify(h); got != want {
			t.Errorf("%q: %d, want %d", h, got, want)
		}
	}
	if !Boilerplate("We are an equal opportunity employer.") || Boilerplate("Own the ledger") {
		t.Error("boilerplate lines")
	}
}
