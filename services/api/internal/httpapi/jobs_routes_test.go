package httpapi_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/activity"
	"github.com/esharif20/wavelength/services/api/internal/fill"
	"github.com/esharif20/wavelength/services/api/internal/hiring"
	"github.com/esharif20/wavelength/services/api/internal/httpapi"
	"github.com/esharif20/wavelength/services/api/internal/market"
	"github.com/esharif20/wavelength/services/api/internal/search"
	"github.com/esharif20/wavelength/services/api/internal/spokes"
	"github.com/esharif20/wavelength/services/api/internal/store"
	"github.com/esharif20/wavelength/services/api/internal/testutil"
)

type noSources struct{}

func (noSources) List(context.Context) ([]activity.Source, error) { return nil, nil }

func jobsHarness(t *testing.T) (*harness, *search.Archive, *int) {
	h := newHarness(t, "dev")
	e := h.e
	ps := &search.Profiles{Store: e.Store, Blob: e.Blob, Concepts: testutil.Concepts()}
	a := &search.Archive{Blob: e.Blob, Lister: search.MemLister{Mem: e.Blob}, Now: e.Clock.Now}
	ticks := 0
	j := &httpapi.JobsRoutes{
		Search: &search.Service{Profiles: ps, Archive: a, Embed: e.Embed, Concepts: testutil.Concepts()},
		Activity: &activity.Service{Profiles: ps, Archive: a, Store: e.Store, Sources: noSources{}, Now: e.Clock.Now,
			Trigger: func(context.Context) error { ticks++; return nil }},
		Market:  &market.Service{Profiles: ps, Archive: a, Store: e.Store, Embed: e.Embed},
		Archive: a,
		Hiring:  &hiring.Service{Store: e.Store, Now: e.Clock.Now, Watchers: watchers{"acme": {"alice"}}},
		Fill:    &fill.Filler{Profiles: ps, Archive: a, Core: e.Core, Now: e.Clock.Now},
		Spokes:  &spokes.Service{Core: e.Core, Profiles: ps, Archive: a, Embed: e.Embed},
	}
	e.Core.LiveScore = j.Spokes.Scorer // as main.go
	e.Core.Calibrate = j.Search.CalibrateSub
	h.srv.AfterCV = func(ctx context.Context, uid string) (*store.FillStats, error) {
		res, err := j.Fill.Run(ctx, uid, true)
		return &res.Stats, err
	}
	h.srv.Extra = append(h.srv.Extra, j.Register)
	h.h = h.srv.Handler()
	return h, a, &ticks
}

type watchers map[string][]string

func (w watchers) Watchers(_ context.Context, id string) ([]string, error) { return w[id], nil }

func TestPushSignalsDeliversHiringSoon(t *testing.T) {
	h, _, _ := jobsHarness(t)
	h.mustJSON(h.do("POST", "/profile/cv", map[string]any{"tex": "\\documentclass{article}"}, creds{user: "alice"}), 200, nil)
	ev := `{"event_id":"h1","kind":"hiring_soon","source":"radar","title":"Acme is likely hiring soon","url":"u",
"published_at":"2026-12-03T12:00:00Z","company":{"id":"acme","name":"Acme"},
"signals":[{"type":"funding","source":"uktn","at":"2026-11-20T00:00:00Z"},{"type":"launch","source":"yc","at":"2026-12-02T00:00:00Z"}]}`
	for i := 0; i < 2; i++ { // the redelivery is harmless
		if w := h.do("POST", "/push/signals", jobPush(ev), creds{}); w.Code != 204 {
			t.Fatalf("push: %d %s", w.Code, w.Body)
		}
	}
	if w := h.do("POST", "/push/signals", jobPush(`{"kind":"hiring_soon"}`), creds{}); w.Code != 204 {
		t.Fatalf("malformed must be acked: %d", w.Code)
	}
	p, _ := h.e.Store.GetProfile(context.Background(), "alice")
	ds, err := h.e.Store.ListDeliveries(context.Background(), p.SubID, 10)
	if err != nil || len(ds) != 1 || ds[0].Kind != "hiring_soon" || len(ds[0].Signals) != 2 {
		t.Fatalf("%+v %v", ds, err)
	}
}

func jobPush(event string) map[string]any {
	return map[string]any{"message": map[string]any{"data": base64.StdEncoding.EncodeToString([]byte(event)), "messageId": "m1"}}
}

