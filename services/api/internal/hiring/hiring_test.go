package hiring

import (
	"context"
	"errors"
	"testing"

	"github.com/esharif20/wavelength/services/api/internal/store"
	"github.com/esharif20/wavelength/services/api/internal/testutil"
)

type memWatchers map[string][]string

func (m memWatchers) Watchers(_ context.Context, id string) ([]string, error) { return m[id], nil }

const hiringSoon = `{"event_id":"h1","kind":"hiring_soon","source":"radar","title":"Acme is likely hiring soon",
"url":"https://example.com/a","published_at":"2026-12-03T12:00:00Z","company":{"id":"acme","name":"Acme"},
"signals":[{"type":"funding","source":"uktn","evidence_url":"https://u/1","at":"2026-11-20T00:00:00Z"},
{"type":"launch","source":"yc","at":"2026-12-02T18:09:51Z"}],"trace":{"published_at":"2026-12-03T12:00:00Z"}}`

func TestHiringSoonReachesEachWatcher(t *testing.T) {
	ctx := context.Background()
	e := testutil.New()
	pa, err := e.Core.UploadCV(ctx, "alice", "\\begin{document}x\\end{document}")
	if err != nil {
		t.Fatal(err)
	}
	pb, _ := e.Core.UploadCV(ctx, "bob", "\\begin{document}y\\end{document}")
	s := &Service{Store: e.Store, Now: e.Clock.Now,
		// carol watches without a profile: skipped.
		Watchers: memWatchers{"acme": {"alice", "bob", "carol"}}}
	n, err := s.Handle(ctx, []byte(hiringSoon))
	if err != nil || n != 2 {
		t.Fatalf("%d deliveries, %v", n, err)
	}
	for _, p := range []store.Profile{pa, pb} {
		ds, err := e.Store.ListDeliveries(ctx, p.SubID, 10)
		if err != nil || len(ds) != 1 {
			t.Fatalf("%s: %v %v", p.UID, ds, err)
		}
		d := ds[0]
		if d.Kind != Kind || d.Score != 0 || len(d.Signals) != 2 || d.Signals[0].Type != "funding" || d.Event.Company != "Acme" || d.EventID != "h1" {
			t.Fatalf("%+v", d)
		}
	}
	// A redelivered message writes nothing new.
	if n, err := s.Handle(ctx, []byte(hiringSoon)); err != nil || n != 0 {
		t.Fatalf("redelivery: %d %v", n, err)
	}
}

func TestSignalEventsNeedNothing(t *testing.T) {
	e := testutil.New()
	s := &Service{Store: e.Store, Now: e.Clock.Now, Watchers: memWatchers{}}
	if n, err := s.Handle(context.Background(), []byte(`{"event_id":"s1","kind":"signal","company":{"id":"acme"}}`)); err != nil || n != 0 {
		t.Fatal(n, err)
	}
	if _, err := s.Handle(context.Background(), []byte(`{"kind":"hiring_soon","event_id":"x"}`)); !errors.Is(err, ErrMalformed) {
		t.Fatalf("no company or signals: %v", err)
	}
	if _, err := s.Handle(context.Background(), []byte(`not json`)); !errors.Is(err, ErrMalformed) {
		t.Fatalf("not json: %v", err)
	}
}
