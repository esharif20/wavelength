package store

import (
	"testing"
	"time"
)

// Cover v5: one answer's PUT keeps the others, a profile Set leaves them, and deletes are idempotent.
func TestFirestoreEmulatorGapAnswersMergeAndSurviveAProfileSet(t *testing.T) {
	ctx, f := emulator(t)
	uid := "gap-" + time.Now().Format("150405.000000")
	at := time.Date(2026, 12, 4, 23, 0, 0, 0, time.UTC)
	if got, err := f.GetEvidence(ctx, uid); err != nil || len(got) != 0 {
		t.Fatalf("empty: %v %v", got, err)
	}
	for _, id := range []string{"a1", "a2"} {
		if err := f.PutEvidence(ctx, uid, id, EvidenceAnswer{Text: "did " + id, Requirement: "r", CreatedAt: at}); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.PutProfile(ctx, Profile{UID: uid, Status: "ready"}); err != nil {
		t.Fatal(err)
	}
	got, err := f.GetEvidence(ctx, uid)
	if err != nil || len(got) != 2 || got["a2"].Text != "did a2" || !got["a1"].CreatedAt.Equal(at) {
		t.Fatalf("%v %v", got, err)
	}
	if err := f.DeleteEvidence(ctx, uid, "a1"); err != nil {
		t.Fatal(err)
	}
	if got, _ := f.GetEvidence(ctx, uid); len(got) != 1 {
		t.Fatalf("after one delete: %v", got)
	}
	for i := 0; i < 2; i++ {
		if err := f.DeleteEvidence(ctx, uid, ""); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.DeleteEvidence(ctx, uid, "a2"); err != nil {
		t.Fatalf("delete on a missing doc: %v", err)
	}
	_ = f.DeleteProfile(ctx, uid)
}
