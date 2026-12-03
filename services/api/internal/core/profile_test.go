package core_test

import (
	"context"
	"errors"
	"math"
	"reflect"
	"testing"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/core"
	"github.com/esharif20/wavelength/services/api/internal/index"
	"github.com/esharif20/wavelength/services/api/internal/store"
	"github.com/esharif20/wavelength/services/api/internal/tailor"
	"github.com/esharif20/wavelength/services/api/internal/testutil"
	"github.com/esharif20/wavelength/services/api/internal/vec"
)

const cvTex = `\documentclass{article}\begin{document}\resumeItem{x}\end{document}`

// cvVector gives both default bullets the same vector, so the CV vector
// (their normalised mean) is exactly it.
func cvVector(e *testutil.Env) []float64 {
	c := testutil.RandUnit(11)
	for _, b := range testutil.CVBullets {
		e.Embed.Vectors[b.Text] = c
	}
	return c
}

func TestCVVectorIsMeanOfBulletVectors(t *testing.T) {
	e := testutil.New()
	// Two orthogonal bullets: their normalised mean sits at 45 degrees to
	// each, so the profile row (stretch 0, no weights) has dot 1/√2 with both.
	b0 := testutil.RandUnit(21)
	b1 := testutil.Toward(b0, 0, 22)
	e.Embed.Vectors[testutil.CVBullets[0].Text] = b0
	e.Embed.Vectors[testutil.CVBullets[1].Text] = b1
	p, err := e.Core.UploadCV(ctx, "alice", cvTex)
	if err != nil {
		t.Fatal(err)
	}
	row, _ := indexRow(t, e, p.SubID)
	if math.Abs(vec.Dot(row.Vec, b0)-math.Sqrt2/2) > 1e-6 || math.Abs(vec.Dot(row.Vec, b1)-math.Sqrt2/2) > 1e-6 {
		t.Fatalf("row·b0=%v row·b1=%v, want 1/√2", vec.Dot(row.Vec, b0), vec.Dot(row.Vec, b1))
	}
	raw, _, err := e.Blob.Get(ctx, "private/alice/bullets.f32")
	if err != nil {
		t.Fatal(err)
	}
	if rows, _ := vec.DecodeF32(raw, vec.Dim); len(rows) != 2 || math.Abs(vec.Dot(rows[1], b1)-1) > 1e-6 {
		t.Fatalf("bullet vectors not stored in bullet order")
	}
}

