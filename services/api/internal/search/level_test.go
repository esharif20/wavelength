package search

import (
	"context"
	"github.com/esharif20/wavelength/libs/go/jobclass"
	"testing"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/testutil"
	"github.com/esharif20/wavelength/services/api/internal/verdict"
)

func TestEntryFromText(t *testing.T) {
	for text, want := range map[string]string{
		"You have 0-2 years of experience with Python.":           LabelLikelyEntry,
		"1+ years building ML systems":                            LabelLikelyEntry,
		"Ideal for recent graduates who love maths":               `Likely entry level (ad says "recent graduates")`,
		"New grad welcome. Requires 5+ years of Go.":              "",
		"You have 3-5 years in production ML.":                    "",
		"We are an AI company in London building agents for law.": "",
	} {
		if got := entryFromText(text); got != want {
			t.Errorf("%q: %q, want %q", text, got, want)
		}
	}
}

// Graduate and Junior on: an "AI Engineer" titled with no level shows when
// its ad asks at most 2 years (stated, or read from its full text), with
// the label; one asking 5 stays hidden by the level rule. Most AI roles
// state no level, so the chips hid them all (2026-12-05).
func TestSearchShowsLikelyEntryLevel(t *testing.T) {
	ctx := context.Background()
	e := testutil.New()
	if _, err := e.Core.UploadCV(ctx, "alice", "\\begin{document}x\\end{document}"); err != nil {
		t.Fatal(err)
	}
	q := testutil.RandUnit(42)
	e.Embed.Vectors["ai engineer"] = q
	a := newArchive(e)
	years := func(n string) []verdict.Stated {
		return []verdict.Stated{{Kind: "years", Value: n, Essential: true, Quote: n + " years of experience"}}
	}
	for _, j := range []Job{
		{EventID: "asks1", Title: "AI Engineer", Stated: years("1"), Vector: testutil.Toward(q, 0.8, 1)},
		{EventID: "asks5", Title: "AI Engineer", Stated: years("5"), Vector: testutil.Toward(q, 0.8, 2)},
		{EventID: "newgrad", Title: "Machine Learning Engineer", FullText: "We hire new grads into our applied team.", Vector: testutil.Toward(q, 0.8, 3)},
		{EventID: "silent", Title: "ML Engineer", FullText: "Build agents.", Vector: testutil.Toward(q, 0.8, 4)},
	} {
		j.Attrs = map[string]string{"country": "GB"}
		if err := a.Put(ctx, j); err != nil {
			t.Fatal(err)
		}
	}
	s := &Service{Profiles: &Profiles{Store: e.Store, Blob: e.Blob, Concepts: testutil.Concepts()}, Archive: a, Embed: e.Embed, Concepts: testutil.Concepts()}
	chips := []string{"graduate", "junior"}
	shown := func() map[string]string {
		res, err := s.Search(ctx, "alice", Query{Text: "ai engineer", RoleTypes: &chips, Days: 30})
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]string{}
		for _, r := range append(res.Results, res.Older...) {
			out[r.EventID] = r.Level
		}
		return out
	}
	got := shown()
	if got["asks1"] != LabelLikelyEntry || len(got) != 1 {
		t.Fatalf("first search showed %v, want asks1 labelled", got)
	}
	// The full text is read off the request; a later search uses it.
	deadline := time.Now().Add(5 * time.Second)
	for s.levels.get("newgrad") == "" && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	s.results = newLRU[Response](resultsCacheSize, resultsTTL) // the first answer is cached
	got = shown()
	if got["newgrad"] != `Likely entry level (ad says "new grads")` || len(got) != 2 {
		t.Fatalf("after reading text showed %v, want asks1 and newgrad", got)
	}
	// Unstated allowed by the owner: nothing is a guess.
	all := []string{"graduate", "junior", "unstated"}
	res, err := s.Search(ctx, "alice", Query{Text: "ai engineer", RoleTypes: &all, Days: 30})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range res.Results {
		if r.Level != "" {
			t.Errorf("%s labelled %q with unstated allowed", r.EventID, r.Level)
		}
	}
}

// ingest infers levels with jobclass.InferEntry; the search lane reads the
// same ads with entryFromText. They must agree on whether an ad is entry level.
func TestEntryRuleParityWithJobclass(t *testing.T) {
	for _, text := range []string{
		"You have 0-2 years of experience with Python.", "1+ years building ML systems",
		"Ideal for recent graduates who love maths", "New grad welcome. Requires 5+ years of Go.",
		"You have 3-5 years in production ML.", "We are an AI company in London building agents for law.",
		"Join our graduate scheme", "This is an entry-level role", "No prior experience required.",
	} {
		role, _ := jobclass.InferEntry(text, -1, nil)
		if (role != "") != (entryFromText(text) != "") {
			t.Errorf("%q: jobclass %q, search %q", text, role, entryFromText(text))
		}
	}
}

func TestInferredLabel(t *testing.T) {
	for _, c := range []struct{ src, ev, want string }{
		{"inferred", "You have 0-2 years of experience.", LabelLikelyEntry},
		{"inferred", "Recent Graduates", `Likely entry level (ad says "recent graduates")`},
		{"title", "x", ""},
		{"", "", ""},
	} {
		if got := InferredLabel(map[string]string{"level_source": c.src, "level_evidence": c.ev}); got != c.want {
			t.Errorf("%v: %q, want %q", c, got, c.want)
		}
	}
}
