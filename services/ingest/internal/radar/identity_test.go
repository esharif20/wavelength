package radar

import (
	"context"
	"encoding/json"
	"os"
	"sort"
	"testing"
	"time"

	"github.com/esharif20/wavelength/services/ingest/internal/pipeline"
	"github.com/esharif20/wavelength/services/ingest/internal/sources"
)

// identityGolden pins what every recorded source fixture means to the
// radar: each event's id and canonical key, and the lifecycle counts of a
// first poll and of an unchanged re-poll. On 2026-12-03 a parser change
// (trimming the Workable ref) moved every Workable key and re-published
// ~7.9k jobs under new ids. Any change to ids or lifecycle counts fails
// here; a deliberate one is accepted with UPDATE_IDENTITY=1 and must ship
// with a migration (see .tsf/research/workable-rekey.md).
const identityGolden = "testdata/identity.golden.json"

type identity struct {
	Events []struct {
		ID  string `json:"id"`
		Key string `json:"key"`
	} `json:"events"`
	First  map[string]int `json:"first_poll"`
	Repoll map[string]int `json:"repoll"`
}

func TestSourceIdentityIsStable(t *testing.T) {
	tk, st, pub, now := setup(t)
	if _, err := tk.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	var got identity
	got.First, got.Repoll = map[string]int{}, map[string]int{}
	for _, e := range pub.msgs {
		got.Events = append(got.Events, struct {
			ID  string `json:"id"`
			Key string `json:"key"`
		}{e.EventID, e.CanonicalKey})
		got.First[e.Lifecycle]++
	}
	// The live feed pads its values (no fixture through the ticker does):
	// its keys must stay the raw, padded ones.
	f, err := os.Open("../sources/testdata/workable_padded.xml")
	if err != nil {
		t.Fatal(err)
	}
	ps, err := sources.ParseWorkable(f, sources.WorkableFeed())
	f.Close()
	if err != nil || len(ps) != 2 {
		t.Fatalf("padded feed: %d postings, %v", len(ps), err)
	}
	pp := &pipeline.Pipeline{Pub: pub, Store: pipeline.NewMemStore(), Now: tk.Now}
	pub.msgs = nil
	if _, err := pp.Process(context.Background(), sources.WorkableFeed(), sources.Result{Postings: ps, Complete: true}, nil); err != nil {
		t.Fatal(err)
	}
	for _, e := range pub.msgs {
		got.Events = append(got.Events, struct {
			ID  string `json:"id"`
			Key string `json:"key"`
		}{e.EventID, e.CanonicalKey})
		got.First[e.Lifecycle]++
	}
	sort.Slice(got.Events, func(i, k int) bool { return got.Events[i].ID < got.Events[k].ID })
	// Re-poll everything, fetched again rather than a 304: nothing changed,
	// so nothing may be published.
	pub.msgs = nil
	for id, s := range st.states {
		s.Validators.ETag, s.Validators.LastModified = "", ""
		st.states[id] = s
	}
	*now = now.Add(48 * time.Hour)
	if _, err := tk.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, e := range pub.msgs {
		got.Repoll[e.Lifecycle]++
	}
	b, _ := json.MarshalIndent(got, "", "  ")
	if os.Getenv("UPDATE_IDENTITY") == "1" {
		if err := os.WriteFile(identityGolden, append(b, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(identityGolden)
	if err != nil {
		t.Fatalf("%v (create it with UPDATE_IDENTITY=1)", err)
	}
	if string(want) != string(b)+"\n" {
		t.Fatalf("source identity changed: event ids, canonical keys or lifecycle counts differ from %s.\n"+
			"A changed id re-publishes every job of that source as new. If this is deliberate, ship a\n"+
			"migration and rerun with UPDATE_IDENTITY=1.\ngot:\n%s", identityGolden, b)
	}
}
