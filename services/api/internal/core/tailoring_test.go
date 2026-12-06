package core_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/esharif20/wavelength/services/api/internal/core"
	"github.com/esharif20/wavelength/services/api/internal/store"
	"github.com/esharif20/wavelength/services/api/internal/tailor"
	"github.com/esharif20/wavelength/services/api/internal/testutil"
)

func code(err error) string {
	var ce *core.Error
	if errors.As(err, &ce) {
		return ce.Code
	}
	return ""
}

func readyTailoring(t *testing.T, e *testutil.Env, status string) {
	t.Helper()
	err := e.Store.CreateTailoring(ctx, store.Tailoring{ID: store.UserDocID("alice", "ev1"), UID: "alice", EventID: "ev1",
		Status: status, Bullets: []store.TailoredBullet{{BulletID: "b1", Original: "x"}}})
	if err != nil {
		t.Fatal(err)
	}
}

type jobArchive struct {
	EventID      string   `json:"event_id"`
	Title        string   `json:"title"`
	Company      string   `json:"company"`
	Text         string   `json:"text"`
	Requirements []string `json:"requirements"`
}

func TestJobMatchesWriteTextArchive(t *testing.T) {
	e := testutil.New()
	info := job("grad", "Go", "SQL")
	info.Company = &struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}{"acme", "Acme"}
	m := e.Matches("job1", testutil.RandUnit(7), e.Clock.Now(), nil)
	m.Event.JobInfo, m.Event.Text = info, "Build things"
	if err := e.Core.HandleMatches(ctx, m); err != nil {
		t.Fatal(err)
	}
	b, _, err := e.Blob.Get(ctx, "archive/jobs/job1.json")
	if err != nil {
		t.Fatal(err)
	}
	var a jobArchive
	_ = json.Unmarshal(b, &a)
	if a.EventID != "job1" || a.Title != m.Event.Title || a.Company != "Acme" || a.Text != "Build things" || len(a.Requirements) != 2 {
		t.Fatalf("archive %+v", a)
	}
	// An edited job republishes with new text and overwrites.
	m.Event.Text = "Build more"
	if err := e.Core.HandleMatches(ctx, m); err != nil {
		t.Fatal(err)
	}
	b, _, _ = e.Blob.Get(ctx, "archive/jobs/job1.json")
	if !strings.Contains(string(b), "Build more") {
		t.Fatalf("not overwritten: %s", b)
	}
	r := e.Matches("res1", testutil.RandUnit(8), e.Clock.Now(), nil)
	if err := e.Core.HandleMatches(ctx, r); err != nil {
		t.Fatal(err)
	}
	if ks := e.Blob.Keys("archive/jobs/res1"); len(ks) != 0 {
		t.Fatalf("research event archived: %v", ks)
	}
}

func TestPasteWritesTextArchive(t *testing.T) {
	e := testutil.New()
	id, err := e.Core.PasteJob(ctx, "alice", core.PasteInput{Title: "SRE", Company: "Acme", Text: "Run things."})
	if err != nil {
		t.Fatal(err)
	}
	b, _, err := e.Blob.Get(ctx, "archive/jobs/"+id+".json")
	if err != nil {
		t.Fatal(err)
	}
	var a jobArchive
	_ = json.Unmarshal(b, &a)
	if a.Title != "SRE" || a.Company != "Acme" || a.Text != "SRE\nRun things." || a.Requirements == nil {
		t.Fatalf("archive %+v", a)
	}
}

func TestRenderTailoringValidation(t *testing.T) {
	e := testutil.New()
	if _, err := e.Core.GetTailoring(ctx, "alice", "ev1"); code(err) != "not_found" {
		t.Fatalf("get: %v", err)
	}
	if _, err := e.Core.RenderTailoring(ctx, "alice", "ev1", nil, nil); code(err) != "not_found" {
		t.Fatalf("render missing: %v", err)
	}
	readyTailoring(t, e, "pending")
	if _, err := e.Core.RenderTailoring(ctx, "alice", "ev1", nil, nil); code(err) != "invalid" {
		t.Fatalf("not ready: %v", err)
	}
	e = testutil.New()
	readyTailoring(t, e, "ready")
	for _, c := range []map[string]int{{"nope": 1}, {"b1": 5}, {"b1": -2}} {
		if _, err := e.Core.RenderTailoring(ctx, "alice", "ev1", c, nil); code(err) != "invalid" {
			t.Fatalf("%v: %v", c, err)
		}
	}
	if len(e.Render.Calls) != 0 {
		t.Fatal("renderer called for invalid choices")
	}
	e.Render.Err = tailor.ErrNotFound
	if _, err := e.Core.RenderTailoring(ctx, "alice", "ev1", nil, nil); code(err) != "not_found" {
		t.Fatalf("tailor 404: %v", err)
	}
	e.Render.Err = errors.Join(tailor.ErrInvalid, errors.New("bad"))
	if _, err := e.Core.RenderTailoring(ctx, "alice", "ev1", nil, nil); code(err) != "invalid" {
		t.Fatalf("tailor 400: %v", err)
	}
}

