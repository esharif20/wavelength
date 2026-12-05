package core_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/esharif20/wavelength/services/api/internal/core"
	"github.com/esharif20/wavelength/services/api/internal/store"
	"github.com/esharif20/wavelength/services/api/internal/tailor"
	"github.com/esharif20/wavelength/services/api/internal/testutil"
)

type coverEv struct{ name, data string }

func streamCover(e *testutil.Env, prefix string) ([]coverEv, error) {
	var got []coverEv
	err := e.Core.StreamCover(ctx, "alice", "ev1", store.CoverDials{Warmth: 0.5, Technical: 0.5, Length: 0.5}, prefix,
		func(n string, d []byte) error { got = append(got, coverEv{n, string(d)}); return nil })
	return got, err
}

func coverEnv(t *testing.T) *testutil.Env {
	e := testutil.New()
	if _, err := e.Core.UploadCV(ctx, "alice", cvTex); err != nil {
		t.Fatal(err)
	}
	readyTailoring(t, e, "ready")
	return e
}

func TestStreamCoverForwardsInOrderAndStoresNote(t *testing.T) {
	e := coverEnv(t)
	got, err := streamCover(e, "Dear team,")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, g := range got {
		names = append(names, g.name)
	}
	if strings.Join(names, ",") != "chunk,check,done" {
		t.Fatalf("events %v", names)
	}
	if e.Cover.Calls[0].Prefix != "Dear team," || e.Cover.Calls[0].UID != "alice" {
		t.Fatalf("request %+v", e.Cover.Calls[0])
	}
	tl, err := e.Core.GetTailoring(ctx, "alice", "ev1")
	if err != nil {
		t.Fatal(err)
	}
	if tl.Cover == nil || tl.Cover.Text != "Hello." || tl.Cover.Model != "fake" || !tl.Cover.CreatedAt.Equal(e.Clock.Now()) ||
		len(tl.Cover.Checks) != 1 || !tl.Cover.Checks[0].Supported {
		t.Fatalf("cover %+v", tl.Cover)
	}
	if tl.Status != "ready" || len(tl.Bullets) != 1 {
		t.Fatalf("ladder lost: %+v", tl)
	}
}

func TestStreamCoverDeletingProfileGetsNoWrite(t *testing.T) {
	e := coverEnv(t)
	p, _ := e.Store.GetProfile(ctx, "alice")
	p.Status = store.ProfileDeleting
	_ = e.Store.PutProfile(ctx, p)
	if _, err := streamCover(e, ""); code(err) != "not_found" {
		t.Fatalf("err %v", err)
	}
	if len(e.Cover.Calls) != 0 {
		t.Fatal("tailor was called for a deleting profile")
	}
	tl, _ := e.Store.GetTailoring(ctx, store.UserDocID("alice", "ev1"))
	if tl.Cover != nil {
		t.Fatal("cover written")
	}
}

func TestStreamCoverProfileDeletedMidStreamIsNotStored(t *testing.T) {
	e := coverEnv(t)
	var got []coverEv
	err := e.Core.StreamCover(ctx, "alice", "ev1", store.CoverDials{}, "", func(n string, d []byte) error {
		got = append(got, coverEv{n, string(d)})
		if n == "check" {
			p, _ := e.Store.GetProfile(ctx, "alice")
			p.Status = store.ProfileDeleting
			_ = e.Store.PutProfile(ctx, p)
		}
		return nil
	})
	if code(err) != "not_found" {
		t.Fatalf("err %v", err)
	}
	if tl, _ := e.Store.GetTailoring(ctx, store.UserDocID("alice", "ev1")); tl.Cover != nil {
		t.Fatal("cover written for a deleting profile")
	}
	for _, g := range got {
		if g.name == "done" {
			t.Fatal("done forwarded though nothing was stored")
		}
	}
}

