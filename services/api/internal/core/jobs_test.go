package core_test

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/core"
	"github.com/esharif20/wavelength/services/api/internal/store"
	"github.com/esharif20/wavelength/services/api/internal/testutil"
)

// profileFor uploads alice's CV with both bullets on one vector c, so a job
// vector Toward(c, x) scores about x against her profile.
func profileFor(t *testing.T, e *testutil.Env) (store.Profile, []float64) {
	t.Helper()
	c := cvVector(e)
	p, err := e.Core.UploadCV(ctx, "alice", cvTex)
	if err != nil {
		t.Fatal(err)
	}
	return p, c
}

func job(seniority string, reqs ...string) core.JobInfo {
	return core.JobInfo{Kind: "job", Lifecycle: "opened", Seniority: seniority, Remote: "onsite", Requirements: reqs}
}

func deliverJob(t *testing.T, e *testutil.Env, id string, v []float64, info core.JobInfo) core.Matches {
	t.Helper()
	m := e.Matches(id, v, e.Clock.Now(), nil)
	m.Event.JobInfo = info
	if err := e.Core.HandleMatches(ctx, m); err != nil {
		t.Fatal(err)
	}
	return m
}

func ids(items []core.InboxItem) []string {
	out := []string{}
	for _, it := range items {
		out = append(out, it.EventID)
	}
	return out
}