func TestRenderTailoringStoresPDFPrivately(t *testing.T) {
	e := testutil.New()
	if _, err := e.Core.UploadCV(ctx, "alice", cvTex); err != nil {
		t.Fatal(err)
	}
	readyTailoring(t, e, "ready")
	e.Render.Pages, e.Render.Overflow, e.Render.PDF = 2, 3, []byte("%PDF-x")
	res, err := e.Core.RenderTailoring(ctx, "alice", "ev1", map[string]int{"b1": 2}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Pages != 2 || res.OverflowLines != 3 || !strings.HasPrefix(res.PDFURL, "mem://private/alice/tailored/ev1.pdf") {
		t.Fatalf("%+v", res)
	}
	b, _, err := e.Blob.Get(ctx, "private/alice/tailored/ev1.pdf")
	if err != nil || string(b) != "%PDF-x" {
		t.Fatalf("pdf %q %v", b, err)
	}
	if c := e.Render.Calls[0]; c.UID != "alice" || c.EventID != "ev1" || c.Choices["b1"] != 2 {
		t.Fatalf("call %+v", c)
	}
}

func TestRenderTailoringPassesTheChosenAlternative(t *testing.T) {
	e := testutil.New()
	if _, err := e.Core.UploadCV(ctx, "alice", cvTex); err != nil {
		t.Fatal(err)
	}
	readyTailoring(t, e, "ready")
	if _, err := e.Core.RenderTailoring(ctx, "alice", "ev1", map[string]int{"b1": 2}, map[string]int{"b1": 1}); err != nil {
		t.Fatal(err)
	}
	if c := e.Render.Calls[0]; c.Alts["b1"] != 1 {
		t.Fatalf("call %+v", c)
	}
	// An alternative needs a rung chosen for that bullet, and there are at most 3.
	for _, a := range []map[string]int{{"b1": 1}, {"b1": 3}} {
		ch := map[string]int{"b1": 2}
		if a["b1"] == 1 {
			ch = map[string]int{}
		}
		if _, err := e.Core.RenderTailoring(ctx, "alice", "ev1", ch, a); code(err) != "invalid" {
			t.Fatalf("alts %v: %v", a, err)
		}
	}
}

func TestRenderTailoringDeleteRace(t *testing.T) {
	e := testutil.New()
	if _, err := e.Core.UploadCV(ctx, "alice", cvTex); err != nil {
		t.Fatal(err)
	}
	readyTailoring(t, e, "ready")
	e.Render.During = func() {
		if err := e.Core.DeleteProfile(ctx, "alice"); err != nil {
			t.Error(err)
		}
	}
	if _, err := e.Core.RenderTailoring(ctx, "alice", "ev1", nil, nil); code(err) != "not_found" {
		t.Fatalf("got %v", err)
	}
	if ks := e.Blob.Keys("private/alice/"); len(ks) != 0 {
		t.Fatalf("left behind: %v", ks)
	}
}

// Review JR-9 #5: a DELETE that has marked the profile but not yet removed
// the doc must also make render drop its PDF, which landed after the
// cascade's DeletePrefix.
func TestRenderTailoringDuringDeletingDropsPDF(t *testing.T) {
	e := testutil.New()
	if _, err := e.Core.UploadCV(ctx, "alice", cvTex); err != nil {
		t.Fatal(err)
	}
	readyTailoring(t, e, "ready")
	e.Render.During = func() {
		p, err := e.Store.GetProfile(ctx, "alice")
		if err != nil {
			t.Fatal(err)
		}
		p.Status = store.ProfileDeleting
		if err := e.Store.PutProfile(ctx, p); err != nil {
			t.Fatal(err)
		}
		if err := e.Blob.DeletePrefix(ctx, "private/alice/"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.Core.RenderTailoring(ctx, "alice", "ev1", nil, nil); code(err) != "not_found" {
		t.Fatalf("got %v", err)
	}
	if ks := e.Blob.Keys("private/alice/"); len(ks) != 0 {
		t.Fatalf("left behind: %v", ks)
	}
}

// steerFake is tailor's /tailor/steer on top of the cover fake.
type steerFake struct {
	*testutil.CoverFake
	err   error
	calls []string
}

func (f *steerFake) Steer(_ context.Context, uid, eventID, bulletID string, req int, mode string) (json.RawMessage, error) {
	f.calls = append(f.calls, uid+"/"+eventID+"/"+bulletID+"/"+mode)
	if f.err != nil {
		return nil, f.err
	}
	return json.RawMessage(`{"draft":"x","guard":{"ok":true,"claim_ok":true}}`), nil
}

func TestSteerBulletChecksThenAsksTailorAndMapsItsAnswers(t *testing.T) {
	e := testutil.New()
	if _, err := e.Core.SteerBullet(ctx, "alice", "ev1", "b1", 0, "steer"); code(err) != "steer_off" && code(err) != "not_found" {
		t.Fatalf("no tailoring: %v", err)
	}
	readyTailoring(t, e, "ready")
	if _, err := e.Core.SteerBullet(ctx, "alice", "ev1", "b1", 0, "steer"); code(err) != "steer_off" {
		t.Fatalf("no steerer wired: %v", err)
	}
	f := &steerFake{CoverFake: e.Cover}
	e.Core.Cover = f
	for _, bad := range []struct {
		bid, mode string
		want      string
	}{{"b1", "longer", "invalid"}, {"nope", "steer", "not_found"}} {
		if _, err := e.Core.SteerBullet(ctx, "alice", "ev1", bad.bid, 0, bad.mode); code(err) != bad.want {
			t.Fatalf("%v: %v", bad, err)
		}
	}
	if len(f.calls) != 0 {
		t.Fatal("tailor called for a bad request")
	}
	raw, err := e.Core.SteerBullet(ctx, "alice", "ev1", "b1", 0, "shorten")
	if err != nil || !strings.Contains(string(raw), "claim_ok") || f.calls[0] != "alice/ev1/b1/shorten" {
		t.Fatalf("%s %v %v", raw, err, f.calls)
	}
	for want, e2 := range map[string]error{"fast_spent": tailor.ErrFastSpent, "steer_off": tailor.ErrSteerOff,
		"budget_exhausted": tailor.ErrBudget, "model_unavailable": tailor.ErrUnavailable} {
		f.err = e2
		if _, err := e.Core.SteerBullet(ctx, "alice", "ev1", "b1", 0, "steer"); code(err) != want {
			t.Fatalf("%s: %v", want, err)
		}
	}
}

func TestRenderTailoringPassesTheLiveDraftAsMinusOne(t *testing.T) {
	e := testutil.New()
	if _, err := e.Core.UploadCV(ctx, "alice", cvTex); err != nil {
		t.Fatal(err)
	}
	readyTailoring(t, e, "ready")
	if _, err := e.Core.RenderTailoring(ctx, "alice", "ev1", map[string]int{"b1": -1}, nil); err != nil {
		t.Fatal(err)
	}
	if c := e.Render.Calls[0]; c.Choices["b1"] != -1 {
		t.Fatalf("call %+v", c)
	}
	// A live draft has no alternatives.
	if _, err := e.Core.RenderTailoring(ctx, "alice", "ev1", map[string]int{"b1": -1}, map[string]int{"b1": 1}); code(err) != "invalid" {
		t.Fatalf("alt on live: %v", err)
	}
}

// Cover v5, live 2026-12-04: prod wraps Store (notify.Store), which hid the answers' store from a type assertion.
// With Evidence set, a wrapped Store still saves answers and the profile cascade deletes them.
type wrapped struct{ store.Store }

func TestGapAnswersUseEvidenceWhenStoreIsWrapped(t *testing.T) {
	e := testutil.New()
	if _, err := e.Core.UploadCV(ctx, "alice", cvTex); err != nil {
		t.Fatal(err)
	}
	mem := e.Core.Store
	e.Core.Store, e.Core.Evidence = wrapped{mem}, nil
	if _, err := e.Core.PutGapAnswer(ctx, "alice", core.EvidenceInput{Text: "x", Requirement: "r"}); code(err) != "model_unavailable" {
		t.Fatalf("no evidence store: %v", err)
	}
	if err := e.Core.DeleteProfile(ctx, "alice"); err == nil {
		t.Fatal("a cascade that cannot reach the answers must fail, not skip them")
	}
	e = testutil.New()
	if _, err := e.Core.UploadCV(ctx, "alice", cvTex); err != nil {
		t.Fatal(err)
	}
	mem = e.Core.Store
	e.Core.Store, e.Core.Evidence = wrapped{mem}, mem.(store.EvidenceStore)
	if _, err := e.Core.PutGapAnswer(ctx, "alice", core.EvidenceInput{Text: "x", Requirement: "r"}); err != nil {
		t.Fatal(err)
	}
	if err := e.Core.DeleteProfile(ctx, "alice"); err != nil {
		t.Fatal(err)
	}
	if got, _ := e.Core.GapAnswers(ctx, "alice"); len(got) != 0 {
		t.Fatalf("answers outlived the profile: %v", got)
	}
}

// A CV bullet outside the tailoring may be steered, but only one from the requesting owner's own profile: another
// user's bullet id is not_found and never reaches tailor.
func TestSteerBulletAcceptsOnlyTheOwnersProfileBullets(t *testing.T) {
	e := testutil.New()
	readyTailoring(t, e, "ready")
	f := &steerFake{CoverFake: e.Cover}
	e.Core.Cover = f
	for uid, b := range map[string]store.Bullet{"alice": {ID: "a2", Section: "Projects", Text: "Built a Go router"},
		"mallory": {ID: "m1", Section: "Experience", Text: "Ran payments at a bank"}} {
		if err := e.Store.PutProfile(ctx, store.Profile{UID: uid, Bullets: []store.Bullet{b}}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.Core.SteerBullet(ctx, "alice", "ev1", "m1", 0, "steer"); code(err) != "not_found" {
		t.Fatalf("another user's bullet: %v", err)
	}
	if _, err := e.Core.SteerBullet(ctx, "alice", "ev1", "a2", 0, "shorten"); code(err) != "not_found" {
		t.Fatalf("shorten of an untailored bullet: %v", err)
	}
	if len(f.calls) != 0 {
		t.Fatalf("tailor called: %v", f.calls)
	}
	if _, err := e.Core.SteerBullet(ctx, "alice", "ev1", "a2", 0, "steer"); err != nil || f.calls[0] != "alice/ev1/a2/steer" {
		t.Fatalf("own untailored bullet: %v %v", err, f.calls)
	}
}

// Opening a ready tailoring with no requirements asks tailor to rebuild it; one with requirements does not.
func TestGetTailoringWithNoRequirementsAsksForARebuild(t *testing.T) {
	e := testutil.New()
	readyTailoring(t, e, "ready")
	if _, err := e.Core.GetTailoring(ctx, "alice", "ev1"); err != nil {
		t.Fatal(err)
	}
	if len(e.TailorReq.Msgs) != 1 || !strings.Contains(string(e.TailorReq.Msgs[0]), `"event_id":"ev1"`) {
		t.Fatalf("rebuild requests: %q", e.TailorReq.Msgs)
	}
	if err := e.Store.CreateTailoring(ctx, store.Tailoring{ID: store.UserDocID("alice", "ev2"), UID: "alice", EventID: "ev2",
		Status: "ready", Requirements: []string{"Go"}, Bullets: []store.TailoredBullet{{BulletID: "b1", Original: "x"}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Core.GetTailoring(ctx, "alice", "ev2"); err != nil || len(e.TailorReq.Msgs) != 1 {
		t.Fatalf("%v, %d requests", err, len(e.TailorReq.Msgs))
	}
}

// Review #2: when the ad yields no requirements the doc stays at 0, so every open would publish again. The api asks
// for the heal once per doc, marked server-side.
func TestGetTailoringAsksForTheHealOncePerDoc(t *testing.T) {
	e := testutil.New()
	readyTailoring(t, e, "ready")
	for i := 0; i < 3; i++ {
		if _, err := e.Core.GetTailoring(ctx, "alice", "ev1"); err != nil {
			t.Fatal(err)
		}
	}
	if len(e.TailorReq.Msgs) != 1 {
		t.Fatalf("%d heal requests, want 1", len(e.TailorReq.Msgs))
	}
}