func TestStreamCoverEmitErrorClosesBody(t *testing.T) {
	e := coverEnv(t)
	boom := errors.New("client gone")
	n := 0
	err := e.Core.StreamCover(ctx, "alice", "ev1", store.CoverDials{}, "", func(string, []byte) error { n++; return boom })
	if !errors.Is(err, boom) || n != 1 {
		t.Fatalf("err %v after %d events", err, n)
	}
	if !e.Cover.Last.Closed() {
		t.Fatal("body not closed")
	}
	// Review cover-v3-B #1: the client left after the first words; what was written is kept, so reopening serves it
	// rather than counting another letter.
	if tl, _ := e.Store.GetTailoring(ctx, store.UserDocID("alice", "ev1")); tl.Cover == nil || tl.Cover.Text != "Hello." || tl.Cover.Model != "partial" {
		t.Fatalf("partial not stored: %+v", tl.Cover)
	}
}

func TestStreamCoverEndingEarlyEmitsError(t *testing.T) {
	e := coverEnv(t)
	e.Cover.Body = ": keepalive\n\nevent: chunk\ndata: {\"text\":\"a\",\"para\":0}\n\n"
	got, err := streamCover(e, "")
	if err != nil || len(got) != 2 || got[1].name != "error" || !strings.Contains(got[1].data, "ended early") {
		t.Fatalf("%+v %v", got, err)
	}
}