func eq(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestInboxSplitsTopAndBelowByDailyCap(t *testing.T) {
	e := testutil.New()
	_, c := profileFor(t, e)
	if _, _, err := e.Core.PatchProfile(ctx, "alice", core.ProfileInput{DailyCap: ptr(2)}); err != nil {
		t.Fatal(err)
	}
	// Delivered in a shuffled order; the inbox orders by score.
	for i, x := range []struct {
		id    string
		score float64
	}{{"j80", 0.80}, {"j95", 0.95}, {"j72", 0.72}, {"j90", 0.90}} {
		deliverJob(t, e, x.id, testutil.Toward(c, x.score, uint64(40+i)), job("junior"))
	}
	deliverJob(t, e, "jlow", testutil.Toward(c, 0.66, 50), job("junior"))    // under 0.69
	deliverJob(t, e, "jsenior", testutil.Toward(c, 0.93, 51), job("senior")) // over seniority_max junior
	in, err := e.Core.Inbox(ctx, "alice", "")
	if err != nil {
		t.Fatal(err)
	}
	if !eq(ids(in.Top), []string{"j95", "j90"}) || in.Below.Count != 2 || !eq(ids(in.Below.Items), []string{"j80", "j72"}) {
		t.Fatalf("top %v below %d %v", ids(in.Top), in.Below.Count, ids(in.Below.Items))
	}
	if in.Top[0].State != "new" || in.Top[0].Kind != "job" {
		t.Fatalf("item %+v", in.Top[0])
	}
}

func TestInboxWindow(t *testing.T) {
	e := testutil.New()
	_, c := profileFor(t, e)
	deliverJob(t, e, "old", testutil.Toward(c, 0.9, 60), job("grad"))
	e.Clock.Add(48 * time.Hour)
	deliverJob(t, e, "new", testutil.Toward(c, 0.9, 61), job("grad"))
	for within, want := range map[string][]string{"24h": {"new"}, "3d": {"new", "old"}, "7d": {"new", "old"}} {
		in, err := e.Core.Inbox(ctx, "alice", within)
		got := append(ids(in.Top), ids(in.Below.Items)...)
		if err != nil || len(got) != len(want) {
			t.Fatalf("%s: %v %v", within, got, err)
		}
	}
	if _, err := e.Core.Inbox(ctx, "alice", "1y"); codeOf(err) != "invalid" {
		t.Fatalf("bad window: %v", err)
	}
}

func TestSkipReasonsStoredAndSkippedLeaveTheInbox(t *testing.T) {
	e := testutil.New()
	_, c := profileFor(t, e)
	deliverJob(t, e, "j1", testutil.Toward(c, 0.9, 70), job("junior"))
	deliverJob(t, e, "j2", testutil.Toward(c, 0.8, 71), job("junior"))
	for _, bad := range []struct {
		state  string
		reason *string
	}{{"skipped", ptr("boring")}, {"shortlist", ptr("other")}, {"maybe", nil}, {"skipped", nil}} { // QA C6: a skip needs its reason
		if _, err := e.Core.SetApplication(ctx, "alice", "j1", bad.state, bad.reason); codeOf(err) != "invalid" {
			t.Fatalf("%+v: %v", bad, err)
		}
	}
	a, err := e.Core.SetApplication(ctx, "alice", "j1", "skipped", ptr("too_senior"))
	if err != nil {
		t.Fatal(err)
	}
	got, _ := e.Store.GetApplication(ctx, a.ID)
	if got.State != "skipped" || got.SkipReason == nil || *got.SkipReason != "too_senior" || got.Event.Title != "Event j1" {
		t.Fatalf("stored %+v", got)
	}
	in, _ := e.Core.Inbox(ctx, "alice", "24h")
	if !eq(ids(in.Top), []string{"j2"}) {
		t.Fatalf("inbox after skip: %v", ids(in.Top))
	}
	if _, err := e.Core.SetApplication(ctx, "alice", "never-delivered", "shortlist", nil); codeOf(err) != "not_found" {
		t.Fatalf("unknown job: %v", err)
	}
	if _, err := e.Core.SetApplication(ctx, "bob", "j1", "shortlist", nil); codeOf(err) != "not_found" {
		t.Fatalf("bob has no profile: %v", err)
	}
}

func TestShortlistPublishesTailorRequestOnce(t *testing.T) {
	e := testutil.New()
	_, c := profileFor(t, e)
	deliverJob(t, e, "j1", testutil.Toward(c, 0.9, 80), job("junior"))
	for _, st := range []string{"shortlist", "shortlist", "applied", "shortlist"} {
		if _, err := e.Core.SetApplication(ctx, "alice", "j1", st, nil); err != nil {
			t.Fatal(err)
		}
	}
	if len(e.TailorReq.Msgs) != 1 {
		t.Fatalf("%d tailor requests, want 1", len(e.TailorReq.Msgs))
	}
	var msg map[string]string
	_ = json.Unmarshal(e.TailorReq.Msgs[0], &msg)
	if msg["uid"] != "alice" || msg["event_id"] != "j1" || len(msg) != 2 {
		t.Fatalf("message %v", msg)
	}
	a, _ := e.Store.GetApplication(ctx, store.UserDocID("alice", "j1"))
	if a.ShortlistedAt == nil || a.AppliedAt == nil || a.State != "shortlist" {
		t.Fatalf("application %+v", a)
	}
}

func TestRequirementFitPicksBestBulletPerRequirement(t *testing.T) {
	e := testutil.New()
	b0 := testutil.RandUnit(90)
	b1 := testutil.Toward(b0, 0, 91)
	e.Embed.Vectors[testutil.CVBullets[0].Text] = b0
	e.Embed.Vectors[testutil.CVBullets[1].Text] = b1
	p, err := e.Core.UploadCV(ctx, "alice", cvTex)
	if err != nil {
		t.Fatal(err)
	}
	e.Embed.Vectors["3+ years of PyTorch"] = testutil.Toward(b1, 0.8, 92)
	e.Embed.Vectors["Go services in production"] = testutil.Toward(b0, 0.7, 93)
	research := create(t, e, "alice", "anything", nil) // a research sub matched by the same job
	m := e.Matches("j1", testutil.Toward(testutil.RandUnit(11), 0.5, 94), e.Clock.Now(), nil)
	m.Matches = []core.Match{{SubID: p.SubID, Score: 0.9, Threshold: 0.69}, {SubID: research.ID, Score: 0.9, Threshold: 0.62}}
	m.Event.JobInfo = job("junior", "3+ years of PyTorch", "Go services in production", "3+ years of PyTorch", " ")
	if err := e.Core.HandleMatches(ctx, m); err != nil {
		t.Fatal(err)
	}
	d, err := e.Store.GetDelivery(ctx, store.DeliveryID(p.SubID, "j1"))
	if err != nil {
		t.Fatal(err)
	}
	f := d.RequirementFit
	if len(f) != 2 || f[0].Requirement != "3+ years of PyTorch" || f[0].BulletID != testutil.CVBullets[1].ID || math.Abs(f[0].Score-0.8) > 1e-6 ||
		f[1].BulletID != testutil.CVBullets[0].ID || math.Abs(f[1].Score-0.7) > 1e-6 {
		t.Fatalf("fit %+v", f)
	}
	// A research subscription never receives a job (radar check).
	if _, err := e.Store.GetDelivery(ctx, store.DeliveryID(research.ID, "j1")); err == nil {
		t.Fatal("job delivered to a research subscription")
	}
	calls := e.Embed.Calls
	if err := e.Core.HandleMatches(ctx, m); err != nil {
		t.Fatal(err)
	}
	if e.Embed.Calls != calls {
		t.Fatalf("redelivery embedded again: %d calls, want %d", e.Embed.Calls, calls)
	}
}

func TestClosedJobRetiresAndNeverCreates(t *testing.T) {
	e := testutil.New()
	p, c := profileFor(t, e)
	deliverJob(t, e, "j1", testutil.Toward(c, 0.9, 100), job("junior"))
	if _, err := e.Core.SetApplication(ctx, "alice", "j1", "shortlist", nil); err != nil {
		t.Fatal(err)
	}
	closed := func(id string) core.Matches {
		return core.Matches{EventID: id, Event: core.EventInfo{Title: "x", JobInfo: core.JobInfo{Kind: "job", Lifecycle: "closed"}}, Matches: []core.Match{}}
	}
	first := e.Clock.Now()
	if err := e.Core.HandleMatches(ctx, closed("j1")); err != nil {
		t.Fatal(err)
	}
	e.Clock.Add(time.Hour)
	if err := e.Core.HandleMatches(ctx, closed("j1")); err != nil { // redelivered
		t.Fatal(err)
	}
	d, _ := e.Store.GetDelivery(ctx, store.DeliveryID(p.SubID, "j1"))
	a, _ := e.Store.GetApplication(ctx, store.UserDocID("alice", "j1"))
	if d.ClosedAt == nil || !d.ClosedAt.Equal(first) || a.ClosedAt == nil || !a.ClosedAt.Equal(first) {
		t.Fatalf("closed_at delivery %v application %v, want %v", d.ClosedAt, a.ClosedAt, first)
	}
	if in, _ := e.Core.Inbox(ctx, "alice", "24h"); len(in.Top)+in.Below.Count != 0 {
		t.Fatalf("closed job still in inbox: %v", ids(in.Top))
	}
	if err := e.Core.HandleMatches(ctx, closed("never-seen")); err != nil {
		t.Fatal(err)
	}
	if c := e.Store.Counts("alice"); c["deliveries"] != 1 || c["applications"] != 1 {
		t.Fatalf("a closed job created documents: %v", c)
	}
}

func TestPasteJobPublishesEventAndFilesApplication(t *testing.T) {
	e := testutil.New()
	profileFor(t, e)
	in := core.PasteInput{Title: "Platform Engineer", Company: "Acme", Text: "Run our Kubernetes fleet.", URL: ptr("https://acme.example/jobs/1")}
	id, err := e.Core.PasteJob(ctx, "alice", in)
	if err != nil || len(id) != 16 {
		t.Fatalf("id %q err %v", id, err)
	}
	in.Text = "  Run our   Kubernetes fleet. " // same ad, different whitespace
	if id2, err := e.Core.PasteJob(ctx, "alice", in); err != nil || id2 != id {
		t.Fatalf("second paste %q %v", id2, err)
	}
	var ev map[string]any
	if err := json.Unmarshal(e.Events.Msgs[0], &ev); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"event_id", "source", "source_id", "url", "title", "text", "published_at", "content_hash", "trace"} {
		if _, ok := ev[k]; !ok {
			t.Errorf("event lacks required %q", k)
		}
	}
	if ev["kind"] != "job" || ev["source"] != "paste" || ev["lifecycle"] != "opened" || ev["event_id"] != id {
		t.Fatalf("event %v", ev)
	}
	apps, _ := e.Core.ListApplications(ctx, "alice")
	if len(apps) != 1 || apps[0].State != "new" || apps[0].Event.Company != "Acme" {
		t.Fatalf("applications %+v", apps)
	}
	if _, err := e.Core.SetApplication(ctx, "alice", id, "shortlist", nil); err != nil {
		t.Fatalf("shortlisting a pasted job: %v", err)
	}
	// Review JR-27 #1: CR/LF inside a pasted URL is removed on the way in.
	id3, err := e.Core.PasteJob(ctx, "alice", core.PasteInput{Title: "SRE", Company: "Acme", Text: "On call.",
		URL: ptr("https://acme.example/j/2\r\nATTACH:https://evil.example")})
	if err != nil {
		t.Fatal(err)
	}
	a3, _ := e.Store.GetApplication(ctx, store.UserDocID("alice", id3))
	if strings.ContainsAny(a3.Event.ApplyURL+a3.Event.URL, "\r\n") || !strings.HasPrefix(a3.Event.ApplyURL, "https://acme.example/j/2") {
		t.Fatalf("pasted url %q", a3.Event.ApplyURL)
	}
	if strings.ContainsAny(string(e.Events.Msgs[len(e.Events.Msgs)-1]), "\r") {
		t.Fatal("CR in the published event")
	}
	for _, bad := range []core.PasteInput{{Title: "", Company: "a", Text: "b"}, {Title: "a", Company: "b", Text: "c", URL: ptr("javascript:alert(1)")}} {
		if _, err := e.Core.PasteJob(ctx, "alice", bad); codeOf(err) != "invalid" {
			t.Fatalf("%+v: %v", bad, err)
		}
	}
}

