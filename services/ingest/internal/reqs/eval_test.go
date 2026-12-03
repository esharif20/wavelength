package reqs

import (
	"encoding/json"
	"os"
	"sort"
	"testing"

	"github.com/esharif20/wavelength/services/ingest/internal/clean"
)

// labelled is one ad line with the requirements a person read in it.
type labelled struct {
	Title   string        `json:"title"`
	Heading string        `json:"heading"`
	Text    string        `json:"text"`
	Got     []Requirement `json:"got,omitempty"`
	Want    []Requirement `json:"want"`
	HeldOut bool          `json:"held_out"`
}

// evalCounts are one kind's results on a split of the labelled set.
type evalCounts struct {
	Want, Got, Right int // requirements labelled, tagged, tagged with the right value and essential flag
	GotEssential     int
	FalseEssential   int // tagged essential where the label has no essential requirement of that value: a false block
}

func evaluate(set []labelled, heldOut bool) map[string]*evalCounts {
	out := map[string]*evalCounts{}
	c := func(k string) *evalCounts {
		if out[k] == nil {
			out[k] = &evalCounts{}
		}
		return out[k]
	}
	for _, l := range set {
		if l.HeldOut != heldOut {
			continue
		}
		want := map[string]bool{} // kind|value -> essential
		for _, w := range l.Want {
			want[w.Kind+"|"+w.Value] = w.Essential
			c(w.Kind).Want++
		}
		for _, g := range Tag(l.Title, []clean.Line{{Heading: l.Heading, Text: l.Text}}) {
			k := c(g.Kind)
			k.Got++
			ess, ok := want[g.Kind+"|"+g.Value]
			if ok && ess == g.Essential {
				k.Right++
			}
			if g.Essential {
				k.GotEssential++
				if !ok || !ess {
					k.FalseEssential++
				}
			}
		}
	}
	return out
}

// TestLabelledSet scores the tagger on the held-out half of the labelled
// set (testdata/labelled.json: lines sampled from live public ads on
// 2026-12-03, stratified by kind, plus the plan's seed cases; odd rows are
// held out and were never used to tune the patterns). A kind may have its
// hiding switched on (verdict.HideKinds in the api) only when it shows no
// false essential tags here; the log lists which kinds qualify.
func TestLabelledSet(t *testing.T) {
	b, err := os.ReadFile("testdata/labelled.json")
	if err != nil {
		t.Fatal(err)
	}
	var set []labelled
	if err := json.Unmarshal(b, &set); err != nil {
		t.Fatal(err)
	}
	if len(set) < 80 {
		t.Fatalf("labelled set has %d lines", len(set))
	}
	res := evaluate(set, true)
	kinds := make([]string, 0, len(res))
	for k := range res {
		kinds = append(kinds, k)
	}
	sort.Strings(kinds)
	right, want, falseEss := 0, 0, 0
	var ready []string
	for _, k := range kinds {
		c := res[k]
		t.Logf("%-14s want %2d got %2d right %2d essential %2d false-essential %d", k, c.Want, c.Got, c.Right, c.GotEssential, c.FalseEssential)
		right += c.Right
		want += c.Want
		falseEss += c.FalseEssential
		if c.FalseEssential == 0 && c.GotEssential >= 3 {
			ready = append(ready, k)
		}
	}
	t.Logf("held-out: %d/%d right, %d false essential; kinds with no false blocks: %v", right, want, falseEss, ready)
	// Floors from the run that built the set; a pattern change that drops
	// below them makes false blocks more likely.
	if right*100 < want*85 {
		t.Errorf("held-out right %d/%d is under 85%%", right, want)
	}
	if falseEss > 2 {
		t.Errorf("held-out false essential tags %d, want at most 2", falseEss)
	}
}
