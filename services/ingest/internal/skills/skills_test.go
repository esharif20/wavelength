package skills

import (
	"slices"
	"testing"
)

func load(t *testing.T) *Taxonomy {
	t.Helper()
	tx, err := Load("../../../../radars/skills/tech.json")
	if err != nil {
		t.Fatal(err)
	}
	return tx
}

func TestExtractFixtureAds(t *testing.T) {
	tx := load(t)
	cases := []struct {
		name  string
		lines []string
		want  []string
		not   []string
	}{
		{"aliases to canonical names",
			[]string{"Run our k8s clusters on GKE with Terraform", "Train models in PyTorch; serve them with vLLM", "Postgres and Redis in production"},
			[]string{"Kubernetes", "PostgreSQL", "PyTorch", "Redis", "Terraform", "vLLM"}, nil},
		{"Go the language",
			[]string{"Strong experience with Go or Golang", "Services written in Go."},
			[]string{"Go"}, nil},
		{"go-to-market is not Go",
			[]string{"Own our go-to-market strategy", "Partner with the Go-to-market team", "Help us go live in Q3", "We go above and beyond"},
			nil, []string{"Go"}},
		{"C vs C++ vs C#",
			[]string{"Modern C++ (17 or later)", "Some C# for tooling"},
			[]string{"C#", "C++"}, []string{"C"}},
		{"Java vs JavaScript, Node.js",
			[]string{"JavaScript and TypeScript on Node.js"},
			[]string{"JavaScript", "Node.js", "TypeScript"}, []string{"Java"}},
		{"React vs React Native",
			[]string{"Mobile apps in React Native"},
			[]string{"React Native"}, []string{"React"}},
		{"R and R&D",
			[]string{"Lead R&D on new products"},
			nil, []string{"R"}},
		{"case-sensitive short names",
			[]string{"We spring into action and rust never sleeps", "Python, R and SQL"},
			[]string{"Python", "R", "SQL"}, []string{"Spring", "Rust"}},
		{"Spring Week is not Spring",
			[]string{"Apply for our Spring Week programme"},
			nil, []string{"Spring"}},
		{"sentence-final name",
			[]string{"Experience with Kafka."},
			[]string{"Kafka"}, nil},
	}
	for _, c := range cases {
		got := tx.Extract(c.lines)
		for _, w := range c.want {
			if !slices.Contains(got, w) {
				t.Errorf("%s: missing %q in %v", c.name, w, got)
			}
		}
		for _, n := range c.not {
			if slices.Contains(got, n) {
				t.Errorf("%s: unexpected %q in %v", c.name, n, got)
			}
		}
	}
}

func TestExtractSortedOnce(t *testing.T) {
	got := load(t).Extract([]string{"Python and Kubernetes", "more Python, k8s"})
	if !slices.Equal(got, []string{"Kubernetes", "Python"}) {
		t.Fatalf("%v", got)
	}
	var nilTx *Taxonomy
	if got := nilTx.Extract([]string{"Python"}); len(got) != 0 || got == nil {
		t.Fatal("nil taxonomy")
	}
}