// indexRow reads the profile subscription's row (vector + rules) back out of
// the index, as the matchers would.
func indexRow(t *testing.T, e *testutil.Env, subID string) (index.Entry, bool) {
	t.Helper()
	w := &index.Writer{Blob: e.Blob}
	m, _, err := w.ReadMeta(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range m.ShardFiles {
		rows, err := index.ReadShard(ctx, e.Blob, f)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range rows {
			if r.SubID == subID {
				return r, true
			}
		}
	}
	return index.Entry{}, false
}

func codeOf(err error) string {
	var ce *core.Error
	if errors.As(err, &ce) {
		return ce.Code
	}
	return ""
}

func TestUploadCVCreatesProfileSubscriptionWithRules(t *testing.T) {
	e := testutil.New()
	c := cvVector(e)
	p, err := e.Core.UploadCV(ctx, "alice", cvTex)
	if err != nil {
		t.Fatal(err)
	}
	if p.DailyCap != 8 || p.Threshold != 0.69 || p.Seniority != "grad" || len(p.Bullets) != 2 || p.RadarID != "tech" {
		t.Fatalf("profile %+v", p)
	}
	want := store.Rules{Country: "GB", SeniorityMax: "junior", VisaNeeded: false, RemoteOK: true,
		Fields: []string{"software", "data", "ml", "security", "infra"}}
	if p.Rules == nil || !reflect.DeepEqual(*p.Rules, want) {
		t.Fatalf("rules %+v, want %+v", p.Rules, want)
	}
	sub, err := e.Store.GetSubscription(ctx, p.SubID)
	if err != nil || sub.Kind != "profile" || sub.OwnerUID != "alice" || !reflect.DeepEqual(*sub.Rules, want) {
		t.Fatalf("sub %+v err %v", sub, err)
	}
	row, ok := indexRow(t, e, p.SubID)
	if !ok || row.Rules == nil || !reflect.DeepEqual(*row.Rules, want) || row.Radar != "job" {
		t.Fatalf("index row %+v", row)
	}
	// Stretch 0 and no Concept weights: the steered vector is the CV vector.
	if d := vec.Dot(row.Vec, c); math.Abs(d-1) > 1e-6 {
		t.Fatalf("row·cv = %v, want 1", d)
	}
	if tex, _, err := e.Blob.Get(ctx, "private/alice/cv.tex"); err != nil || string(tex) != cvTex {
		t.Fatalf("cv.tex %q %v", tex, err)
	}
}

func TestUploadCVRejectsEmptyAndBulletless(t *testing.T) {
	e := testutil.New()
	if _, err := e.Core.UploadCV(ctx, "alice", "  "); codeOf(err) != "invalid" {
		t.Fatalf("empty: %v", err)
	}
	e.Parser.Default = tailor.Parsed{}
	if _, err := e.Core.UploadCV(ctx, "alice", cvTex); codeOf(err) != "invalid" {
		t.Fatalf("no bullets: %v", err)
	}
	e.Parser.Err = tailor.ErrInvalid
	if _, err := e.Core.UploadCV(ctx, "alice", cvTex); codeOf(err) != "invalid" {
		t.Fatalf("parse error: %v", err)
	}
}

func TestStretchMixesCVAndTargetRole(t *testing.T) {
	e := testutil.New()
	c := cvVector(e)
	// A target role orthogonal to the CV: at stretch 0.5 the base sits at
	// 45 degrees to both, so base·cv = base·target = 1/√2.
	tg := testutil.Toward(c, 0, 12)
	e.Embed.Vectors["ML infrastructure engineer"] = tg
	p, err := e.Core.UploadCV(ctx, "alice", cvTex)
	if err != nil {
		t.Fatal(err)
	}
	p, v, err := e.Core.PatchProfile(ctx, "alice", core.ProfileInput{TargetRole: ptr("ML infrastructure engineer"), Stretch: ptr(0.5)})
	if err != nil {
		t.Fatal(err)
	}
	row, _ := indexRow(t, e, p.SubID)
	if v <= 2 || math.Abs(vec.Dot(row.Vec, c)-math.Sqrt2/2) > 1e-6 || math.Abs(vec.Dot(row.Vec, tg)-math.Sqrt2/2) > 1e-6 {
		t.Fatalf("v=%d cv=%v target=%v", v, vec.Dot(row.Vec, c), vec.Dot(row.Vec, tg))
	}
	// Stretch 1 is the target role alone.
	if _, _, err := e.Core.PatchProfile(ctx, "alice", core.ProfileInput{Stretch: ptr(1.0)}); err != nil {
		t.Fatal(err)
	}
	row, _ = indexRow(t, e, p.SubID)
	if math.Abs(vec.Dot(row.Vec, tg)-1) > 1e-6 {
		t.Fatalf("stretch 1: row·target = %v", vec.Dot(row.Vec, tg))
	}
	// Clearing the target role falls back to the CV whatever the stretch.
	if _, _, err := e.Core.PatchProfile(ctx, "alice", core.ProfileInput{TargetRole: ptr("")}); err != nil {
		t.Fatal(err)
	}
	row, _ = indexRow(t, e, p.SubID)
	if math.Abs(vec.Dot(row.Vec, c)-1) > 1e-6 {
		t.Fatalf("no target: row·cv = %v", vec.Dot(row.Vec, c))
	}
}

func TestPatchProfileValidatesAndKeepsDialsOnReupload(t *testing.T) {
	e := testutil.New()
	if _, _, err := e.Core.PatchProfile(ctx, "alice", core.ProfileInput{Stretch: ptr(0.2)}); codeOf(err) != "not_found" {
		t.Fatalf("no profile: %v", err)
	}
	if _, err := e.Core.UploadCV(ctx, "alice", cvTex); err != nil {
		t.Fatal(err)
	}
	for _, in := range []core.ProfileInput{
		{Stretch: ptr(1.5)}, {Stretch: ptr(math.NaN())}, {DailyCap: ptr(0)}, {Threshold: ptr(2.0)},
		{Weights: map[string]float64{"startup": 9}}, {Rules: &store.Rules{SeniorityMax: "boss"}}, {Rules: &store.Rules{Country: "Britain"}},
		{Rules: &store.Rules{Fields: []string{"software", "sales"}}},
	} {
		if _, _, err := e.Core.PatchProfile(ctx, "alice", in); codeOf(err) != "invalid" {
			t.Fatalf("%+v: %v", in, err)
		}
	}
	rules := store.Rules{Country: "IE", SeniorityMax: "mid", VisaNeeded: true, RemoteOK: false, Fields: []string{"ml", "infra"}}
	p, _, err := e.Core.PatchProfile(ctx, "alice", core.ProfileInput{DailyCap: ptr(5), Threshold: ptr(0.5),
		Weights: map[string]float64{"startup": 0.3}, Rules: &rules})
	if err != nil {
		t.Fatal(err)
	}
	if row, _ := indexRow(t, e, p.SubID); row.Threshold != 0.5 || !reflect.DeepEqual(*row.Rules, rules) {
		t.Fatalf("row %+v", row)
	}
	p2, err := e.Core.UploadCV(ctx, "alice", cvTex+"%v2")
	if err != nil {
		t.Fatal(err)
	}
	if p2.SubID != p.SubID || p2.DailyCap != 5 || p2.Threshold != 0.5 || p2.Weights["startup"] != 0.3 || p2.RemoteOK ||
		!reflect.DeepEqual(p2.Rules.Fields, []string{"ml", "infra"}) {
		t.Fatalf("re-upload lost dials: %+v", p2)
	}
}

func TestDeleteProfileCascadesEverything(t *testing.T) {
	e := testutil.New()
	c := cvVector(e)
	p, err := e.Core.UploadCV(ctx, "alice", cvTex)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.Core.PatchProfile(ctx, "alice", core.ProfileInput{TargetRole: ptr("SRE"), Stretch: ptr(0.3)}); err != nil {
		t.Fatal(err)
	}
	// Another user's data must survive.
	if _, err := e.Core.UploadCV(ctx, "bob", cvTex); err != nil {
		t.Fatal(err)
	}
	research := create(t, e, "alice", "sparse attention kernels", nil)
	m := e.Matches("job1", testutil.Toward(c, 0.95, 3), e.Clock.Now(), nil)
	m.Event.JobInfo = core.JobInfo{Kind: "job", Lifecycle: "opened"}
	if err := e.Core.HandleMatches(ctx, m); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Store.GetDelivery(ctx, store.DeliveryID(p.SubID, "job1")); err != nil {
		t.Fatalf("setup delivery: %v", err)
	}
	_ = e.Store.PutApplication(ctx, store.Application{ID: store.UserDocID("alice", "job1"), UID: "alice", EventID: "job1", State: "shortlist"})
	_ = e.Store.CreateTailoring(ctx, store.Tailoring{ID: store.UserDocID("alice", "job1"), UID: "alice", EventID: "job1", Status: "ready"})
	_ = e.Blob.Put(ctx, "private/alice/tailored/job1.pdf", []byte("%PDF"))

	if err := e.Core.DeleteProfile(ctx, "alice"); err != nil {
		t.Fatal(err)
	}
	got := e.Store.Counts("alice")
	// Watched searches go too (QA B6): they hold the owner's query and uid.
	if got["profiles"]+got["applications"]+got["tailorings"]+got["subscriptions"] != 0 {
		t.Fatalf("left after delete: %v", got)
	}
	if _, err := e.Store.GetDelivery(ctx, store.DeliveryID(p.SubID, "job1")); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("profile delivery survived: %v", err)
	}
	if keys := append(e.Blob.Keys("private/alice/"), e.Blob.Keys("subs/"+p.SubID+"/")...); len(keys) != 0 {
		t.Fatalf("blobs left: %v", keys)
	}
	if _, ok := indexRow(t, e, p.SubID); ok {
		t.Fatal("index row survived")
	}
	if _, ok := indexRow(t, e, research.ID); ok {
		t.Fatal("watched search's index row survived")
	}
	if c := e.Store.Counts("bob"); c["profiles"] != 1 || c["subscriptions"] != 1 || len(e.Blob.Keys("private/bob/")) == 0 {
		t.Fatalf("bob's data touched: %v", c)
	}
	if _, err := e.Core.GetProfile(ctx, "alice"); codeOf(err) != "not_found" {
		t.Fatalf("get after delete: %v", err)
	}
	// Retrying a finished DELETE is a no-op, not an error.
	if err := e.Core.DeleteProfile(ctx, "alice"); err != nil {
		t.Fatal(err)
	}
}

