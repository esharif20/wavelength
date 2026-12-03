package route

import (
	"context"
	"encoding/json"
	"maps"
	"sync"
	"testing"

	wavelengthv1 "github.com/esharif20/wavelength/gen/go/wavelength/v1"
)

type attrRecorder struct {
	*fakeMatchers
	mu   sync.Mutex
	seen []map[string]string
}

func (a *attrRecorder) Match(ctx context.Context, w string, req *wavelengthv1.MatchRequest) (*wavelengthv1.MatchResponse, error) {
	if req.GetEventId() != "warm" {
		a.mu.Lock()
		a.seen = append(a.seen, req.GetAttrs())
		a.mu.Unlock()
	}
	return a.fakeMatchers.Match(ctx, w, req)
}

func TestAttrsCopiedFromEventIntoMatchRequest(t *testing.T) {
	f := newFixture(t, Config{})
	rec := &attrRecorder{fakeMatchers: f.m}
	r := New(Config{}, f.st, rec)

	raw := `{"event_id":"j1","kind":"job","location":{"country":"GB"},"seniority":"junior","remote":"remote","sponsor":false,"field":"software","role_type":"graduate"}`
	var ev Event
	if err := json.Unmarshal([]byte(raw), &ev); err != nil {
		t.Fatal(err)
	}
	ev.Vector = f.events[0]
	if _, err := r.Route(context.Background(), &ev); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"kind": "job", "country": "GB", "seniority": "junior", "remote": "remote", "sponsor": "false", "field": "software", "role_type": "graduate"}
	rec.mu.Lock()
	defer rec.mu.Unlock()
	if len(rec.seen) == 0 {
		t.Fatal("no Match calls recorded")
	}
	for _, got := range rec.seen {
		if !maps.Equal(got, want) {
			t.Fatalf("attrs %v, want %v", got, want)
		}
	}
}

func TestEventAttrsOmitUnknownAndNull(t *testing.T) {
	var ev Event
	raw := `{"location":{"country":null},"seniority":"unknown","remote":"","sponsor":null}`
	if err := json.Unmarshal([]byte(raw), &ev); err != nil {
		t.Fatal(err)
	}
	if got := ev.Attrs(); len(got) != 0 {
		t.Fatalf("attrs %v, want none", got)
	}
	if got := (&Event{}).Attrs(); got != nil {
		t.Fatalf("research event attrs %v", got)
	}
}
