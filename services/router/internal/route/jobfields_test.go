package route

import (
	"context"
	"encoding/json"
	"testing"
)

const jobEvent = `{"event_id":"j1","kind":"job","lifecycle":"opened","source":"greenhouse","source_id":"7","url":"https://x/7","title":"Backend Engineer","text":"Backend Engineer\nGo","published_at":"2026-12-01T09:00:00Z",
"company":{"id":"monzo","name":"Monzo"},"location":{"raw":"London, UK","country":"GB","city":"London"},"remote":"hybrid","seniority":"junior",
"salary":{"min":50000,"max":70000,"currency":"GBP"},"closes_at":"2026-12-31T00:00:00Z","apply_url":"https://x/7/apply","sponsor":true,
"requirements":["Go","Postgres"],"field":"software","skills":["Go","PostgreSQL"],
"stated":[{"kind":"degree","value":"bachelor","essential":true,"quote":"A degree in Computer Science."}]}`

// The Matches payload carries every job field by its schemas/event.json name.
func TestMatchesCarryJobFields(t *testing.T) {
	f := newFixture(t, Config{})
	r := New(Config{}, f.st, f.m)
	var ev Event
	if err := json.Unmarshal([]byte(jobEvent), &ev); err != nil {
		t.Fatal(err)
	}
	ev.Vector = f.events[0]
	m, err := r.Route(context.Background(), &ev)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(m)
	var got struct {
		Event map[string]json.RawMessage `json:"event"`
	}
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	var in map[string]json.RawMessage
	json.Unmarshal([]byte(jobEvent), &in)
	for _, k := range []string{"kind", "lifecycle", "company", "location", "remote", "seniority", "salary", "closes_at", "apply_url", "sponsor", "requirements", "field", "skills", "stated"} {
		if string(compact(t, got.Event[k])) != string(compact(t, in[k])) {
			t.Errorf("event.%s = %s, want %s", k, got.Event[k], in[k])
		}
	}
}

// A research Event keeps the old payload: no job keys appear.
func TestResearchMatchesHaveNoJobFields(t *testing.T) {
	f := newFixture(t, Config{})
	r := New(Config{}, f.st, f.m)
	ev := Event{EventID: "r1", Source: "arxiv", Title: "t", Vector: f.events[0]}
	m, err := r.Route(context.Background(), &ev)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(m.Event)
	var got map[string]any
	json.Unmarshal(b, &got)
	for _, k := range []string{"kind", "lifecycle", "company", "skills", "sponsor"} {
		if _, ok := got[k]; ok {
			t.Errorf("research event has %q", k)
		}
	}
}

// A closed job is published with an empty match list and never scanned, so
// it reaches the api (which retires its deliveries) and cannot create one.
func TestClosedJobPublishedWithNoMatches(t *testing.T) {
	f := newFixture(t, Config{})
	rec := &attrRecorder{fakeMatchers: f.m}
	r := New(Config{}, f.st, rec)
	var ev Event
	if err := json.Unmarshal([]byte(jobEvent), &ev); err != nil {
		t.Fatal(err)
	}
	ev.Lifecycle = "closed"
	ev.Vector = f.events[0]
	m, err := r.Route(context.Background(), &ev)
	if err != nil {
		t.Fatal(err)
	}
	if m.Matches == nil || len(m.Matches) != 0 {
		t.Fatalf("matches %v", m.Matches)
	}
	if m.Event.Lifecycle != "closed" || m.Trace["matched_at"] == "" {
		t.Fatalf("event %+v trace %v", m.Event.JobFields, m.Trace)
	}
	if len(rec.seen) != 0 {
		t.Fatalf("closed job scanned: %d Match calls", len(rec.seen))
	}
	// Exact mode (Lab ground truth path) too.
	r2 := New(Config{DefaultMode: ModeExact}, f.st, f.m)
	if m, err := r2.Route(context.Background(), &ev); err != nil || len(m.Matches) != 0 {
		t.Fatalf("exact: %v %v", m, err)
	}
}

func compact(t *testing.T, raw json.RawMessage) []byte {
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(v)
	return b
}