func TestCVReturnsStoredSource(t *testing.T) {
	e := testutil.New()
	if _, err := e.Core.CV(ctx, "alice"); codeOf(err) != "not_found" {
		t.Fatalf("no cv: %v", err)
	}
	profileFor(t, e)
	if tex, err := e.Core.CV(ctx, "alice"); err != nil || tex != cvTex {
		t.Fatalf("%q %v", tex, err)
	}
}

// QA C2: a pasted ad gets requirements and skills as an ingested one does,
// so Market and Fit have something to work with before tailoring.
func TestPasteJobExtractsRequirementsAndSkills(t *testing.T) {
	e := testutil.New()
	profileFor(t, e)
	text := "We run payments infrastructure.\n\nWhat you'll do:\n- Run our Kubernetes fleet\n\n" +
		"Requirements:\n- 3+ years of Go in production\n• Terraform and PostgreSQL\n\nBenefits:\n- Free lunch\n- Go-to-market stipend"
	id, err := e.Core.PasteJob(ctx, "alice", core.PasteInput{Title: "Platform Engineer", Company: "Acme", Text: text})
	if err != nil {
		t.Fatal(err)
	}
	var ev struct{ Requirements, Responsibilities, Skills []string }
	if err := json.Unmarshal(e.Events.Msgs[len(e.Events.Msgs)-1], &ev); err != nil {
		t.Fatal(err)
	}
	if !eq(ev.Requirements, []string{"3+ years of Go in production", "Terraform and PostgreSQL"}) ||
		!eq(ev.Responsibilities, []string{"Run our Kubernetes fleet"}) {
		t.Fatalf("sections %+v", ev)
	}
	// Skills come from the requirements, as ingest does: not "Go-to-market".
	if !eq(ev.Skills, []string{"Go", "PostgreSQL", "Terraform"}) {
		t.Fatalf("skills %v", ev.Skills)
	}
	b, _, err := e.Blob.Get(ctx, "archive/jobs/"+id+".json")
	if err != nil || !strings.Contains(string(b), "3+ years of Go in production") {
		t.Fatalf("archived job text lacks requirements: %s %v", b, err)
	}
}