// Review cover-v3-B #1: a first draft cut before done is stored as far as it got; a rewrite stores the kept text with
// it; a stream that wrote nothing stores nothing, and a prefetch never stores.
func TestStreamCoverEndingEarlyStoresWhatWasWritten(t *testing.T) {
	e := coverEnv(t)
	e.Cover.Body = "event: chunk\ndata: {\"text\":\"I build payment\",\"para\":0}\n\nevent: chunk\ndata: {\"text\":\" systems.\",\"para\":0}\n\n"
	if _, err := streamCover(e, ""); err != nil {
		t.Fatal(err)
	}
	tl, _ := e.Store.GetTailoring(ctx, store.UserDocID("alice", "ev1"))
	if tl.Cover == nil || tl.Cover.Text != "I build payment systems." || tl.Cover.Dials.Warmth != 0.5 {
		t.Fatalf("cover %+v", tl.Cover)
	}
	if _, err := streamCover(e, "Kept first. "); err != nil {
		t.Fatal(err)
	}
	if tl, _ = e.Store.GetTailoring(ctx, store.UserDocID("alice", "ev1")); tl.Cover.Text != "Kept first. I build payment systems." {
		t.Fatalf("rewrite partial %q", tl.Cover.Text)
	}

	e2 := coverEnv(t)
	e2.Cover.Body = ": keepalive\n\n"
	_, _ = streamCover(e2, "")
	e2.Cover.Body = "event: chunk\ndata: {\"text\":\"guess\",\"para\":0}\n\n"
	err := e2.Core.StreamCoverEdit(ctx, "alice", "ev1", store.CoverDials{}, core.CoverEdit{Prefix: "Kept. ", Mode: "prefetch"}, func(string, []byte) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	if tl, _ := e2.Store.GetTailoring(ctx, store.UserDocID("alice", "ev1")); tl.Cover != nil {
		t.Fatalf("stored %+v", tl.Cover)
	}
}

func TestStreamCoverTailorErrors(t *testing.T) {
	for _, c := range []struct {
		err  error
		code string
	}{{tailor.ErrBudget, "budget_exhausted"}, {tailor.ErrLetters, "letters"}, {tailor.ErrNotFound, "not_found"}, {tailor.ErrInvalid, "invalid"},
		{tailor.ErrUnavailable, "model_unavailable"}} { // QA B4
		e := coverEnv(t)
		e.Cover.Err = c.err
		if _, err := streamCover(e, ""); code(err) != c.code {
			t.Errorf("%v: %v", c.err, err)
		}
	}
}

func TestStreamCoverValidation(t *testing.T) {
	e := coverEnv(t)
	if _, err := streamCover(e, strings.Repeat("x", 4001)); code(err) != "invalid" {
		t.Fatalf("long prefix: %v", err)
	}
	err := e.Core.StreamCover(ctx, "alice", "ev1", store.CoverDials{Warmth: 1.5}, "", nil)
	if code(err) != "invalid" {
		t.Fatalf("dial: %v", err)
	}
	if _, err := e.Core.UploadCV(ctx, "bob", cvTex); err != nil {
		t.Fatal(err)
	}
	if err := e.Core.StreamCover(ctx, "carol", "ev1", store.CoverDials{}, "", nil); code(err) != "not_found" {
		t.Fatalf("no profile: %v", err)
	}
}

func TestStreamCoverEditForwardsModeAndAfter(t *testing.T) {
	e := coverEnv(t)
	err := e.Core.StreamCoverEdit(ctx, "alice", "ev1", store.CoverDials{Warmth: 0.9}, core.CoverEdit{Prefix: "Hi. ", After: " Bye.", Mode: "sentence"},
		func(string, []byte) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	if c := e.Cover.Calls[0]; c.Mode != "sentence" || c.After != " Bye." || c.Prefix != "Hi. " {
		t.Fatalf("request %+v", c)
	}
	// A rewrite's done event is the note now: it is stored like any other.
	if tl, _ := e.Core.GetTailoring(ctx, "alice", "ev1"); tl.Cover == nil {
		t.Fatal("sentence rewrite not stored")
	}
}

func TestStreamCoverPrefetchIsNeverStored(t *testing.T) {
	e := coverEnv(t)
	var names []string
	err := e.Core.StreamCoverEdit(ctx, "alice", "ev1", store.CoverDials{Warmth: 0.9}, core.CoverEdit{Mode: "prefetch"},
		func(n string, _ []byte) error { names = append(names, n); return nil })
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(names, ",") != "chunk,check,done" {
		t.Fatalf("events %v", names)
	}
	// A dwell pre-write the owner may never pick must not replace the saved note.
	if tl, _ := e.Core.GetTailoring(ctx, "alice", "ev1"); tl.Cover != nil {
		t.Fatalf("prefetch stored: %+v", tl.Cover)
	}
}

func TestStreamCoverEditRejectsBadModes(t *testing.T) {
	e := coverEnv(t)
	for _, ed := range []core.CoverEdit{{Mode: "everything"}, {Mode: "restore"}, {Mode: "sentence", After: strings.Repeat("x", 4001)}} {
		err := e.Core.StreamCoverEdit(ctx, "alice", "ev1", store.CoverDials{}, ed, func(string, []byte) error { return nil })
		var ce *core.Error
		if !errors.As(err, &ce) || ce.Code != "invalid" {
			t.Fatalf("%+v: %v", ed, err)
		}
	}
	if len(e.Cover.Calls) != 0 {
		t.Fatal("tailor called for an invalid edit")
	}
}

// Cover v2 scrubber: variants are forwarded with their after text and never stored.
func TestStreamCoverVariantsAreNeverStored(t *testing.T) {
	e := coverEnv(t)
	e.Cover.Body = "event: variants\ndata: {\"variants\":[{\"text\":\"ran it.\",\"supported\":true,\"unsupported\":[]}],\"provider\":\"gemini\"}\n\nevent: done\ndata: {\"cap\":null}\n\n"
	var names []string
	err := e.Core.StreamCoverEdit(ctx, "alice", "ev1", store.CoverDials{}, core.CoverEdit{Prefix: "I built a service that ", After: "scaled.", Mode: "variants"},
		func(ev string, _ []byte) error { names = append(names, ev); return nil })
	if err != nil || strings.Join(names, ",") != "variants,done" {
		t.Fatalf("%v %v", names, err)
	}
	if c := e.Cover.Calls[0]; c.Mode != "variants" || c.After != "scaled." {
		t.Fatalf("%+v", c)
	}
	if tl, _ := e.Core.GetTailoring(ctx, "alice", "ev1"); tl.Cover != nil {
		t.Fatalf("stored %+v", tl.Cover)
	}
}

func TestStreamCoverPrewriteIsNeverStored(t *testing.T) {
	e := coverEnv(t)
	e.Cover.Body = "event: done\ndata: {\"prewritten\":true,\"provider\":\"cerebras\"}\n\n"
	var names []string
	err := e.Core.StreamCoverEdit(ctx, "alice", "ev1", store.CoverDials{}, core.CoverEdit{Prefix: "I built a service.\n\n", Mode: "prewrite"},
		func(ev string, _ []byte) error { names = append(names, ev); return nil })
	if err != nil || strings.Join(names, ",") != "done" || e.Cover.Calls[0].Mode != "prewrite" {
		t.Fatalf("%v %v", names, err)
	}
	if tl, _ := e.Core.GetTailoring(ctx, "alice", "ev1"); tl.Cover != nil {
		t.Fatalf("stored %+v", tl.Cover)
	}
}

// Cover v3: a Regenerate reaches tailor as fresh, and a stored letter served back (done.served) is not stored
// again, so reopening a job neither costs a letter nor moves the letter's saved time.
func TestStreamCoverFreshIsForwardedAndAServedLetterIsNotStoredAgain(t *testing.T) {
	e := coverEnv(t)
	e.Cover.Body = "event: chunk\ndata: {\"text\":\"Saved.\",\"para\":0}\n\nevent: done\ndata: {\"text\":\"Saved.\",\"served\":true}\n\n"
	if err := e.Core.StreamCoverEdit(ctx, "alice", "ev1", store.CoverDials{}, core.CoverEdit{Fresh: true}, func(string, []byte) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if !e.Cover.Calls[0].Fresh {
		t.Fatal("fresh not forwarded")
	}
	if tl, _ := e.Core.GetTailoring(ctx, "alice", "ev1"); tl.Cover != nil {
		t.Fatalf("served letter stored again: %+v", tl.Cover)
	}
}

// The day's allowance reaches the owner: "all 15 of today's letters are used".
func TestStreamCoverLettersSaysHowMany(t *testing.T) {
	e := coverEnv(t)
	e.Cover.Err = tailor.LettersError{Limit: 15}
	_, err := streamCover(e, "")
	if code(err) != "letters" || !strings.Contains(err.Error(), "all 15 of today's letters") {
		t.Fatalf("%v", err)
	}
}

// Cover v3 C2+C3: a lean carries its paragraph, axis and pull to tailor, is checked, and is never stored.
func TestStreamCoverLeanForwardsAndIsNeverStored(t *testing.T) {
	e := coverEnv(t)
	err := e.Core.StreamCoverEdit(ctx, "alice", "ev1", store.CoverDials{}, core.CoverEdit{Prefix: "Opening.\n\n", After: "\n\nClose.",
		Mode: "lean", Para: "In my last role I built Go services.", Axis: 2, Pull: 0.7}, func(string, []byte) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	c := e.Cover.Calls[0]
	if c.Mode != "lean" || c.Para != "In my last role I built Go services." || c.Axis != 2 || c.Pull != 0.7 || c.After != "\n\nClose." {
		t.Fatalf("request %+v", c)
	}
	if tl, _ := e.Store.GetTailoring(ctx, store.UserDocID("alice", "ev1")); tl.Cover != nil {
		t.Fatalf("a lean was stored: %+v", tl.Cover)
	}
	for _, bad := range []core.CoverEdit{{Mode: "lean", Pull: 1}, {Mode: "lean", Para: "x", Pull: 0}, {Mode: "lean", Para: "x", Pull: 2}} {
		if err := e.Core.StreamCoverEdit(ctx, "alice", "ev1", store.CoverDials{}, bad, func(string, []byte) error { return nil }); code(err) != "invalid" {
			t.Fatalf("%+v: %v", bad, err)
		}
	}
}

// Cover v4, the bar #2: an aim carries its span and the chosen evidence to tailor and is never stored.
func TestStreamCoverAimForwardsAndIsNeverStored(t *testing.T) {
	e := coverEnv(t)
	err := e.Core.StreamCoverEdit(ctx, "alice", "ev1", store.CoverDials{}, core.CoverEdit{Prefix: "Opening. I ", After: " at Kestrel.",
		Mode: "aim", Para: "built Go services", Evidence: "bullet:b3"}, func(string, []byte) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	c := e.Cover.Calls[0]
	if c.Mode != "aim" || c.Para != "built Go services" || c.Evidence != "bullet:b3" || c.After != " at Kestrel." {
		t.Fatalf("request %+v", c)
	}
	if tl, _ := e.Store.GetTailoring(ctx, store.UserDocID("alice", "ev1")); tl.Cover != nil {
		t.Fatalf("an aim was stored: %+v", tl.Cover)
	}
	// The bar #5: three versions of one paragraph, asked for by the owner; never stored either.
	if err := e.Core.StreamCoverEdit(ctx, "alice", "ev1", store.CoverDials{}, core.CoverEdit{Mode: "alts", Para: "In my last role I built Go services."},
		func(string, []byte) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if tl, _ := e.Store.GetTailoring(ctx, store.UserDocID("alice", "ev1")); tl.Cover != nil {
		t.Fatalf("alts were stored: %+v", tl.Cover)
	}
	// The bar #7: a first draft forwards the bullets the owner chose before.
	if err := e.Core.StreamCoverEdit(ctx, "alice", "ev1", store.CoverDials{}, core.CoverEdit{Mode: "note", Fresh: true, Prefer: []string{"b3", "b7"}},
		func(string, []byte) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if got := e.Cover.Calls[len(e.Cover.Calls)-1].Prefer; len(got) != 2 || got[0] != "b3" {
		t.Fatalf("prefer %v", got)
	}
	// D1: the outline is forwarded with the first draft.
	if err := e.Core.StreamCoverEdit(ctx, "alice", "ev1", store.CoverDials{}, core.CoverEdit{Mode: "note", Fresh: true,
		Plan: []core.PlanPara{{Requirement: "Go services", Bullet: "b3", Fact: -1}}}, func(string, []byte) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if got := e.Cover.Calls[len(e.Cover.Calls)-1].Plan; len(got) != 1 || got[0].Bullet != "b3" || got[0].Fact != -1 {
		t.Fatalf("plan %v", got)
	}
	// F emphasis: gist and meter go to tailor with the themes and are never stored.
	low, high := 0.1, 0.5
	th := []core.Theme{{Span: "moved billing to queues", Gist: "reliable payments", Source: "cv", Weight: "thread", Low: &low, High: &high}}
	for _, ed := range []core.CoverEdit{{Mode: "gist", Para: "moved billing to queues"}, {Mode: "meter", Prefix: "A letter.", Themes: th}} {
		if err := e.Core.StreamCoverEdit(ctx, "alice", "ev1", store.CoverDials{}, ed, func(string, []byte) error { return nil }); err != nil {
			t.Fatal(ed.Mode, err)
		}
	}
	if got := e.Cover.Calls[len(e.Cover.Calls)-1]; got.Mode != "meter" || len(got.Themes) != 1 || *got.Themes[0].High != 0.5 {
		t.Fatalf("meter %+v", got)
	}
	if tl, _ := e.Store.GetTailoring(ctx, store.UserDocID("alice", "ev1")); tl.Cover != nil && tl.Cover.Text == "A letter." {
		t.Fatalf("a meter was stored")
	}
	for _, bad := range []core.CoverEdit{{Mode: "aim", Evidence: "bullet:b3"}, {Mode: "aim", Para: "x"}, {Mode: "alts"},
		{Prefer: []string{"a", "b", "c", "d", "e", "f"}}, {Prefer: []string{""}}, {Plan: []core.PlanPara{{Bullet: ""}}}, {Mode: "gist"}, {Mode: "meter", Prefix: "A."},
		{Themes: []core.Theme{{Span: "x", Source: "web"}}}} {
		if err := e.Core.StreamCoverEdit(ctx, "alice", "ev1", store.CoverDials{}, bad, func(string, []byte) error { return nil }); code(err) != "invalid" {
			t.Fatalf("%+v: %v", bad, err)
		}
	}
}

func TestCoverAxesPassesTailorsJSONAndChecksTheText(t *testing.T) {
	e := coverEnv(t)
	raw, err := e.Core.CoverAxes(ctx, "alice", "ev1", "  A letter.  ")
	if err != nil || !strings.Contains(string(raw), `"label":"Go services"`) || e.Cover.AxesAsked[0] != "A letter." {
		t.Fatalf("%s %v %v", raw, err, e.Cover.AxesAsked)
	}
	if _, err := e.Core.CoverAxes(ctx, "alice", "ev1", " "); code(err) != "invalid" {
		t.Fatalf("empty: %v", err)
	}
	// D1: the outline asks the same tailor route with no text.
	if _, err := e.Core.CoverOutline(ctx, "alice", "ev1"); err != nil || e.Cover.AxesAsked[len(e.Cover.AxesAsked)-1] != "" {
		t.Fatalf("outline: %v %v", err, e.Cover.AxesAsked)
	}
	e.Cover.Err = tailor.ErrUnavailable
	if _, err := e.Core.CoverAxes(ctx, "alice", "ev1", "A letter."); code(err) != "model_unavailable" {
		t.Fatalf("down: %v", err)
	}
}

// Live 2026-12-04: a 4.2 KB letter could not be kept (restore shared the 4000-byte rewrite prefix cap).
func TestStreamCoverRestoreTakesAWholeLetter(t *testing.T) {
	e := coverEnv(t)
	letter := strings.Repeat("I built a Go service that reconciled card payments with exactly-once writes. ", 55)
	if err := e.Core.StreamCoverEdit(ctx, "alice", "ev1", store.CoverDials{}, core.CoverEdit{Mode: "restore", Prefix: letter},
		func(string, []byte) error { return nil }); err != nil {
		t.Fatalf("restore of %d bytes: %v", len(letter), err)
	}
	if err := e.Core.StreamCoverEdit(ctx, "alice", "ev1", store.CoverDials{}, core.CoverEdit{Mode: "sentence", Prefix: letter},
		func(string, []byte) error { return nil }); code(err) != "invalid" {
		t.Fatalf("a rewrite prefix over 4000 bytes: %v", err)
	}
	if err := e.Core.StreamCoverEdit(ctx, "alice", "ev1", store.CoverDials{}, core.CoverEdit{Mode: "restore", Prefix: strings.Repeat("x", 8001)},
		func(string, []byte) error { return nil }); code(err) != "invalid" {
		t.Fatalf("a letter over 8000 bytes: %v", err)
	}
}


// Cover v5: a fast draft forwards fast, stores the letter with its "Fast draft" mark, and a spent share is fast_spent.
func TestStreamCoverFastDraftForwardsStoresItsMarkAndMapsASpentShare(t *testing.T) {
	e := coverEnv(t)
	e.Cover.Body = "event: chunk\ndata: {\"text\":\"Hello.\",\"para\":0}\n\n" +
		"event: done\ndata: {\"text\":\"Hello.\",\"dials\":{},\"checks\":[],\"model\":\"qwen-3.8-27b\",\"fast_draft\":true," +
		"\"letter\":{\"header\":[],\"salutation\":\"Dear team,\",\"sign_off\":[],\"words\":1,\"lint\":[],\"fast_draft\":true}}\n\n"
	err := e.Core.StreamCoverEdit(ctx, "alice", "ev1", store.CoverDials{}, core.CoverEdit{Fresh: true, Fast: true}, func(string, []byte) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	if c := e.Cover.Calls[0]; !c.Fast || !c.Fresh {
		t.Fatalf("request %+v", c)
	}
	tl, _ := e.Store.GetTailoring(ctx, store.UserDocID("alice", "ev1"))
	if tl.Cover == nil || tl.Cover.Letter == nil || !tl.Cover.Letter.FastDraft {
		t.Fatalf("stored %+v", tl.Cover)
	}
	for _, bad := range []core.CoverEdit{{Fast: true, Mode: "sentence"}, {Fast: true, Prefix: "Kept text."}} {
		if err := e.Core.StreamCoverEdit(ctx, "alice", "ev1", store.CoverDials{}, bad, func(string, []byte) error { return nil }); code(err) != "invalid" {
			t.Fatalf("%+v: %v", bad, err)
		}
	}
	e.Cover.Err = tailor.ErrFastSpent
	if err := e.Core.StreamCoverEdit(ctx, "alice", "ev1", store.CoverDials{}, core.CoverEdit{Fresh: true, Fast: true}, func(string, []byte) error { return nil }); code(err) != "fast_spent" {
		t.Fatalf("%v", err)
	}
}

// Cover v6: spokes carries the text up to the knob, the rest of its paragraph and what follows, and is never stored.
func TestStreamCoverSpokesForwardsAndIsNeverStored(t *testing.T) {
	e := coverEnv(t)
	e.Cover.Body = "event: done\ndata: {\"spokes\":[{\"id\":\"b2\",\"kind\":\"cv\",\"label\":\"Go services\",\"text\":\"x\",\"values\":{}}],\"best\":\"b2\"}\n\n"
	err := e.Core.StreamCoverEdit(ctx, "alice", "ev1", store.CoverDials{}, core.CoverEdit{Mode: "spokes", Prefix: "Dear team,\n\nI build Go. ", Para: "I would like a chat.", After: "\n\nBest."},
		func(string, []byte) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	if c := e.Cover.Calls[0]; c.Mode != "spokes" || c.Para != "I would like a chat." || c.After != "\n\nBest." {
		t.Fatalf("request %+v", c)
	}
	if tl, _ := e.Store.GetTailoring(ctx, store.UserDocID("alice", "ev1")); tl.Cover != nil {
		t.Fatalf("spokes were stored: %+v", tl.Cover)
	}
	if err := e.Core.StreamCoverEdit(ctx, "alice", "ev1", store.CoverDials{}, core.CoverEdit{Mode: "spokes"}, func(string, []byte) error { return nil }); code(err) != "invalid" {
		t.Fatalf("empty prefix: %v", err)
	}
}

// Cover v7: select forwards the whole letter for an ad phrase, the locked sentences, and is never stored.
func TestStreamCoverSelectForwardsLockedAndIsNeverStored(t *testing.T) {
	e := coverEnv(t)
	e.Cover.Body = "event: scope\ndata: {\"start\":0,\"end\":10}\n\nevent: done\ndata: {\"text\":\"I added a cache.\"}\n\n"
	long := strings.Repeat("I build Go services. ", 250) // 5 KB: a whole letter, past a rewrite prefix's 4 KB
	ad := []core.Theme{{Span: "Redis cache", Source: "ad"}}
	err := e.Core.StreamCoverEdit(ctx, "alice", "ev1", store.CoverDials{}, core.CoverEdit{Mode: "select", Prefix: long, Themes: ad, Locked: []string{"I build Go services."}},
		func(string, []byte) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	if c := e.Cover.Calls[0]; c.Mode != "select" || len(c.Locked) != 1 || len(c.Themes) != 1 {
		t.Fatalf("request %+v", c)
	}
	if tl, _ := e.Store.GetTailoring(ctx, store.UserDocID("alice", "ev1")); tl.Cover != nil {
		t.Fatalf("a selection was stored: %+v", tl.Cover)
	}
	letterOnly := []core.Theme{{Span: "Go", Source: "letter"}}
	if err := e.Core.StreamCoverEdit(ctx, "alice", "ev1", store.CoverDials{}, core.CoverEdit{Mode: "select", Prefix: "I build Go.", Themes: letterOnly}, func(string, []byte) error { return nil }); code(err) != "invalid" {
		t.Fatalf("letter words with no sentences: %v", err)
	}
}