func TestDeleteProfileRetriesAfterPartialFailure(t *testing.T) {
	e := testutil.New()
	p, err := e.Core.UploadCV(ctx, "alice", cvTex)
	if err != nil {
		t.Fatal(err)
	}
	e.Blob.FailDelete = errors.New("gcs down")
	if err := e.Core.DeleteProfile(ctx, "alice"); err == nil {
		t.Fatal("want error")
	}
	if _, err := e.Store.GetProfile(ctx, "alice"); err != nil {
		t.Fatal("profile doc must outlive a failed cascade so the retry finds it")
	}
	if err := e.Core.DeleteProfile(ctx, "alice"); err != nil {
		t.Fatal(err)
	}
	if c := e.Store.Counts("alice"); len(c) != 0 || len(e.Blob.Keys("private/alice/")) != 0 || len(e.Blob.Keys("subs/"+p.SubID)) != 0 {
		t.Fatalf("left: %v %v", c, e.Blob.Keys("private/alice/"))
	}
}

func TestExpireProfilesDeletesOnlyIdleOnes(t *testing.T) {
	e := testutil.New()
	if _, err := e.Core.UploadCV(ctx, "old", cvTex); err != nil {
		t.Fatal(err)
	}
	e.Clock.Add(80 * 24 * time.Hour)
	if _, err := e.Core.UploadCV(ctx, "recent", cvTex); err != nil {
		t.Fatal(err)
	}
	e.Clock.Add(11 * 24 * time.Hour) // old: 91 days idle, recent: 11
	n, err := e.Core.ExpireProfiles(ctx)
	if err != nil || n != 1 {
		t.Fatalf("n=%d err=%v", n, err)
	}
	if c := e.Store.Counts("old"); len(c) != 0 || len(e.Blob.Keys("private/old/")) != 0 {
		t.Fatalf("old left: %v", c)
	}
	if _, err := e.Core.GetProfile(ctx, "recent"); err != nil {
		t.Fatal(err)
	}
}