// JR-44: the window filters on the posting's own date; open jobs posted
// before it fold into Older; an unknown or absurd date is kept but ranked
// after dated postings.
func TestInboxWindowUsesPostedDate(t *testing.T) {
	e := testutil.New()
	_, c := profileFor(t, e)
	now := e.Clock.Now()
	at := func(id string, published string, score float64, seed uint64) {
		m := e.Matches(id, testutil.Toward(c, score, seed), now, nil)
		m.Event.PublishedAt = published
		m.Event.JobInfo = job("grad")
		if err := e.Core.HandleMatches(ctx, m); err != nil {
			t.Fatal(err)
		}
	}
	at("fresh", now.Add(-2*24*time.Hour).Format(time.RFC3339), 0.80, 70)
	at("tenday", now.Add(-10*24*time.Hour).Format(time.RFC3339), 0.85, 71)
	at("zero", "0001-01-01T00:00:00Z", 0.95, 72)
	at("blank", "", 0.90, 73)
	in, err := e.Core.Inbox(ctx, "alice", "7d")
	if err != nil {
		t.Fatal(err)
	}
	got := append(ids(in.Top), ids(in.Below.Items)...)
	if !eq(got, []string{"fresh", "zero", "blank"}) || in.Older.Count != 1 || !eq(ids(in.Older.Items), []string{"tenday"}) {
		t.Fatalf("7d: %v older %v", got, ids(in.Older.Items))
	}
	in, err = e.Core.Inbox(ctx, "alice", "")
	if err != nil {
		t.Fatal(err)
	}
	got = append(ids(in.Top), ids(in.Below.Items)...)
	if !eq(got, []string{"tenday", "fresh", "zero", "blank"}) || in.Older.Count != 0 {
		t.Fatalf("default 30d: %v older %v", got, ids(in.Older.Items))
	}
}

