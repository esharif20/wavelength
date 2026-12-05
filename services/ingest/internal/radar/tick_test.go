package radar

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/esharif20/wavelength/services/ingest/internal/fetch"
	"github.com/esharif20/wavelength/services/ingest/internal/jobs"
	"github.com/esharif20/wavelength/services/ingest/internal/pipeline"
	"github.com/esharif20/wavelength/services/ingest/internal/sources"
)

type memStore struct {
	companies []CompanyRow
	states    map[string]SourceState
}

func (m *memStore) PollableCompanies(context.Context) ([]CompanyRow, error) { return m.companies, nil }
func (m *memStore) SourceStates(_ context.Context, ids []string) (map[string]SourceState, error) {
	out := map[string]SourceState{}
	for _, id := range ids {
		if s, ok := m.states[id]; ok {
			out[id] = s
		}
	}
	return out, nil
}
func (m *memStore) PutSourceState(ctx context.Context, id string, s SourceState) error {
	if err := ctx.Err(); err != nil {
		return err // as Firestore does past the request deadline
	}
	m.states[id] = s
	return nil
}

type memPub struct {
	mu   sync.Mutex
	msgs []jobs.Event
}

func (p *memPub) Publish(_ context.Context, b []byte) error {
	var e jobs.Event
	if err := json.Unmarshal(b, &e); err != nil {
		return err
	}
	p.mu.Lock()
	p.msgs = append(p.msgs, e)
	p.mu.Unlock()
	return nil
}

// rewrite sends every source's real URL to the fixture server, keyed by host.
type rewrite struct {
	c    *fetch.Client
	base string
}

func (r rewrite) Get(ctx context.Context, u string, v fetch.Validators) (*fetch.Response, error) {
	for host, path := range map[string]string{
		"https://boards-api.greenhouse.io/v1/boards/gocardless/jobs?content=true&pay_transparency=true": "/greenhouse.json",
		"https://api.lever.co/v0/postings/palantir?mode=json":                                           "/lever.json",
		"https://api.ashbyhq.com/posting-api/job-board/synthesia?includeCompensation=true":              "/ashby.json",
		"https://www.workable.com/boards/workable.xml":                                                  "/workable.xml",
	} {
		if u == host {
			return r.c.Get(ctx, r.base+path, v)
		}
	}
	if strings.HasPrefix(u, "https://hn.algolia.com/api/v1/search_by_date") {
		return r.c.Get(ctx, r.base+"/hn_stories.json", v)
	}
	if strings.HasPrefix(u, "https://hn.algolia.com/api/v1/search") {
		return r.c.Get(ctx, r.base+"/hn_comments.json", v)
	}
	return r.c.Get(ctx, r.base+"/missing", v)
}