func TestGetProfileRecordsActivity(t *testing.T) {
	e := testutil.New()
	if _, err := e.Core.UploadCV(ctx, "alice", cvTex); err != nil {
		t.Fatal(err)
	}
	e.Clock.Add(89 * 24 * time.Hour)
	if _, err := e.Core.GetProfile(ctx, "alice"); err != nil {
		t.Fatal(err)
	}
	e.Clock.Add(2 * 24 * time.Hour)
	if n, _ := e.Core.ExpireProfiles(ctx); n != 0 {
		t.Fatalf("a visit 2 days ago must keep the profile, expired %d", n)
	}
}

// QA B6: "delete my data" also removes searches the owner watches, not only
// the profile subscription: they hold the owner's query text and uid.
func TestDeleteProfileRemovesWatchedSearches(t *testing.T) {
	e := testutil.New()
	if _, err := e.Core.UploadCV(ctx, "alice", "\\documentclass{article}"); err != nil {
		t.Fatal(err)
	}
	search := create(t, e, "alice", "rust platform roles in london", nil)
	other := create(t, e, "bob", "go backend roles", nil)
	if err := e.Core.DeleteProfile(ctx, "alice"); err != nil {
		t.Fatal(err)
	}
	if subs, _ := e.Store.ListSubscriptions(ctx, "alice"); len(subs) != 0 {
		t.Fatalf("left %+v", subs)
	}
	if _, err := e.Store.GetSubscription(ctx, search.ID); err == nil {
		t.Fatal("watched search survived")
	}
	if _, err := e.Store.GetSubscription(ctx, other.ID); err != nil {
		t.Fatalf("bob's search went too: %v", err)
	}
}