func TestJobsRoutesOwnerOnly(t *testing.T) {
	h, _, _ := jobsHarness(t)
	_, _, _, sbxTok := h.setup(creds{user: "alice"})
	routes := []struct {
		method, path string
		body         any
	}{
		{"POST", "/search", map[string]any{"text": "go"}},
		{"GET", "/activity", nil},
		{"GET", "/market", nil},
		{"POST", "/check-now", nil},
		{"POST", "/admin/pack-jobs", nil},
		{"POST", "/profile/fill?dry_run=1", nil},
	}
	// Before a CV: not found, except the reads that answer an empty 200
	// (e2e-live #25) and packing, which needs no profile. Sandbox:
	// forbidden. Not signed in: 401.
	for _, rt := range routes {
		want := 404
		if rt.path == "/admin/pack-jobs" || rt.method == "GET" && (rt.path == "/activity" || rt.path == "/market") {
			want = 200
		}
		if w := h.do(rt.method, rt.path, rt.body, creds{user: "alice"}); w.Code != want {
			t.Errorf("%s %s before CV: %d %s", rt.method, rt.path, w.Code, w.Body)
		}
		if w := h.do(rt.method, rt.path, rt.body, creds{sandbox: sbxTok}); w.Code != 403 {
			t.Errorf("%s %s with sandbox token: %d", rt.method, rt.path, w.Code)
		}
		if w := h.do(rt.method, rt.path, rt.body, creds{}); w.Code != 401 {
			t.Errorf("%s %s anonymous: %d", rt.method, rt.path, w.Code)
		}
		if w := h.do(rt.method, rt.path, rt.body, creds{user: "eve"}); w.Code != 403 {
			t.Errorf("%s %s not allowlisted: %d", rt.method, rt.path, w.Code)
		}
	}
}

func TestJobsRoutesEndToEnd(t *testing.T) {
	h, a, ticks := jobsHarness(t)
	h.mustJSON(h.do("POST", "/profile/cv", map[string]any{"tex": "\\documentclass{article}"}, creds{user: "alice"}), 200, nil)

	// A job Event arrives through the push and is archived; a research
	// Event is ignored.
	q := testutil.RandUnit(77)
	h.e.Embed.Vectors["compilers"] = q
	vecJSON, _ := json.Marshal(testutil.Toward(q, 0.9, 78))
	job := `{"event_id":"j1","kind":"job","lifecycle":"opened","title":"Compiler Engineer","company":{"id":"acme","name":"Acme"},
"seniority":"senior","skills":["Rust"],"vector":` + string(vecJSON) + `}`
	if w := h.do("POST", "/push/job-vectors", jobPush(job), creds{}); w.Code != 204 {
		t.Fatalf("push: %d %s", w.Code, w.Body)
	}
	if w := h.do("POST", "/push/job-vectors", jobPush(`{"event_id":"r1","source":"arxiv"}`), creds{}); w.Code != 204 {
		t.Fatalf("research push: %d", w.Code)
	}
	if w := h.do("POST", "/push/job-vectors", map[string]any{"message": map[string]any{"data": "!!"}}, creds{}); w.Code != 204 {
		t.Fatalf("malformed push must be acked: %d", w.Code)
	}
	jobs, err := a.Recent(context.Background(), 1)
	if err != nil || len(jobs) != 1 || jobs[0].EventID != "j1" {
		t.Fatalf("archive %+v %v", jobs, err)
	}

	var sr search.Response
	sw := h.do("POST", "/search", map[string]any{"text": "compilers", "all": true}, creds{user: "alice"})
	// Where a search's time went, stage by stage, for the browser's network panel.
	if st := sw.Header().Get("Server-Timing"); !strings.Contains(st, "embed;dur=") || !strings.Contains(st, "judge;dur=") || !strings.Contains(st, "encode;dur=") {
		t.Fatalf("Server-Timing %q", st)
	}
	h.mustJSON(sw, 200, &sr)
	if len(sr.Results) != 1 || sr.Results[0].Outcome != search.OutcomeRemoved || sr.Results[0].Rule != search.RuleSeniority {
		t.Fatalf("search %+v", sr)
	}
	if w := h.do("POST", "/search", map[string]any{"text": "x", "days": 99}, creds{user: "alice"}); w.Code != 400 {
		t.Fatalf("bad days: %d", w.Code)
	}
	// The search box's reading: the archive is warm after the search.
	var rd search.ReadAnswer
	h.mustJSON(h.do("GET", "/search/read?q=compilers+in+lon", nil, creds{user: "alice"}), 200, &rd)
	if rd.Read == nil || rd.Suggestions == nil {
		t.Fatalf("read %+v", rd)
	}
	if w := h.do("GET", "/search/read?q=x", nil, creds{}); w.Code != 401 {
		t.Fatalf("read signed out: %d", w.Code)
	}

	var ar activity.Response
	h.mustJSON(h.do("GET", "/activity", nil, creds{user: "alice"}), 200, &ar)
	if len(ar.Events) != 1 || ar.Events[0].Rule != search.RuleSeniority {
		t.Fatalf("activity %+v", ar)
	}

	var mr market.Response
	h.mustJSON(h.do("GET", "/market?scope=seen", nil, creds{user: "alice"}), 200, &mr)
	if mr.Scope != "seen" || mr.Jobs != 0 {
		t.Fatalf("market %+v", mr)
	}
	if w := h.do("GET", "/market?scope=all", nil, creds{user: "alice"}); w.Code != 400 {
		t.Fatalf("bad scope: %d", w.Code)
	}

	var packed struct{ Packed []string }
	h.mustJSON(h.do("POST", "/admin/pack-jobs", nil, creds{user: "alice"}), 200, &packed)
	if len(packed.Packed) != 1 {
		t.Fatalf("packed %v", packed)
	}
	cold := &search.Archive{Blob: h.e.Blob, Lister: search.MemLister{Mem: h.e.Blob}, Now: h.e.Clock.Now}
	if jobs, err := cold.Recent(context.Background(), 1); err != nil || len(jobs) != 1 {
		t.Fatalf("after packing: %v %v", jobs, err)
	}

	h.mustJSON(h.do("POST", "/check-now", nil, creds{user: "alice"}), 202, nil)
	if w := h.do("POST", "/check-now", nil, creds{user: "alice"}); w.Code != 429 || *ticks != 1 {
		t.Fatalf("second check-now: %d ticks=%d", w.Code, *ticks)
	}
}

