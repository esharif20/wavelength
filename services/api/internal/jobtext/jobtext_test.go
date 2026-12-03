package jobtext

import (
	"strings"
	"testing"
)

func TestSectionsFollowHeadingsAndDropBoilerplate(t *testing.T) {
	reqs, resps := Sections("Senior Engineer\nAbout us\nWe are a bank.\nThe role\n1. Own the ledger\n" +
		"You have:\n* Rust\n* Kafka\nWe are an equal opportunity employer.\n" + strings.Repeat("x", 600))
	if len(resps) != 1 || resps[0] != "Own the ledger" {
		t.Fatalf("resps %q", resps)
	}
	if len(reqs) != 3 || reqs[0] != "Rust" || reqs[1] != "Kafka" || len([]rune(reqs[2])) != maxItemRune {
		t.Fatalf("reqs %q", reqs)
	}
	if r, p := Sections("Just a paragraph about the job, no headings."); len(r)+len(p) != 0 || r == nil || p == nil {
		t.Fatalf("no headings: %q %q", r, p)
	}
}

func TestExtractMatchesIngestRules(t *testing.T) {
	tax, err := Parse(strings.NewReader(`{"skills":[{"name":"Go","aliases":["Go","Golang"],"exact_case":true,"reject":["Go-to-market"]},
		{"name":"C","aliases":["C"],"exact_case":true},{"name":"Node.js","aliases":["Node.js","Node"]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	got := tax.Extract([]string{"Go-to-market lead", "C++ and C# only", "Node.js services", "golang"})
	if strings.Join(got, ",") != "Node.js" {
		t.Fatalf("%v", got)
	}
	if got := tax.Extract([]string{"Go and C."}); strings.Join(got, ",") != "C,Go" {
		t.Fatalf("%v", got)
	}
	if (*Taxonomy)(nil).Extract([]string{"Go"}) == nil {
		t.Fatal("nil taxonomy must return an empty list")
	}
}