// JR-41: with no target role, a stretch moves nothing, even when a vector
// from an earlier role is still stored.
func TestEmptyTargetRoleContributesNothing(t *testing.T) {
	e := testutil.New()
	p, err := e.Core.UploadCV(ctx, "u1", "\\begin{document}x\\end{document}")
	if err != nil {
		t.Fatal(err)
	}
	st := 0.4
	if _, _, err := e.Core.PatchProfile(ctx, "u1", core.ProfileInput{Stretch: &st}); err != nil {
		t.Fatal(err)
	}
	before, _, _ := e.Blob.Get(ctx, "subs/"+p.SubID+"/base.f32")
	if err := e.Blob.Put(ctx, "private/u1/target.f32", vec.EncodeF32(testutil.RandUnit(99))); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Core.UploadCV(ctx, "u1", "\\begin{document}x\\end{document}"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.Core.PatchProfile(ctx, "u1", core.ProfileInput{Stretch: &st}); err != nil {
		t.Fatal(err)
	}
	after, _, _ := e.Blob.Get(ctx, "subs/"+p.SubID+"/base.f32")
	if len(before) == 0 || string(before) != string(after) {
		t.Fatal("a stale target vector moved the profile")
	}
}

// JR-43: an upload fills an empty target_role from the CV, and never
// replaces one the owner set.
func TestUploadCVFillsEmptyTargetRole(t *testing.T) {
	e := testutil.New()
	role := "Graduate Software Engineer"
	e.Parser.Default.TargetRole = &role
	p, err := e.Core.UploadCV(ctx, "alice", cvTex)
	if err != nil || p.TargetRole != role || p.TargetVectorURI == "" {
		t.Fatalf("%q %q %v", p.TargetRole, p.TargetVectorURI, err)
	}
	own := "Platform Engineer"
	if _, _, err := e.Core.PatchProfile(ctx, "alice", core.ProfileInput{TargetRole: &own}); err != nil {
		t.Fatal(err)
	}
	if p, err = e.Core.UploadCV(ctx, "alice", cvTex); err != nil || p.TargetRole != own {
		t.Fatalf("re-upload replaced the owner's target: %q %v", p.TargetRole, err)
	}
}

// Connections option B: delete-my-data revokes every connected Google account (gconnect.DeleteAll) before the
// profile goes; a revoke that fails fails the delete, so it is retried rather than leaving a live token.
func TestDeleteProfileRevokesGoogleConnections(t *testing.T) {
	e := testutil.New()
	if _, err := e.Core.UploadCV(ctx, "alice", cvTex); err != nil {
		t.Fatal(err)
	}
	var calls []string
	fail := errors.New("revoke failed")
	e.Core.GoogleDelete = func(_ context.Context, uid string) error { calls = append(calls, uid); return fail }
	if err := e.Core.DeleteProfile(ctx, "alice"); !errors.Is(err, fail) {
		t.Fatalf("delete with a failing revoke: %v", err)
	}
	if _, err := e.Store.GetProfile(ctx, "alice"); err != nil {
		t.Fatalf("profile went although the revoke failed: %v", err)
	}
	fail = nil
	if err := e.Core.DeleteProfile(ctx, "alice"); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 2 || calls[1] != "alice" {
		t.Fatalf("GoogleDelete calls = %v", calls)
	}
}
