package signals

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/esharif20/wavelength/services/ingest/internal/fetch"
	"github.com/esharif20/wavelength/services/ingest/internal/jobs"
	"github.com/esharif20/wavelength/services/ingest/internal/radar"
)

// fileGetter serves fixtures by URL and answers 304 when the caller sends
// the ETag it handed out.
type fileGetter struct {
	files map[string]string
	gets  []string
}

func (g *fileGetter) Get(_ context.Context, url string, v fetch.Validators) (*fetch.Response, error) {
	g.gets = append(g.gets, url)
	f, ok := g.files[url]
	if !ok {
		return nil, errors.New("404 " + url)
	}
	if v.ETag == "etag-"+f {
		return nil, fetch.ErrNotModified
	}
	b, err := os.ReadFile("testdata/" + f)
	if err != nil {
		return nil, err
	}
	return &fetch.Response{Body: io.NopCloser(strings.NewReader(string(b))), Validators: fetch.Validators{ETag: "etag-" + f}}, nil
}

type memStore struct {
	watched []Watched
	states  map[string]radar.SourceState
}

func (m *memStore) Watched(context.Context) ([]Watched, error) { return m.watched, nil }
func (m *memStore) SourceStates(_ context.Context, ids []string) (map[string]radar.SourceState, error) {
	out := map[string]radar.SourceState{}
	for _, id := range ids {
		if s, ok := m.states[id]; ok {
			out[id] = s
		}
	}
	return out, nil
}
func (m *memStore) PutSourceState(_ context.Context, id string, s radar.SourceState) error {
	m.states[id] = s
	return nil
}

type memPub struct{ events []Event }

func (p *memPub) Publish(_ context.Context, b []byte) error {
	var e Event
	if err := json.Unmarshal(b, &e); err != nil {
		return err
	}
	p.events = append(p.events, e)
	return nil
}

