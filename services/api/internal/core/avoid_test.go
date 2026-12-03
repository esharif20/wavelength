package core_test

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/esharif20/wavelength/services/api/internal/testutil"
)

// JR-59: a skill the owner wants to learn is a badge, never a held skill.
// The tailor writes bullets from the CV text and the held skills; the
// learn list must never reach either.
func TestLearnNeverBecomesAHeldSkill(t *testing.T) {
	ctx := context.Background()
	e := testutil.New()
	if _, err := e.Core.UploadCV(ctx, "alice", "\\begin{document}x\\end{document}"); err != nil {
		t.Fatal(err)
	}
	before, _ := e.Store.GetProfile(ctx, "alice")
	if _, err := e.Core.SetLearn(ctx, "alice", []string{"Rust", "rust", "Haskell"}); err != nil {
		t.Fatal(err)
	}
	after, _ := e.Store.GetProfile(ctx, "alice")
	if !reflect.DeepEqual(after.Learn, []string{"Rust", "Haskell"}) {
		t.Fatalf("learn %v", after.Learn)
	}
	if !reflect.DeepEqual(before.Skills, after.Skills) || !reflect.DeepEqual(before.Bullets, after.Bullets) {
		t.Fatalf("held skills or bullets changed: %v -> %v", before.Skills, after.Skills)
	}
	for _, b := range after.Bullets {
		if strings.Contains(b.Text, "Haskell") {
			t.Fatalf("a to-learn skill reached a bullet: %q", b.Text)
		}
	}
	if slices.Contains(after.Skills, "Haskell") {
		t.Fatal("a to-learn skill became a held skill")
	}
}

func TestAvoidListLimitsAndDelete(t *testing.T) {
	ctx := context.Background()
	e := testutil.New()
	if _, err := e.Core.UploadCV(ctx, "alice", "\\begin{document}x\\end{document}"); err != nil {
		t.Fatal(err)
	}
	a, err := e.Core.AddAvoid(ctx, "alice", "betting firms", testutil.RandUnit(1))
	if err != nil || a.ID != "avoid:betting-firms" {
		t.Fatalf("%+v %v", a, err)
	}
	if b, _ := e.Core.AddAvoid(ctx, "alice", "Betting firms", testutil.RandUnit(2)); b.ID != "avoid:betting-firms-2" {
		t.Fatalf("second id %s", b.ID)
	}
	if _, err := e.Core.AddAvoid(ctx, "alice", "x", nil); err == nil {
		t.Fatal("one-letter phrase accepted")
	}
	if err := e.Core.DeleteAvoid(ctx, "alice", a.ID); err != nil {
		t.Fatal(err)
	}
	p, _ := e.Store.GetProfile(ctx, "alice")
	if len(p.Avoid) != 1 {
		t.Fatalf("avoid %v", p.Avoid)
	}
}