func fixtures(t *testing.T) string {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(r.URL.Path, "/")
		etag := `"` + name + `"`
		if r.Header.Get("If-None-Match") == etag {
			w.WriteHeader(304)
			return
		}
		b, err := os.ReadFile("../sources/testdata/" + name)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("ETag", etag)
		w.Write(b)
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func setup(t *testing.T) (*Ticker, *memStore, *memPub, *time.Time) {
	c := fetch.New("test")
	c.Interval = 0
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	yes := true
	st := &memStore{states: map[string]SourceState{}, companies: []CompanyRow{
		{ID: "gocardless", Name: "GoCardless", ATSType: "greenhouse", ATSSlug: "gocardless", Sponsor: &yes},
		{ID: "palantir", Name: "Palantir", ATSType: "lever", ATSSlug: "palantir"},
		{ID: "synthesia", Name: "Synthesia", ATSType: "ashby", ATSSlug: "synthesia"},
		{ID: "northwind", Name: "Northwind", ATSType: "workable", ATSSlug: "northwind"},
	}}
	pub := &memPub{}
	clock := func() time.Time { return now }
	tk := &Ticker{Store: st, Getter: rewrite{c, fixtures(t)}, Pipeline: &pipeline.Pipeline{Pub: pub, Store: pipeline.NewMemStore(), Now: clock}, Now: clock}
	return tk, st, pub, &now
}

func TestTickPollsEverySourceThenOnlyDueOnes(t *testing.T) {
	tk, st, pub, now := setup(t)
	res, err := tk.Tick(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	// greenhouse 2 + lever 2 + ashby 2 + workable 2 + hn 2.
	if res.Due != 5 || res.Polled != 5 || res.Published != 10 || len(res.Errors) != 0 {
		t.Fatalf("%+v", res)
	}
	if len(pub.msgs) != 10 {
		t.Fatalf("published %d", len(pub.msgs))
	}
	for _, e := range pub.msgs {
		if e.Kind != "job" || e.EventID == "" || e.CanonicalKey == "" || e.Text == "" || e.ContentHash == "" || e.Trace.PublishedAt == "" {
			t.Fatalf("bad event %+v", e)
		}
	}
	if st.states["greenhouse:gocardless"].Validators.ETag == "" {
		t.Fatal("validators not stored")
	}
	if gs := st.states["greenhouse:gocardless"]; gs.Outcome != "published" || gs.Published != 2 || !gs.NextDueAt.Equal(now.Add(time.Hour)) {
		t.Fatalf("sweep state %+v", gs)
	}

	// 30 minutes later nothing is due.
	*now = now.Add(30 * time.Minute)
	if res, _ := tk.Tick(context.Background()); res.Due != 0 {
		t.Fatalf("due %d", res.Due)
	}
	// After an hour the boards are due again and answer 304: nothing published.
	*now = now.Add(31 * time.Minute)
	res, _ = tk.Tick(context.Background())
	if res.Due != 3 || res.NotModified != 3 || res.Published != 0 {
		t.Fatalf("%+v", res)
	}
	if gs := st.states["greenhouse:gocardless"]; gs.Outcome != "unchanged" || gs.Published != 0 {
		t.Fatalf("sweep state after 304 %+v", gs)
	}
	if len(pub.msgs) != 10 {
		t.Fatal("304 published")
	}
}

func TestTickBudgetDefersOldestLast(t *testing.T) {
	tk, _, _, now := setup(t)
	calls := 0
	tk.Now = func() time.Time { calls++; return now.Add(time.Duration(calls) * time.Minute) }
	tk.Budget = 3 * time.Minute
	res, _ := tk.Tick(context.Background())
	if res.Deferred == 0 || res.Polled+res.Deferred+len(res.Errors) != res.Due {
		t.Fatalf("%+v", res)
	}
}

func TestSponsorRegisterUsedWhenAdSilent(t *testing.T) {
	tk, _, pub, _ := setup(t)
	if _, err := tk.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, e := range pub.msgs {
		if e.Source == sources.Greenhouse && (e.Sponsor == nil || !*e.Sponsor) {
			t.Fatalf("greenhouse sponsor %v", e.Sponsor)
		}
	}
}

// JR-39: a watched or learned board is due again after FastInterval, the
// rest after their hourly interval.
func TestFastBoardsArePolledEveryFiveMinutes(t *testing.T) {
	tk, st, _, now := setup(t)
	st.companies[1].Fast = true // palantir (lever)
	if _, err := tk.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := st.states["lever:palantir"].NextDueAt; !got.Equal(now.Add(FastInterval)) {
		t.Fatalf("fast next due %v", got)
	}
	*now = now.Add(FastInterval)
	res, err := tk.Tick(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.Due != 1 || res.Polled+res.NotModified != 1 {
		t.Fatalf("after 5 min only the fast board is due: %+v", res)
	}
}

// slowFeed is the Workable feed that never finishes inside the request
// (the real one is about 870 MB): it blocks until the context ends.
type slowFeed struct{ inner rewrite }

func (s slowFeed) Get(ctx context.Context, u string, v fetch.Validators) (*fetch.Response, error) {
	if strings.Contains(u, "workable.xml") {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	return s.inner.Get(ctx, u, v)
}

// e2e F9: on a cold sweep every source is equally old and the Workable
// feed came first, ate the whole request and, past the deadline, its
// state was never saved, so it came first again every tick and the
// boards were never polled. Boards now go before the feed, and a source's
// state is saved even after the deadline.
func TestFeedCannotStarveTheBoards(t *testing.T) {
	tk, st, _, _ := setup(t)
	tk.Getter = slowFeed{tk.Getter.(rewrite)}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	res, _ := tk.Tick(ctx)
	for _, id := range []string{"greenhouse:gocardless", "lever:palantir", "ashby:synthesia"} {
		if st.states[id].PolledAt.IsZero() {
			t.Fatalf("%s not polled: %+v", id, res)
		}
	}
	if ws, ok := st.states[sources.WorkableFeed().ID]; !ok || ws.PolledAt.IsZero() || ws.Outcome != "error" {
		t.Fatalf("feed state not saved: %+v", ws)
	}
}

// A feed overdue by twice its interval goes back to oldest-first, so a
// tick full of boards cannot starve it either.
func TestOverdueFeedGoesFirst(t *testing.T) {
	tk, st, _, now := setup(t)
	feed := sources.WorkableFeed().ID
	st.states[feed] = SourceState{PolledAt: now.Add(-49 * time.Hour)}
	for _, id := range []string{"greenhouse:gocardless", "lever:palantir", "ashby:synthesia", sources.HNThread().ID} {
		st.states[id] = SourceState{PolledAt: now.Add(-90 * time.Minute)} // due, but newer than the feed
	}
	calls := 0
	tk.Now = func() time.Time { calls++; return now.Add(time.Duration(calls) * time.Minute) }
	tk.Budget = 2 * time.Minute // room to start one source
	tk.Tick(context.Background())
	if !st.states[feed].PolledAt.After(*now) {
		t.Fatalf("overdue feed not polled first: %+v", st.states)
	}
}

// A board found by discovery is polled at once through the same fetch,
// pipeline and identity as a tick, and its state stored, so the next tick
// sees it as just polled rather than publishing it again.
func TestPollOnePublishesANewBoardLikeATick(t *testing.T) {
	tk, st, pub, now := setup(t)
	p, err := tk.PollOne(context.Background(), CompanyRow{ID: "synthesia", Name: "Synthesia", ATSType: "ashby", ATSSlug: "synthesia", Fast: true})
	if err != nil {
		t.Fatal(err)
	}
	if p.Roles != 2 || p.Published != 2 || p.Outcome != "published" || len(pub.msgs) != 2 {
		t.Fatalf("%+v, %d published", p, len(pub.msgs))
	}
	if s := st.states["ashby:synthesia"]; !s.PolledAt.Equal(*now) || !s.NextDueAt.Equal(now.Add(FastInterval)) {
		t.Fatalf("state %+v", s)
	}
	// The tick that follows doesn't poll it again: it isn't due yet.
	pub.msgs = nil
	if _, err := tk.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, e := range pub.msgs {
		if e.Company.ID == "synthesia" {
			t.Fatalf("re-published %s", e.EventID)
		}
	}
	// Workable boards arrive through the feed.
	if p, err := tk.PollOne(context.Background(), CompanyRow{ID: "northwind", ATSType: "workable", ATSSlug: "northwind"}); err != nil || p.Outcome != "not_polled" {
		t.Fatalf("workable %+v %v", p, err)
	}
}

// spyGetter records the validators each URL was fetched with.
type spyGetter struct {
	Getter interface {
		Get(ctx context.Context, u string, v fetch.Validators) (*fetch.Response, error)
	}
	mu   sync.Mutex
	with map[string]bool // url -> a fetch carried validators
}

func (s *spyGetter) Get(ctx context.Context, u string, v fetch.Validators) (*fetch.Response, error) {
	s.mu.Lock()
	if s.with == nil {
		s.with = map[string]bool{}
	}
	s.with[u] = s.with[u] || v != (fetch.Validators{})
	s.mu.Unlock()
	return s.Getter.Get(ctx, u, v)
}

// A board whose stored level_v is below the current one is polled once without validators, though it is not
// due by interval and would answer 304; its level_v is then set, and the next tick leaves it alone.
func TestTickReadsABoardInFullOnceWhenItsLevelVersionIsOld(t *testing.T) {
	tk, st, _, now := setup(t)
	spy := &spyGetter{Getter: tk.Getter}
	tk.Getter = spy
	if res, _ := tk.Tick(context.Background()); res.Polled != 5 {
		t.Fatalf("%+v", res)
	}
	gh, lv := "greenhouse:gocardless", "lever:palantir"
	if st.states[gh].LevelV != pipeline.LevelVersion {
		t.Fatalf("level_v %d", st.states[gh].LevelV)
	}
	// As stored before level inference: validators kept, level_v 0.
	for _, id := range []string{gh, lv} {
		s := st.states[id]
		s.LevelV = 0
		st.states[id] = s
	}
	*now = now.Add(10 * time.Minute) // nothing is due by interval
	spy.with = nil
	res, _ := tk.Tick(context.Background())
	if res.Due != 2 || res.Polled != 2 || res.NotModified != 0 || len(res.Errors) != 0 {
		t.Fatalf("%+v", res)
	}
	for u, with := range spy.with {
		if with {
			t.Errorf("%s fetched with validators", u)
		}
	}
	if st.states[gh].LevelV != pipeline.LevelVersion || st.states[lv].LevelV != pipeline.LevelVersion {
		t.Fatal("level_v not stored")
	}
	if res, _ := tk.Tick(context.Background()); res.Due != 0 {
		t.Fatalf("polled again: %+v", res)
	}
}

// A poll that fails keeps the old level_v, so the board is read in full on the next tick.
func TestAFailedFullReadKeepsTheLevelVersionForARetry(t *testing.T) {
	tk, st, _, now := setup(t)
	st.companies = []CompanyRow{{ID: "ghost", Name: "Ghost", ATSType: "greenhouse", ATSSlug: "ghost"}}
	tk.Tick(context.Background())
	if s := st.states["greenhouse:ghost"]; s.Outcome != "error" || s.LevelV != 0 {
		t.Fatalf("%+v", s)
	}
	*now = now.Add(2 * time.Hour)
	if res, _ := tk.Tick(context.Background()); res.Due == 0 {
		t.Fatalf("not retried: %+v", res)
	}
}

// The per-tick budget still spreads the reads: boards left over are read on later ticks.
func TestStaleLevelVersionsRespectTheTickBudget(t *testing.T) {
	tk, st, _, now := setup(t)
	tk.Tick(context.Background())
	for id, s := range st.states {
		s.LevelV = 0
		st.states[id] = s
	}
	*now = now.Add(10 * time.Minute)
	calls := 0
	base := *now
	tk.Now = func() time.Time { calls++; return base.Add(time.Duration(calls) * time.Minute) }
	tk.Budget = 3 * time.Minute
	res, _ := tk.Tick(context.Background())
	if res.Deferred == 0 || res.Due < 3 {
		t.Fatalf("%+v", res)
	}
}