func TestTickJoinsSignalsAcrossSources(t *testing.T) {
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	// Companies House answers from the fixture and checks the key.
	ch := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u, _, _ := r.BasicAuth(); u != "test-key" || r.URL.Path != "/company/12345678/filing-history" {
			w.WriteHeader(401)
			return
		}
		b, _ := os.ReadFile("testdata/ch_filing_history.json")
		w.Write(b)
	}))
	defer ch.Close()

	agentweb := jobs.Company{ID: "agentweb", Name: "AgentWeb"}
	st := &memStore{states: map[string]radar.SourceState{}, watched: []Watched{
		// YC launch on 2 Dec and an SH01 on 20 Nov: two types in 30 days.
		{Company: agentweb, Website: "https://agentweb.us", CHNumber: "12345678"},
		{Company: jobs.Company{ID: "riverlane", Name: "Riverlane"}},
		{Company: jobs.Company{ID: "quiet", Name: "Quiet"}, GitHubOrg: "quiet"},
	}}
	g := &fileGetter{files: map[string]string{
		Feeds[SrcSifted]:         "sifted.xml",
		Feeds[SrcUKTN]:           "uktn.xml",
		YCURL:                    "yc.json",
		GitHubEvents("quiet", 1): "github_events.json",
	}}
	pub := &memPub{}
	wins := &MemWindows{}
	tk := &Ticker{Store: st, Getter: g, CH: &CHClient{Key: "test-key", Base: ch.URL}, Now: clock,
		Emit: &Emitter{Pub: pub, Windows: wins, Now: clock}}

	res, err := tk.Tick(context.Background(), time.Time{})
	if err != nil || len(res.Errors) > 0 {
		t.Fatalf("%+v %v", res, err)
	}
	if res.Due != 5 || res.Polled != 5 {
		t.Fatalf("due %d polled %d", res.Due, res.Polled)
	}
	kinds := map[string]int{}
	var hiring Event
	for _, e := range pub.events {
		kinds[e.Kind]++
		if e.Kind == "hiring_soon" {
			hiring = e
		}
	}
	// Signals: Riverlane in Sifted and UKTN (2), AgentWeb launch (YC) and
	// one SH01 inside the window (the 2025 one is old). Riverlane's two
	// are both funding, so only AgentWeb fires.
	if kinds["signal"] != 4 || kinds["hiring_soon"] != 1 || res.Signals != 4 || res.HiringSoon != 1 {
		t.Fatalf("published %v, result %+v", kinds, res)
	}
	if hiring.Company.ID != "agentweb" || len(hiring.Signals) != 2 || hiring.Signals[0].Type != Funding || hiring.Signals[1].Type != Launch {
		t.Fatalf("hiring_soon %+v", hiring)
	}
	if st.states["rss:sifted"].Outcome != "published" || st.states["github:quiet"].Outcome != "unchanged" {
		t.Errorf("states %+v", st.states)
	}
	// Signal sources hold no jobs: they are marked, and a good poll is recorded so a health report does not read
	// them as never polled well (search-health-1206 listed three of them as broken).
	for _, id := range []string{"rss:sifted", "rss:uktn", "yc:directory", "github:quiet", "ch:12345678"} {
		if s := st.states[id]; !s.Signal || s.Jobs != 0 || !s.LastGoodAt.Equal(now) || s.Fails != 0 {
			t.Errorf("%s: signal %v, jobs %d, last good %v, fails %d", id, s.Signal, s.Jobs, s.LastGoodAt, s.Fails)
		}
	}

	// Nothing is due an hour later except the feeds, which answer 304.
	now = now.Add(time.Hour)
	pub.events = nil
	res, err = tk.Tick(context.Background(), time.Time{})
	if err != nil || res.Due != 2 || res.Polled != 0 || len(pub.events) != 0 {
		t.Fatalf("second tick %+v %v, %d events", res, err, len(pub.events))
	}

	// A day later the feeds are re-read (fresh validators lost) and the
	// same evidence publishes nothing new.
	now = now.Add(24 * time.Hour)
	for id, s := range st.states {
		s.Validators = fetch.Validators{}
		st.states[id] = s
	}
	res, err = tk.Tick(context.Background(), time.Time{})
	if err != nil || res.Polled != 5 || res.Signals != 0 || len(pub.events) != 0 {
		t.Fatalf("repeat tick %+v %v, %d events", res, err, len(pub.events))
	}
}

func TestTickWithoutWatchersFetchesNothing(t *testing.T) {
	g := &fileGetter{}
	tk := &Ticker{Store: &memStore{states: map[string]radar.SourceState{}}, Getter: g, Now: time.Now,
		Emit: &Emitter{Pub: &memPub{}, Windows: &MemWindows{}, Now: time.Now}}
	if res, err := tk.Tick(context.Background(), time.Time{}); err != nil || res.Due != 0 || len(g.gets) != 0 {
		t.Fatalf("%+v %v %v", res, err, g.gets)
	}
}

type failPub struct{}

func (failPub) Publish(context.Context, []byte) error { return errors.New("pubsub down") }

func TestFailedPublishSavesNothing(t *testing.T) {
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	wins := &MemWindows{}
	s := Signal{Type: Funding, Source: SrcUKTN, At: now, Company: jobs.Company{ID: "a", Name: "A"}, Key: "k"}
	if _, _, err := (&Emitter{Pub: failPub{}, Windows: wins, Now: func() time.Time { return now }}).Emit(context.Background(), s); err == nil {
		t.Fatal("want the publish error")
	}
	if len(wins.M["a"].Entries) != 0 {
		t.Fatal("a signal that was not published was saved")
	}
	isNew, _, err := (&Emitter{Pub: &memPub{}, Windows: wins, Now: func() time.Time { return now }}).Emit(context.Background(), s)
	if err != nil || !isNew {
		t.Fatalf("retry: new=%v %v", isNew, err)
	}
}
