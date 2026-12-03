package core_test

import (
	"strings"
	"testing"

	"github.com/esharif20/wavelength/services/api/internal/store"
	"github.com/esharif20/wavelength/services/api/internal/tailor"
	"github.com/esharif20/wavelength/services/api/internal/testutil"
)

func TestCoverKitIsSavedPrivatelyAndDeletedWithTheProfile(t *testing.T) {
	e := testutil.New()
	if _, err := e.Core.SetCoverKit(ctx, "alice", store.CoverKit{Prompt: "x"}); codeOf(err) != "not_found" {
		t.Fatalf("no profile: %v", err)
	}
	profileFor(t, e)
	k, err := e.Core.SetCoverKit(ctx, "alice", store.CoverKit{Prompt: " Write in my voice. ", Example: "Dear team,",
		DocTemplate: "https://docs.google.com/document/d/1AbCdEfGhIjKlMnOpQrStUvWxYz_-0123/edit?usp=sharing"})
	if err != nil || k.Prompt != "Write in my voice." || k.DocTemplate != "1AbCdEfGhIjKlMnOpQrStUvWxYz_-0123" {
		t.Fatalf("%+v %v", k, err)
	}
	if got, _ := e.Core.CoverKit(ctx, "alice"); got != k {
		t.Fatalf("read back %+v", got)
	}
	// A CV re-upload keeps the kit.
	if _, err := e.Core.UploadCV(ctx, "alice", cvTex); err != nil {
		t.Fatal(err)
	}
	if got, _ := e.Core.CoverKit(ctx, "alice"); got != k {
		t.Fatalf("after upload %+v", got)
	}
	for _, bad := range []store.CoverKit{{DocTemplate: "https://evil.example/document/d/1AbCdEfGhIjKlMnOpQrStUvWxYz"}, {Prompt: strings.Repeat("x", 12001)}} {
		if _, err := e.Core.SetCoverKit(ctx, "alice", bad); codeOf(err) != "invalid" {
			t.Fatalf("%+v: %v", bad.DocTemplate, err)
		}
	}
	if err := e.Core.DeleteProfile(ctx, "alice"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Core.CoverKit(ctx, "alice"); codeOf(err) != "not_found" {
		t.Fatalf("after delete: %v", err)
	}
}

func TestCheckCoverMarksUnsupportedSentences(t *testing.T) {
	e := testutil.New()
	profileFor(t, e)
	cs, err := e.Core.CheckCover(ctx, "alice", "ev1", "I build Go services. I led a team at Google")
	if err != nil || len(cs) != 2 || !cs[0].Supported || cs[1].Supported {
		t.Fatalf("%+v %v", cs, err)
	}
	if _, err := e.Core.CheckCover(ctx, "alice", "ev1", "  "); codeOf(err) != "invalid" {
		t.Fatalf("empty: %v", err)
	}
	e.Cover.Err = tailor.ErrBudget
	if _, err := e.Core.CheckCover(ctx, "alice", "ev1", "Hi."); codeOf(err) != "budget_exhausted" {
		t.Fatalf("budget: %v", err)
	}
}

// Review JR-52 #3: limits count characters, not bytes.
func TestCoverLimitsCountCharacters(t *testing.T) {
	e := testutil.New()
	profileFor(t, e)
	cjk := strings.Repeat("我", 3000) // 9000 bytes, 3000 characters
	if _, err := e.Core.CheckCover(ctx, "alice", "ev1", cjk); err != nil {
		t.Fatalf("3000-character letter: %v", err)
	}
	if _, err := e.Core.SetCoverKit(ctx, "alice", store.CoverKit{Prompt: strings.Repeat("я", 6000), Example: strings.Repeat("我", 12000)}); err != nil {
		t.Fatalf("kit at the character limit: %v", err)
	}
	if _, err := e.Core.CheckCover(ctx, "alice", "ev1", strings.Repeat("я", 8001)); codeOf(err) != "invalid" {
		t.Fatalf("8001 characters: %v", err)
	}
}

// Review JR-52 #4: a profile mid-deletion has no kit, like other routes.
func TestCoverKitRefusesProfileInDeletion(t *testing.T) {
	e := testutil.New()
	profileFor(t, e)
	p, _ := e.Store.GetProfile(ctx, "alice")
	p.Status = store.ProfileDeleting
	if err := e.Store.PutProfile(ctx, p); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Core.SetCoverKit(ctx, "alice", store.CoverKit{Prompt: "x"}); codeOf(err) != "not_found" {
		t.Fatalf("put: %v", err)
	}
	if _, err := e.Core.CoverKit(ctx, "alice"); codeOf(err) != "not_found" {
		t.Fatalf("get: %v", err)
	}
}