// JR-41: a CV upload fills the inbox from the archive before it replies,
// and POST /profile/fill?dry_run=1 lists picks without delivering.
func TestCVUploadFillsInbox(t *testing.T) {
	h, a, _ := jobsHarness(t)
	cv := map[string]any{"tex": "\\documentclass{article}"}
	h.mustJSON(h.do("POST", "/profile/cv", cv, creds{user: "alice"}), 200, nil)
	v, err := (&search.Profiles{Store: h.e.Store, Blob: h.e.Blob, Concepts: testutil.Concepts()}).Load(context.Background(), "alice")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Put(context.Background(), search.Job{EventID: "j1", Title: "Software Engineer", Company: search.Company{Name: "Acme"},
		Lifecycle: "opened", Vector: testutil.Toward(v.Vector, 0.97, 3), Attrs: map[string]string{"seniority": "junior"}}); err != nil {
		t.Fatal(err)
	}
	var dry fill.Result
	h.mustJSON(h.do("POST", "/profile/fill?dry_run=1", nil, creds{user: "alice"}), 200, &dry)
	if len(dry.Picks) != 1 || dry.Delivered != 0 {
		t.Fatalf("dry %+v", dry)
	}
	if ds, _ := h.e.Store.ListDeliveries(context.Background(), v.Sub.ID, 10); len(ds) != 0 {
		t.Fatalf("dry run delivered %d", len(ds))
	}
	// The upload only queues the fill; the push runs it (the api's CPU is
	// throttled after a reply). Requirement fit is left for the inbox.
	if err := h.e.Blob.Put(context.Background(), "archive/jobs/j1.json",
		[]byte(`{"event_id":"j1","requirements":["Go services","Kubernetes"]}`)); err != nil {
		t.Fatal(err)
	}
	var queued [][]byte
	h.srv.AfterCV = func(ctx context.Context, uid string) (*store.FillStats, error) {
		return nil, httpapi.QueueFill(ctx, pubFunc(func(b []byte) { queued = append(queued, b) }), uid)
	}
	var p store.Profile
	h.mustJSON(h.do("POST", "/profile/cv", cv, creds{user: "alice"}), 200, &p)
	if len(queued) != 1 {
		t.Fatalf("queued %d", len(queued))
	}
	if ds, _ := h.e.Store.ListDeliveries(context.Background(), p.SubID, 10); len(ds) != 0 {
		t.Fatalf("upload delivered %d before the push", len(ds))
	}
	for i := 0; i < 2; i++ { // a redelivery adds nothing
		if w := h.do("POST", "/push/fill", jobPush(string(queued[0])), creds{}); w.Code != 204 {
			t.Fatalf("push fill: %d %s", w.Code, w.Body)
		}
	}
	if w := h.do("POST", "/push/fill", jobPush(`{"uid":""}`), creds{}); w.Code != 204 {
		t.Fatalf("malformed must be acked: %d", w.Code)
	}
	ds, err := h.e.Store.ListDeliveries(context.Background(), p.SubID, 10)
	if err != nil || len(ds) != 1 || ds[0].EventID != "j1" || len(ds[0].RequirementFit) != 0 {
		t.Fatalf("%+v %v", ds, err)
	}
	got, _ := h.e.Store.GetProfile(context.Background(), "alice")
	if got.FillStats == nil || got.FillStats.Picked != 1 {
		t.Fatalf("fill_stats %+v", got.FillStats)
	}
	w := h.do("GET", "/inbox", nil, creds{user: "alice"})
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"j1"`) || !strings.Contains(w.Body.String(), `"Kubernetes"`) {
		t.Fatalf("inbox %d %s", w.Code, w.Body)
	}
	d, _ := h.e.Store.GetDelivery(context.Background(), ds[0].ID)
	if len(d.RequirementFit) != 2 {
		t.Fatalf("fit not stored: %+v", d.RequirementFit)
	}
}

type pubFunc func([]byte)

func (f pubFunc) Publish(_ context.Context, b []byte) error { f(b); return nil }

// JR-49 routes: add, refuse a bad label, list on the profile, the inbox
// carries spoke_ids and dots, delete.
func TestOwnSpokeRoutes(t *testing.T) {
	h, _, _ := jobsHarness(t)
	h.mustJSON(h.do("POST", "/profile/cv", map[string]any{"tex": "\\documentclass{article}"}, creds{user: "alice"}), 200, nil)
	var added struct {
		Spoke    struct{ ID, Label string } `json:"spoke"`
		SpokeIDs []string                   `json:"spoke_ids"`
		Dots     struct {
			BB float64   `json:"bb"`
			BD []float64 `json:"bd"`
		} `json:"dots"`
	}
	h.mustJSON(h.do("POST", "/profile/spokes", map[string]any{"label": "Fintech"}, creds{user: "alice"}), 201, &added)
	if added.Spoke.ID != "own:fintech" || len(added.SpokeIDs) != len(added.Dots.BD) || added.Dots.BB == 0 {
		t.Fatalf("%+v", added)
	}
	if w := h.do("POST", "/profile/spokes", map[string]any{"label": "x"}, creds{user: "alice"}); w.Code != 400 || !strings.Contains(w.Body.String(), "bad_label") {
		t.Fatalf("bad label: %d %s", w.Code, w.Body)
	}
	var p struct {
		OwnSpokes []struct{ ID string } `json:"own_spokes"`
	}
	h.mustJSON(h.do("GET", "/profile", nil, creds{user: "alice"}), 200, &p)
	if len(p.OwnSpokes) != 1 {
		t.Fatalf("profile %+v", p)
	}
	var in struct {
		SpokeIDs []string `json:"spoke_ids"`
	}
	h.mustJSON(h.do("GET", "/inbox", nil, creds{user: "alice"}), 200, &in)
	if len(in.SpokeIDs) == 0 || in.SpokeIDs[len(in.SpokeIDs)-1] != "own:fintech" {
		t.Fatalf("inbox spoke_ids %v", in.SpokeIDs)
	}
	if w := h.do("DELETE", "/profile/spokes/own:fintech", nil, creds{user: "alice"}); w.Code != 204 {
		t.Fatalf("delete: %d %s", w.Code, w.Body)
	}
	if w := h.do("DELETE", "/profile/spokes/own:fintech", nil, creds{user: "alice"}); w.Code != 404 {
		t.Fatalf("second delete: %d", w.Code)
	}
}

// JR-59: the avoid list is owner-only, listed on GET /profile (labels
// only, never the vector), and removable.
func TestAvoidRoutes(t *testing.T) {
	h, _, _ := jobsHarness(t)
	alice := creds{user: "alice"}
	h.mustJSON(h.do("POST", "/profile/cv", map[string]any{"tex": "\\documentclass{article}"}, alice), 200, nil)
	if w := h.do("POST", "/profile/avoid", map[string]any{"label": "betting firms"}, creds{user: "eve"}); w.Code != 403 {
		t.Fatalf("non-allowlisted: %d", w.Code)
	}
	var a struct{ ID, Label string }
	h.mustJSON(h.do("POST", "/profile/avoid", map[string]any{"label": "betting firms"}, alice), 201, &a)
	if a.ID != "avoid:betting-firms" {
		t.Fatalf("%+v", a)
	}
	w := h.do("GET", "/profile", nil, alice)
	if !strings.Contains(w.Body.String(), `"avoid":[{"id":"avoid:betting-firms"`) || strings.Contains(w.Body.String(), "phrase") {
		t.Fatalf("profile: %s", w.Body)
	}
	if w := h.do("DELETE", "/profile/avoid/"+a.ID, nil, alice); w.Code != 204 {
		t.Fatalf("delete: %d %s", w.Code, w.Body)
	}
	if w := h.do("DELETE", "/profile/avoid/"+a.ID, nil, alice); w.Code != 404 {
		t.Fatalf("second delete: %d", w.Code)
	}
}

// F2 (e2e): a PATCH that changes what the fill would pick (rules, bar,
// target, stretch) or an own spoke added or removed queues a refill, so
// "Graduate only" refills the inbox rather than emptying it. A
// weight-only PATCH (a dial drag) does not: the inbox re-ranks in place.
func TestProfileChangesQueueARefill(t *testing.T) {
	h, _, _ := jobsHarness(t)
	h.mustJSON(h.do("POST", "/profile/cv", map[string]any{"tex": "\\documentclass{article}"}, creds{user: "alice"}), 200, nil)
	var queued []string
	h.srv.Refill = func(ctx context.Context, uid string) error {
		queued = append(queued, uid)
		return nil
	}
	h.mustJSON(h.do("PATCH", "/profile", map[string]any{"rules": map[string]any{"role_types": []string{"graduate"}}}, creds{user: "alice"}), 200, nil)
	h.mustJSON(h.do("PATCH", "/profile", map[string]any{"threshold": 0.6}, creds{user: "alice"}), 200, nil)
	h.mustJSON(h.do("PATCH", "/profile", map[string]any{"weights": map[string]float64{}}, creds{user: "alice"}), 200, nil)
	if len(queued) != 2 || queued[0] != "alice" {
		t.Fatalf("after patches: %v", queued)
	}
	h.e.Embed.Vectors["robotics"] = testutil.RandUnit(3)
	var added struct {
		Spoke struct{ ID string } `json:"spoke"`
	}
	h.mustJSON(h.do("POST", "/profile/spokes", map[string]any{"label": "robotics"}, creds{user: "alice"}), 201, &added)
	if w := h.do("DELETE", "/profile/spokes/"+added.Spoke.ID, nil, creds{user: "alice"}); w.Code != 204 {
		t.Fatalf("delete %d", w.Code)
	}
	if len(queued) != 4 {
		t.Fatalf("after spokes: %v", queued)
	}
}

// JR-69: today's uncapped funnel, the calendar feed's status on the
// profile, LinkedIn sightings on inbox items, and the owner's labels
// (private, deleted with the profile).
func TestJR69Bundle(t *testing.T) {
	h, a, _ := jobsHarness(t)
	ctx := context.Background()
	h.mustJSON(h.do("POST", "/profile/cv", map[string]any{"tex": "\\documentclass{article}"}, creds{user: "alice"}), 200, nil)
	v, err := (&search.Profiles{Store: h.e.Store, Blob: h.e.Blob, Concepts: testutil.Concepts()}).Load(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}

	// Summary: one above the bar, one below, one too senior, one junk title,
	// one that arrived yesterday (not today's).
	now := h.e.Clock.Now()
	for _, j := range []search.Job{
		{EventID: "up", Title: "Software Engineer", Vector: testutil.Toward(v.Vector, 0.95, 1), ArrivedAt: now},
		{EventID: "down", Title: "Data Engineer", Vector: testutil.RandUnit(2), ArrivedAt: now},
		{EventID: "senior", Title: "Staff Engineer", Vector: testutil.Toward(v.Vector, 0.95, 3), Attrs: map[string]string{"seniority": "senior"}, ArrivedAt: now},
		{EventID: "junk", Title: "Full-time", Vector: testutil.RandUnit(4), ArrivedAt: now},
	} {
		if err := a.Put(ctx, j); err != nil {
			t.Fatal(err)
		}
	}
	var sum struct {
		Scanned, Passed, Above, Picked int
		Removed                        map[string]int `json:"removed_by_reason"`
	}
	h.mustJSON(h.do("GET", "/activity/summary", nil, creds{user: "alice"}), 200, &sum)
	if sum.Scanned != 4 || sum.Passed != 2 || sum.Above != 1 || sum.Removed["seniority"] != 1 || sum.Removed["junk_title"] != 1 {
		t.Fatalf("summary %+v", sum)
	}

	// Yesterday's funnel, for the dock's day-on-day change: from the same
	// scan, by the same rules; a job that arrived yesterday counts there only.
	for _, j := range []search.Job{
		{EventID: "y-up", Title: "Software Engineer", Vector: testutil.Toward(v.Vector, 0.95, 5), ArrivedAt: now.Add(-24 * time.Hour)},
		{EventID: "y-junk", Title: "Full-time", Vector: testutil.RandUnit(6), ArrivedAt: now.Add(-24 * time.Hour)},
		{EventID: "old", Title: "Software Engineer", Vector: testutil.Toward(v.Vector, 0.95, 7), ArrivedAt: now.Add(-49 * time.Hour)},
	} {
		if err := a.Put(ctx, j); err != nil {
			t.Fatal(err)
		}
	}
	var both struct {
		Scanned   int
		Yesterday *struct{ Scanned, Passed, Above, Picked int }
	}
	h.mustJSON(h.do("GET", "/activity/summary", nil, creds{user: "alice"}), 200, &both)
	if both.Scanned != 4 || both.Yesterday == nil || both.Yesterday.Scanned != 2 || both.Yesterday.Passed != 1 || both.Yesterday.Above != 1 || both.Yesterday.Picked != 0 {
		t.Fatalf("yesterday %+v %+v", both, both.Yesterday)
	}

	// Calendar status: off, then on and read once.
	var prof map[string]any
	h.mustJSON(h.do("GET", "/profile", nil, creds{user: "alice"}), 200, &prof)
	if prof["calendar_active"] != false || prof["calendar_last_fetched_at"] != nil {
		t.Fatalf("calendar off: %v %v", prof["calendar_active"], prof["calendar_last_fetched_at"])
	}
	var tok struct{ Path string }
	h.mustJSON(h.do("POST", "/calendar/token", nil, creds{user: "alice"}), 200, &tok)
	if w := h.do("GET", tok.Path, nil, creds{}); w.Code != 200 {
		t.Fatalf("feed %d", w.Code)
	}
	h.mustJSON(h.do("GET", "/profile", nil, creds{user: "alice"}), 200, &prof)
	if prof["calendar_active"] != true || prof["calendar_last_fetched_at"] == nil {
		t.Fatalf("calendar on: %v %v", prof["calendar_active"], prof["calendar_last_fetched_at"])
	}
	if strings.Contains(h.do("GET", "/profile", nil, creds{user: "alice"}).Body.String(), "calendar_token") {
		t.Fatal("token hash sent")
	}

	// Sightings: a LinkedIn alert showed "up" 90 s after we had it.
	d := store.Delivery{ID: store.DeliveryID(v.Profile.SubID, "up"), SubID: v.Profile.SubID, OwnerUID: "alice", EventID: "up", Kind: "job",
		Score: 0.95, Threshold: 0.5, Hops: store.Hops{Delivered: now.UTC().Format(time.RFC3339Nano)},
		Event: store.DeliveryEvent{Title: "Software Engineer", PublishedAt: now.Format(time.RFC3339)}}
	if err := h.e.Store.CreateDelivery(ctx, d); err != nil {
		t.Fatal(err)
	}
	if err := h.e.Store.CreateSighting(ctx, store.NewSighting("alice", "up", "linkedin_alert", now.Add(90*time.Second), now)); err != nil {
		t.Fatal(err)
	}
	w := h.do("GET", "/inbox", nil, creds{user: "alice"})
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"lead_s":90`) || !strings.Contains(w.Body.String(), `"linkedin_at"`) {
		t.Fatalf("inbox sightings %d %s", w.Code, w.Body)
	}

	// Labels.
	if w := h.do("POST", "/labels", map[string]any{"event_id": "senior", "verdict": "maybe"}, creds{user: "alice"}); w.Code != 400 {
		t.Fatalf("bad verdict %d", w.Code)
	}
	h.mustJSON(h.do("POST", "/labels", map[string]any{"event_id": "senior", "verdict": "show_anyway"}, creds{user: "alice"}), 200, nil)
	h.mustJSON(h.do("POST", "/labels", map[string]any{"event_id": "senior", "verdict": "wrong_level"}, creds{user: "alice"}), 200, nil)
	var ls struct {
		Labels []store.Label `json:"labels"`
	}
	h.mustJSON(h.do("GET", "/labels", nil, creds{user: "alice"}), 200, &ls)
	if len(ls.Labels) != 1 || ls.Labels[0].Verdict != "wrong_level" {
		t.Fatalf("labels %+v", ls.Labels)
	}
	h.mustJSON(h.do("GET", "/labels", nil, creds{user: "bob"}), 200, &ls)
	if len(ls.Labels) != 0 {
		t.Fatal("bob sees alice's labels")
	}
	if w := h.do("DELETE", "/profile", nil, creds{user: "alice"}); w.Code != 204 {
		t.Fatalf("delete %d", w.Code)
	}
	if got, _ := h.e.Store.ListLabels(ctx, "alice"); len(got) != 0 {
		t.Fatal("labels outlived the profile")
	}
}

// e2e F1: the web reads the Job radar's dial ids from the api instead of
// hard-coding ones the api drops.
func TestConceptsByRadar(t *testing.T) {
	h, _, _ := jobsHarness(t)
	job := h.do("GET", "/concepts?radar=job", nil, creds{user: "alice"})
	if job.Code != 200 || !strings.Contains(job.Body.String(), `"ml_ai"`) || !strings.Contains(job.Body.String(), `"startup"`) {
		t.Fatalf("job radar %d %s", job.Code, job.Body)
	}
	if res := h.do("GET", "/concepts", nil, creds{user: "alice"}); res.Code != 200 || strings.Contains(res.Body.String(), `"ml_ai"`) {
		t.Fatalf("default radar %d %s", res.Code, res.Body)
	}
	if res := h.do("GET", "/concepts?radar=x", nil, creds{user: "alice"}); res.Code != 400 {
		t.Fatalf("bad radar %d", res.Code)
	}
}

// 2026-12-03: a parser change re-keyed every Workable job: each came again
// as 'opened' under a new event_id and its old id as 'closed'. The archive
// keeps the live job (old id) with only its card fixed, and the closing of
// an id still open in ingest under another id is ignored.
func TestRekeyedPostingIsARefresh(t *testing.T) {
	h, a, _ := jobsHarness(t)
	h.e.Core.LiveTwin = a.LiveTwin
	ctx := context.Background()
	if err := a.WarmURLs(ctx); err != nil {
		t.Fatal(err)
	}
	vecJSON, _ := json.Marshal(testutil.RandUnit(5))
	push := func(ev string) {
		t.Helper()
		if w := h.do("POST", "/push/job-vectors", jobPush(ev), creds{}); w.Code != 204 {
			t.Fatalf("push %d %s", w.Code, w.Body)
		}
	}
	old := `{"event_id":"old1","kind":"job","lifecycle":"opened","title":"Graduate Engineer","url":"\n   https://apply.workable.com/j/85A14A8F39\n  ",` +
		`"company":{"id":"treatwell","name":"\n  Treatwell\n "},"vector":` + string(vecJSON) + `}`
	push(old)
	h.e.Clock.Add(time.Hour)
	// The same posting under a new id, now with a date.
	push(`{"event_id":"new1","kind":"job","lifecycle":"opened","title":"Graduate Engineer","url":"https://apply.workable.com/j/85A14A8F39",` +
		`"published_at":"2026-12-01T09:12:00Z","company":{"id":"treatwell","name":"Treatwell"},"vector":` + string(vecJSON) + `}`)
	h.e.Store.IngestEvent("new1", "https://apply.workable.com/j/85A14A8F39", "opened")
	h.e.Store.IngestEvent("old1", "\n   https://apply.workable.com/j/85A14A8F39\n  ", "closed")
	// The old id's closing, still open under new1: ignored.
	push(`{"event_id":"old1","kind":"job","lifecycle":"closed","title":"Graduate Engineer","url":"\n   https://apply.workable.com/j/85A14A8F39\n  "}`)

	fresh := &search.Archive{Blob: h.e.Blob, Lister: search.MemLister{Mem: h.e.Blob}, Now: h.e.Clock.Now}
	for name, ar := range map[string]*search.Archive{"live": a, "rescan": fresh} {
		js, err := ar.Recent(ctx, 7)
		if err != nil {
			t.Fatal(err)
		}
		if len(js) != 1 || js[0].EventID != "old1" || js[0].Lifecycle != "opened" || js[0].PublishedAt != "2026-12-01T09:12:00Z" {
			t.Fatalf("%s: %+v", name, js)
		}
	}
	// A real closing (no open twin) still closes.
	push(`{"event_id":"old1","kind":"job","lifecycle":"closed","title":"Graduate Engineer","url":"https://elsewhere.example/j/1"}`)
	if js, _ := a.Recent(ctx, 7); len(js) != 1 || js[0].Lifecycle != "closed" {
		t.Fatalf("real close: %+v", js)
	}
}

// e2e-live P0 #4: the inbox, the client's rescore and the radar summary
// judge by one score, the profile as it is now. A job delivered today by a
// fill (arrived days ago) counts in the funnel; one whose live score fell
// under the bar after the delivery is neither picked nor shown, whatever
// score it was delivered with.
func TestCountsFromOneSource(t *testing.T) {
	h, a, _ := jobsHarness(t)
	ctx := context.Background()
	h.mustJSON(h.do("POST", "/profile/cv", map[string]any{"tex": "\\documentclass{article}"}, creds{user: "alice"}), 200, nil)
	h.mustJSON(h.do("PATCH", "/profile", map[string]any{"threshold": 0.6}, creds{user: "alice"}), 200, nil)
	v, err := (&search.Profiles{Store: h.e.Store, Blob: h.e.Blob, Concepts: testutil.Concepts()}).Load(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	now := h.e.Clock.Now()
	for _, j := range []search.Job{
		{EventID: "fillup", Title: "Software Engineer", Vector: testutil.Toward(v.Vector, 0.9, 1), ArrivedAt: now.Add(-72 * time.Hour)},
		{EventID: "filldown", Title: "Backend Engineer", Vector: testutil.Toward(v.Vector, 0.3, 2), ArrivedAt: now.Add(-72 * time.Hour)},
		{EventID: "fresh", Title: "Platform Engineer", Vector: testutil.Toward(v.Vector, 0.9, 3), ArrivedAt: now},
	} {
		if err := a.Put(ctx, j); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"fillup", "filldown"} {
		// Both were delivered at 0.9; "filldown" is 0.3 against the profile now.
		d := store.Delivery{ID: store.DeliveryID(v.Profile.SubID, id), SubID: v.Profile.SubID, OwnerUID: "alice", EventID: id, Kind: "job",
			Score: 0.9, Threshold: 0.6, Hops: store.Hops{Delivered: now.UTC().Format(time.RFC3339Nano)},
			Event: store.DeliveryEvent{Title: id, PublishedAt: now.Format(time.RFC3339)}}
		if err := h.e.Store.CreateDelivery(ctx, d); err != nil {
			t.Fatal(err)
		}
	}
	var sum struct{ Scanned, Passed, Above, Picked int }
	h.mustJSON(h.do("GET", "/activity/summary", nil, creds{user: "alice"}), 200, &sum)
	if sum.Scanned != 3 || sum.Above != 2 || sum.Picked != 1 {
		t.Fatalf("summary %+v, want scanned 3, above 2, picked 1", sum)
	}
	var in struct {
		Top []struct {
			EventID string  `json:"event_id"`
			Score   float64 `json:"score"`
		} `json:"top"`
		Below struct{ Count int } `json:"below"`
	}
	h.mustJSON(h.do("GET", "/inbox", nil, creds{user: "alice"}), 200, &in)
	if len(in.Top) != 1 || in.Top[0].EventID != "fillup" || in.Below.Count != 0 || math.Abs(in.Top[0].Score-0.9) > 1e-6 {
		t.Fatalf("inbox %+v", in)
	}
}

// e2e-live #25: a fresh account (no CV yet) gets an empty 200 from the
// inbox, activity, the summary and market, not a 404 each. /profile stays
// 404 not_found: it is the web's "upload a CV" signal.
func TestFreshAccountReadsAreEmpty(t *testing.T) {
	h, _, _ := jobsHarness(t)
	for _, path := range []string{"/inbox", "/activity", "/activity/summary", "/market"} {
		w := h.do("GET", path, nil, creds{user: "bob"})
		if w.Code != 200 || strings.Contains(w.Body.String(), "null") {
			t.Errorf("%s: %d %s", path, w.Code, w.Body)
		}
	}
	if w := h.do("GET", "/profile", nil, creds{user: "bob"}); w.Code != 404 {
		t.Errorf("/profile: %d", w.Code)
	}
}

// POST /admin/calibrate (nightly, Cloud Scheduler; or the owner): warms the
// archive scan, then recalibrates every job subscription's bar to its k-th
// best job of the month (core.Recalibrate). A profile saved on a cold
// instance keeps its bar until then.
func TestAdminCalibrateRecomputesBars(t *testing.T) {
	h, a, _ := jobsHarness(t)
	ctx := context.Background()
	h.mustJSON(h.do("POST", "/profile/cv", map[string]any{"tex": "\\documentclass{article}"}, creds{user: "alice"}), 200, nil)
	p, _ := h.e.Store.GetProfile(ctx, "alice")
	cold := p.Threshold
	base, err := (&search.Profiles{Store: h.e.Store, Blob: h.e.Blob, Concepts: testutil.Concepts()}).Load(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	for i := range 80 {
		j := search.Job{EventID: fmt.Sprintf("j%02d", i), Title: fmt.Sprintf("Graduate Engineer %02d", i), Lifecycle: "opened",
			Vector: testutil.Toward(base.Vector, 0.95-float64(i)*0.005, uint64(i+1))}
		if err := a.Put(ctx, j); err != nil {
			t.Fatal(err)
		}
	}
	if w := h.do("POST", "/admin/calibrate", nil, creds{}); w.Code != 401 {
		t.Fatalf("anonymous %d", w.Code)
	}
	var out map[string]int
	h.mustJSON(h.do("POST", "/admin/calibrate", nil, creds{user: "alice"}), 200, &out)
	p, _ = h.e.Store.GetProfile(ctx, "alice")
	sub, _ := h.e.Store.GetSubscription(ctx, p.SubID)
	if out["recalibrated"] != 1 || p.Threshold == cold || sub.Threshold != p.Threshold || sub.BarN != 80 {
		t.Fatalf("out %v, bar %v -> %v (sub %v over %d)", out, cold, p.Threshold, sub.Threshold, sub.BarN)
	}
}
