package search

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/core"
	"github.com/esharif20/wavelength/services/api/internal/store"
	"github.com/esharif20/wavelength/services/api/internal/testutil"
	"github.com/esharif20/wavelength/services/api/internal/vec"
	"github.com/esharif20/wavelength/services/api/internal/verdict"
)

func TestRemovedEveryRule(t *testing.T) {
	r := &store.Rules{Country: "GB", SeniorityMax: "junior", VisaNeeded: true, Fields: []string{"software", "data"}}
	cases := []struct {
		name  string
		rules *store.Rules
		attrs map[string]string
		want  string
	}{
		{"nil rules", nil, map[string]string{"seniority": "senior", "country": "US"}, ""},
		{"passes", r, map[string]string{"seniority": "junior", "country": "GB", "sponsor": "true", "field": "software"}, ""},
		{"too senior", r, map[string]string{"seniority": "mid"}, RuleSeniority},
		{"other country", r, map[string]string{"country": "US"}, RuleCountry},
		{"other country, remote but not remote_ok", r, map[string]string{"country": "US", "remote": "remote"}, RuleCountry},
		{"other country, remote and remote_ok", &store.Rules{Country: "GB", RemoteOK: true}, map[string]string{"country": "US", "remote": "remote"}, ""},
		{"no sponsorship", r, map[string]string{"sponsor": "false"}, RuleVisa},
		{"field not allowed", r, map[string]string{"field": "non_tech"}, RuleField},
		{"tech field not listed", r, map[string]string{"field": "ml"}, RuleField},
		{"unknowns pass", r, map[string]string{"seniority": "unknown", "country": "unknown", "field": ""}, ""},
		{"seniority checked first", r, map[string]string{"seniority": "senior", "country": "US"}, RuleSeniority},
	}
	for _, c := range cases {
		if got := Removed(c.rules, c.attrs); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestJudge(t *testing.T) {
	q := testutil.RandUnit(1)
	near := testutil.Toward(q, 0.8, 2)
	far := testutil.RandUnit(3)
	rules := &store.Rules{SeniorityMax: "junior"}
	if r := Judge(Job{EventID: "a", Vector: near}, q, 0.7, rules); r.Outcome != OutcomeAbove || r.Gap < 0 {
		t.Fatalf("above: %+v", r)
	}
	if r := Judge(Job{EventID: "b", Vector: far}, q, 0.7, rules); r.Outcome != OutcomeBelow || r.Gap >= 0 {
		t.Fatalf("below: %+v", r)
	}
	r := Judge(Job{EventID: "c", Vector: near, Attrs: map[string]string{"seniority": "senior"}}, q, 0.7, rules)
	if r.Outcome != OutcomeRemoved || r.Rule != RuleSeniority || r.Score < 0.7 {
		t.Fatalf("removed keeps its score: %+v", r)
	}
	if r := Judge(Job{EventID: "d", Vector: near, Lifecycle: "closed"}, q, 0.7, nil); r.Outcome != OutcomeClosed {
		t.Fatalf("closed: %+v", r)
	}
}

func newArchive(e *testutil.Env) *Archive {
	return &Archive{Blob: e.Blob, Lister: MemLister{e.Blob}, Now: e.Clock.Now}
}

func TestArchiveRecentWindowLatestAndClosed(t *testing.T) {
	ctx := context.Background()
	e := testutil.New()
	a := newArchive(e)
	v := testutil.RandUnit(9)
	put := func(j Job) {
		t.Helper()
		if err := a.Put(ctx, j); err != nil {
			t.Fatal(err)
		}
	}
	put(Job{EventID: "old", Vector: v})
	e.Clock.Add(8 * 24 * time.Hour)
	put(Job{EventID: "a", Title: "v1", Vector: v, Lifecycle: "opened"})
	e.Clock.Add(24 * time.Hour)
	put(Job{EventID: "a", Title: "v2", Vector: v, Lifecycle: "edited"})
	put(Job{EventID: "b", Vector: v, Lifecycle: "opened"})
	e.Clock.Add(time.Hour)
	put(Job{EventID: "b", Lifecycle: "closed"}) // closed: no vector
	// Redelivery of the same Event overwrites one object.
	put(Job{EventID: "b", Lifecycle: "closed"})

	got, err := a.Recent(ctx, 7)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("%d jobs: %+v", len(got), got)
	}
	byID := map[string]Job{}
	for _, j := range got {
		byID[j.EventID] = j
	}
	if byID["a"].Title != "v2" {
		t.Fatalf("latest edit not kept: %+v", byID["a"])
	}
	if byID["b"].Lifecycle != "closed" || len(byID["b"].Vector) != vec.Dim {
		t.Fatalf("closed job lost its vector: %+v", byID["b"].Lifecycle)
	}
	if _, ok := byID["old"]; ok {
		t.Fatal("job older than the window returned")
	}
	if got[0].EventID != "b" {
		t.Fatal("not newest first")
	}
	if n := len(e.Blob.Keys("jobs/vectors/")); n != 5 {
		t.Fatalf("%d objects, want 5 (one per event, day and closed marker)", n)
	}
}

func TestSearchRanksAndExplains(t *testing.T) {
	ctx := context.Background()
	e := testutil.New()
	if _, err := e.Core.UploadCV(ctx, "alice", "\\begin{document}x\\end{document}"); err != nil {
		t.Fatal(err)
	}
	q := testutil.RandUnit(42)
	e.Embed.Vectors["rust compilers"] = q
	a := newArchive(e)
	for _, j := range []Job{
		{EventID: "hit", Title: "Compiler Engineer", Vector: testutil.Toward(q, 0.95, 5), Attrs: map[string]string{"seniority": "junior", "country": "GB"}},
		{EventID: "senior", Title: "Staff Compiler Engineer", Vector: testutil.Toward(q, 0.9, 6), Attrs: map[string]string{"seniority": "senior"}},
		{EventID: "miss", Title: "Baker", Vector: testutil.RandUnit(7)},
		{EventID: "gone", Title: "Closed", Vector: q, Lifecycle: "closed"},
	} {
		if err := a.Put(ctx, j); err != nil {
			t.Fatal(err)
		}
	}
	s := &Service{Profiles: &Profiles{Store: e.Store, Blob: e.Blob, Concepts: testutil.Concepts()}, Archive: a, Embed: e.Embed, Concepts: testutil.Concepts()}
	res, err := s.Search(ctx, "alice", Query{Text: "rust compilers", All: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.Days != RecentDays || len(res.Results) != 3 || res.Hidden != 0 {
		t.Fatalf("%+v", res)
	}
	out := map[string]Result{}
	for _, r := range res.Results {
		out[r.EventID] = r
	}
	if out["hit"].Outcome != OutcomeAbove || out["senior"].Outcome != OutcomeRemoved || out["senior"].Rule != RuleSeniority || out["miss"].Outcome != OutcomeBelow {
		t.Fatalf("%+v", out)
	}
	if res.Results[0].EventID != "hit" || res.Bar <= 0 {
		t.Fatalf("order %+v bar %v", res.Results, res.Bar)
	}

	// Errors: no text, bad days, a weight out of range, no profile. An
	// unknown concept is dropped, not an error (spokes test).
	for _, q := range []Query{{}, {Text: "x", Days: 31}, {Text: "x", Weights: map[string]float64{"practical": 9}}} {
		var ce *core.Error
		if _, err := s.Search(ctx, "alice", q); !errors.As(err, &ce) || ce.Code != "invalid" {
			t.Errorf("%+v: %v", q, err)
		}
	}
	var ce *core.Error
	if _, err := s.Search(ctx, "bob", Query{Text: "x"}); !errors.As(err, &ce) || ce.Code != "not_found" {
		t.Errorf("no profile: %v", err)
	}
}

func TestProfilesLoadSteersAndKeepsBullets(t *testing.T) {
	ctx := context.Background()
	e := testutil.New()
	p, err := e.Core.UploadCV(ctx, "alice", "\\begin{document}x\\end{document}")
	if err != nil {
		t.Fatal(err)
	}
	ps := &Profiles{Store: e.Store, Blob: e.Blob, Concepts: testutil.Concepts()}
	v, err := ps.Load(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	if v.Sub.ID != p.SubID || len(v.Vector) != vec.Dim || len(v.BulletVecs) != len(p.Bullets) {
		t.Fatalf("sub %s vec %d bullets %d/%d", v.Sub.ID, len(v.Vector), len(v.BulletVecs), len(p.Bullets))
	}
	if n := vec.Norm(v.Vector); n < 0.999 || n > 1.001 {
		t.Fatalf("norm %v", n)
	}
}

func TestJobFromEvent(t *testing.T) {
	raw := `{"event_id":"j1","kind":"job","lifecycle":"opened","title":"SRE","url":"u","published_at":"2026-12-01T00:00:00Z",
"vector":[0.6,0.8],"company":{"id":"monzo","name":"Monzo"},"location":{"country":"GB","city":" London ","raw":"London,\n UK"},"seniority":"junior","remote":"unknown",
"sponsor":false,"field":"infra","role_type":"junior","skills":["Go","Kubernetes"]}`
	j, ok, err := JobFromEvent([]byte(raw))
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	want := map[string]string{"country": "GB", "seniority": "junior", "sponsor": "false", "field": "infra", "role_type": "junior"}
	if len(j.Attrs) != len(want) || j.Company.Name != "Monzo" || len(j.Vector) != 2 || len(j.Skills) != 2 {
		t.Fatalf("%+v", j)
	}
	for k, v := range want {
		if j.Attrs[k] != v {
			t.Fatalf("attr %s=%q", k, j.Attrs[k])
		}
	}
	if j.Location == nil || j.Location.City != "London" || j.Location.Raw != "London, UK" {
		t.Fatalf("location %+v", j.Location)
	}
	if _, ok, _ := JobFromEvent([]byte(`{"event_id":"r","source":"arxiv"}`)); ok {
		t.Fatal("research event kept")
	}
	j, _, _ = JobFromEvent([]byte(`{"event_id":"j1","kind":"job","lifecycle":"closed","vector":[1,0]}`))
	if j.Vector != nil {
		t.Fatal("closed event kept its title-only vector")
	}
}

// JR-44: the window is the posting's own date; open jobs posted before it
// fold into Older; hard rules and junk titles apply unless All.
func TestSearchPostedWindowAndRules(t *testing.T) {
	ctx := context.Background()
	e := testutil.New()
	if _, err := e.Core.UploadCV(ctx, "alice", "\\begin{document}x\\end{document}"); err != nil {
		t.Fatal(err)
	}
	q := testutil.RandUnit(42)
	e.Embed.Vectors["rust"] = q
	a := newArchive(e)
	now := e.Clock.Now()
	ago := func(d int) string { return now.Add(-time.Duration(d) * 24 * time.Hour).Format(time.RFC3339) }
	for _, j := range []Job{
		{EventID: "new", Title: "Compiler Engineer", PublishedAt: ago(1), Vector: testutil.Toward(q, 0.9, 5)},
		{EventID: "tenday", Title: "Rust Engineer", PublishedAt: ago(10), Vector: testutil.Toward(q, 0.8, 6)},
		{EventID: "nodate", Title: "Go Engineer", PublishedAt: "0001-01-01T00:00:00Z", Vector: testutil.Toward(q, 0.7, 7)},
		{EventID: "senior", Title: "Staff Engineer", PublishedAt: ago(1), Vector: testutil.Toward(q, 0.95, 8), Attrs: map[string]string{"seniority": "senior"}},
		{EventID: "junk", Title: "Full-time", PublishedAt: ago(1), Vector: testutil.Toward(q, 0.85, 9)},
	} {
		if err := a.Put(ctx, j); err != nil {
			t.Fatal(err)
		}
	}
	s := &Service{Profiles: &Profiles{Store: e.Store, Blob: e.Blob, Concepts: testutil.Concepts()}, Archive: a, Embed: e.Embed, Concepts: testutil.Concepts()}
	res, err := s.Search(ctx, "alice", Query{Text: "rust", Days: 7})
	if err != nil {
		t.Fatal(err)
	}
	got := func(rs []Result) (out []string) {
		for _, r := range rs {
			out = append(out, r.EventID+":"+r.Posted)
		}
		return out
	}
	if g := got(res.Results); len(g) != 2 || g[0] != "new:recent" || g[1] != "nodate:unknown" {
		t.Fatalf("results %v", g)
	}
	if g := got(res.Older); len(g) != 1 || g[0] != "tenday:old" || res.Hidden != 2 {
		t.Fatalf("older %v hidden %d", g, res.Hidden)
	}
	all, err := s.Search(ctx, "alice", Query{Text: "rust", Days: 7, All: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(all.Results) != 4 || all.Hidden != 0 || all.Results[0].EventID != "senior" {
		t.Fatalf("all %v", got(all.Results))
	}
}

// JR-51: role_types is an allow-list; "unstated" is a value, and a search
// can override the profile's list for one query.
func TestRoleTypes(t *testing.T) {
	grad := &store.Rules{RoleTypes: []string{"graduate"}}
	for _, c := range []struct {
		title, seniority, want string
	}{
		{"Graduate Software Engineer", "", ""},
		{"Software Engineer", "", RuleRoleType},
		{"Software Engineer", "grad", ""},
		{"Software Engineering Intern", "", RuleRoleType},
		{"Junior Developer", "", RuleRoleType},
	} {
		if got := Removed(grad, Retag(c.title, map[string]string{"seniority": c.seniority})); got != c.want {
			t.Errorf("%s/%s: %q want %q", c.title, c.seniority, got, c.want)
		}
	}
	if Removed(&store.Rules{}, Retag("Software Engineer", nil)) != "" {
		t.Fatal("empty list filtered")
	}

	ctx := context.Background()
	e := testutil.New()
	if _, err := e.Core.UploadCV(ctx, "alice", "\\begin{document}x\\end{document}"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.Core.PatchProfile(ctx, "alice", core.ProfileInput{Rules: &store.Rules{RoleTypes: []string{"graduate"}}}); err != nil {
		t.Fatal(err)
	}
	q := testutil.RandUnit(42)
	e.Embed.Vectors["eng"] = q
	a := newArchive(e)
	for _, j := range []Job{
		{EventID: "grad", Title: "Graduate Engineer", Vector: testutil.Toward(q, 0.9, 5)},
		{EventID: "intern", Title: "Engineering Intern", Vector: testutil.Toward(q, 0.9, 6)},
	} {
		if err := a.Put(ctx, j); err != nil {
			t.Fatal(err)
		}
	}
	s := &Service{Profiles: &Profiles{Store: e.Store, Blob: e.Blob, Concepts: testutil.Concepts()}, Archive: a, Embed: e.Embed, Concepts: testutil.Concepts()}
	res, err := s.Search(ctx, "alice", Query{Text: "eng"})
	if err != nil || len(res.Results) != 1 || res.Results[0].EventID != "grad" || res.Hidden != 1 {
		t.Fatalf("profile list: %+v %v", res, err)
	}
	both := []string{"graduate", "internship"}
	if res, err = s.Search(ctx, "alice", Query{Text: "eng", RoleTypes: &both}); err != nil || len(res.Results) != 2 {
		t.Fatalf("override: %+v %v", res, err)
	}
	bad := []string{"senior"}
	var ce *core.Error
	if _, err := s.Search(ctx, "alice", Query{Text: "eng", RoleTypes: &bad}); !errors.As(err, &ce) || ce.Code != "invalid" {
		t.Fatalf("bad role type: %v", err)
	}
}

// JR-35 title seniority applies in search as in the fill: a stored tag of
// "junior" on a "Senior ..." title (archived before JR-35) is removed by
// seniority_max mid.
func TestJudgeRetagsTitleSeniority(t *testing.T) {
	q := testutil.RandUnit(11)
	rules := &store.Rules{SeniorityMax: "mid"}
	j := Job{EventID: "s", Title: "Senior Machine Learning Engineer", Vector: q, Attrs: map[string]string{"seniority": "junior", "field": "ml"}}
	if r := Judge(j, q, 0.5, rules); r.Outcome != OutcomeRemoved || r.Rule != RuleSeniority {
		t.Fatalf("senior title kept: %+v", r)
	}
	j.Title = "Machine Learning Engineer"
	if r := Judge(j, q, 0.5, rules); r.Outcome != OutcomeAbove {
		t.Fatalf("junior kept out: %+v", r)
	}
}

// The embedder's stamp gives every archived job its first pipeline hop, so
// the Live dock shows a real time for jobs never delivered; a missing or
// backwards stamp gives none.
func TestJobFromEventKeepsTheEmbedHop(t *testing.T) {
	ev := func(trace string) Job {
		t.Helper()
		j, ok, err := JobFromEvent([]byte(`{"event_id":"j1","kind":"job","lifecycle":"opened","title":"SRE","vector":[1,0],"trace":` + trace + `}`))
		if err != nil || !ok {
			t.Fatal(ok, err)
		}
		return j
	}
	if j := ev(`{"published_at":"2026-12-04T01:00:00.100Z","embedded_at":"2026-12-04T01:00:00.457Z"}`); j.EmbedMs == nil || *j.EmbedMs != 357 {
		t.Fatalf("embed hop %v", j.EmbedMs)
	}
	for _, tr := range []string{`{}`, `{"published_at":"2026-12-04T01:00:00Z"}`, `{"published_at":"2026-12-04T01:00:01Z","embedded_at":"2026-12-04T01:00:00Z"}`} {
		if j := ev(tr); j.EmbedMs != nil {
			t.Fatalf("%s: embed hop %d, want none", tr, *j.EmbedMs)
		}
	}
}

// Stated pay keeps its layer and source; an estimate shows on the Result
// marked estimated, never as stated pay to the verdict or the salary sort.
func TestPayLayersReachTheResult(t *testing.T) {
	ev := func(pay string) Job {
		t.Helper()
		j, ok, err := JobFromEvent([]byte(`{"event_id":"j1","kind":"job","lifecycle":"opened","title":"SRE","vector":[1,0],` + pay + `}`))
		if err != nil || !ok {
			t.Fatal(ok, err)
		}
		return j
	}
	j := ev(`"salary":{"min":50000,"max":60000,"currency":"GBP","period":"year","layer":"stated_structured","source":"lever.salaryRange"}`)
	if r := judge(j, []float64{1, 0}, 0, verdict.WithGate(nil, nil)); r.Pay == nil || r.Pay.Layer != "stated_structured" || r.Pay.Source != "lever.salaryRange" || !r.Verdict.PayStated {
		t.Fatalf("stated pay %+v", r.Pay)
	}
	j = ev(`"salary":null,"pay_estimate":{"min":40000,"max":48000,"currency":"GBP","layer":"estimated","source":"knn","n":12,"confidence":"medium"}`)
	if j.Pay != nil {
		t.Fatalf("estimate read as stated: %+v", j.Pay)
	}
	r := judge(j, []float64{1, 0}, 0, verdict.WithGate(nil, nil))
	if r.Pay == nil || r.Pay.Layer != "estimated" || r.Pay.N != 12 || r.Pay.Source != "knn" || r.Verdict.PayStated {
		t.Fatalf("estimate on result %+v, pay stated %v", r.Pay, r.Verdict.PayStated)
	}
	if yearly(r.Pay) != -1 {
		t.Fatal("salary sort read an estimate")
	}
}