func TestInboxRoleTypes(t *testing.T) {
	e := testutil.New()
	_, c := profileFor(t, e)
	deliverJob(t, e, "jgrad", testutil.Toward(c, 0.9, 80), job("grad"))
	deliverJob(t, e, "jjunior", testutil.Toward(c, 0.9, 81), job("junior"))
	if _, _, err := e.Core.PatchProfile(ctx, "alice", core.ProfileInput{Rules: &store.Rules{SeniorityMax: "junior", RoleTypes: []string{"graduate"}}}); err != nil {
		t.Fatal(err)
	}
	in, err := e.Core.Inbox(ctx, "alice", "")
	if got := append(ids(in.Top), ids(in.Below.Items)...); err != nil || !eq(got, []string{"jgrad"}) {
		t.Fatalf("%v %v", got, err)
	}
	if _, _, err := e.Core.PatchProfile(ctx, "alice", core.ProfileInput{Rules: &store.Rules{RoleTypes: []string{"senior"}}}); codeOf(err) != "invalid" {
		t.Fatalf("bad role type: %v", err)
	}
}

// Lane mail (2026-12-03): the requirements list repeated itself. Before
// fitting, requirements are deduped (normalised text, then near-identical
// meaning, keeping the most specific), items over 200 characters are split
// into sentences or trimmed, and at most 12 are kept, the most specific,
// in the posting's order.
func TestRequirementFitDedupesSplitsAndCaps(t *testing.T) {
	e := testutil.New()
	p, err := e.Core.UploadCV(ctx, "alice", cvTex)
	if err != nil {
		t.Fatal(err)
	}
	py := testutil.RandUnit(300)
	e.Embed.Vectors["Python"] = py
	e.Embed.Vectors["Strong Python skills for production data pipelines"] = testutil.Toward(py, 0.97, 301)
	long := "Experience designing distributed systems that serve millions of requests a day with strict latency budgets. " +
		"Comfortable owning on-call for those systems and writing the postmortems that follow an incident, with clear actions"
	trimmed := strings.Repeat("kubernetes operators and schedulers ", 8)
	reqs := []string{"Python", "  python. ", "Strong Python skills for production data pipelines", long, trimmed}
	for i := range 14 {
		reqs = append(reqs, fmt.Sprintf("distinct requirement number %d about topic %d", i, i))
	}
	m := e.Matches("j1", testutil.RandUnit(302), e.Clock.Now(), nil)
	m.Matches = []core.Match{{SubID: p.SubID, Score: 0.9, Threshold: 0.69}}
	m.Event.JobInfo = job("junior", reqs...)
	if err := e.Core.HandleMatches(ctx, m); err != nil {
		t.Fatal(err)
	}
	d, err := e.Store.GetDelivery(ctx, store.DeliveryID(p.SubID, "j1"))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range d.RequirementFit {
		got = append(got, f.Requirement)
		if n := len([]rune(f.Requirement)); n > 200 {
			t.Errorf("%d chars: %q", n, f.Requirement)
		}
	}
	if len(got) != 12 {
		t.Fatalf("%d kept: %q", len(got), got)
	}
	if got[0] != "Strong Python skills for production data pipelines" || slices.Contains(got, "Python") {
		t.Fatalf("near-duplicates not merged to the most specific: %q", got[:3])
	}
	if !slices.Contains(got, "Experience designing distributed systems that serve millions of requests a day with strict latency budgets.") {
		t.Fatalf("long item not split into sentences: %q", got)
	}
	if !slices.ContainsFunc(got, func(s string) bool {
		return strings.HasPrefix(s, "kubernetes operators") && strings.HasSuffix(s, "…")
	}) {
		t.Fatalf("an unsplittable long item is not trimmed: %q", got)
	}
}
