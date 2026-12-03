package core_test

import (
	"math"
	"testing"

	"github.com/esharif20/wavelength/services/api/internal/core"
	"github.com/esharif20/wavelength/services/api/internal/testutil"
	"github.com/esharif20/wavelength/services/api/internal/vec"
)

// storedBase is the profile subscription's base vector as stored.
func storedBase(t *testing.T, e *testutil.Env, subID string) []float64 {
	t.Helper()
	b, _, err := e.Blob.Get(ctx, "subs/"+subID+"/base.f32")
	if err != nil {
		t.Fatal(err)
	}
	rows, err := vec.DecodeF32(b, vec.Dim)
	if err != nil || len(rows) != 1 {
		t.Fatalf("base: %v", err)
	}
	return rows[0]
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-5 }

// The aim is not one role (owner, 2026-12-03): Stretch scales the
// interest spokes, each counting w·(1+s), and the base stays the CV. A
// target role moves nothing; with no positively weighted phrase Stretch
// has no effect.
func TestStretchScalesInterestSpokes(t *testing.T) {
	e := testutil.New()
	c := cvVector(e)
	p, err := e.Core.UploadCV(ctx, "alice", cvTex)
	if err != nil {
		t.Fatal(err)
	}
	// Phrases orthogonal to the CV and each other: with no archive mean
	// each spoke's direction is its phrase (steer.OwnDir).
	p1 := testutil.Toward(c, 0, 21)
	p2 := orth(testutil.Toward(c, 0, 22), p1)
	a, _, err := e.Core.AddSpoke(ctx, "alice", "AI engineering", p1, p1)
	if err != nil {
		t.Fatal(err)
	}
	b, _, err := e.Core.AddSpoke(ctx, "alice", "data engineering", p2, p2)
	if err != nil {
		t.Fatal(err)
	}
	check := func(what string, w1, w2 float64) {
		t.Helper()
		if base := storedBase(t, e, p.SubID); !near(vec.Dot(base, c), 1) {
			t.Fatalf("%s: base·cv = %v, the base must stay the CV", what, vec.Dot(base, c))
		}
		row, _ := indexRow(t, e, p.SubID)
		if !near(vec.Dot(row.Vec, c), 1) || !near(vec.Dot(row.Vec, p1), w1) || !near(vec.Dot(row.Vec, p2), w2) {
			t.Fatalf("%s: row·cv %v row·p1 %v (want %v) row·p2 %v (want %v)", what,
				vec.Dot(row.Vec, c), vec.Dot(row.Vec, p1), w1, vec.Dot(row.Vec, p2), w2)
		}
	}
	// Weight 0 (new spokes), stretch .5 and a target role: nothing moves.
	if _, _, err := e.Core.PatchProfile(ctx, "alice", core.ProfileInput{Stretch: ptr(0.5), TargetRole: ptr("Acme Corp")}); err != nil {
		t.Fatal(err)
	}
	check("no weighted phrase", 0, 0)
	w := map[string]float64{a.ID: 0.25, b.ID: -0.1}
	if _, _, err := e.Core.PatchProfile(ctx, "alice", core.ProfileInput{Weights: w}); err != nil {
		t.Fatal(err)
	}
	check("stretch .5", 0.25*1.5, -0.1*1.5)
	if _, _, err := e.Core.PatchProfile(ctx, "alice", core.ProfileInput{Stretch: ptr(0.0)}); err != nil {
		t.Fatal(err)
	}
	check("stretch 0", 0.25, -0.1)
	if _, _, err := e.Core.PatchProfile(ctx, "alice", core.ProfileInput{Stretch: ptr(1.0)}); err != nil {
		t.Fatal(err)
	}
	check("stretch 1", 0.5, -0.2)
	if err := e.Core.DeleteSpoke(ctx, "alice", a.ID); err != nil {
		t.Fatal(err)
	}
	check("after delete", 0, -0.2)
}

// A base stored when Stretch still blended a target role becomes the CV on
// the next write (the owner's clear goes through PatchProfile).
func TestOldTargetBlendIsReplacedByTheCV(t *testing.T) {
	e := testutil.New()
	c := cvVector(e)
	p, err := e.Core.UploadCV(ctx, "alice", cvTex)
	if err != nil {
		t.Fatal(err)
	}
	old := orth(testutil.Toward(c, 0.5, 31), testutil.RandUnit(5))
	if err := e.Blob.Put(ctx, "subs/"+p.SubID+"/base.f32", vec.EncodeF32(old)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.Core.PatchProfile(ctx, "alice", core.ProfileInput{TargetRole: ptr("")}); err != nil {
		t.Fatal(err)
	}
	if base := storedBase(t, e, p.SubID); !near(vec.Dot(base, c), 1) {
		t.Fatalf("base·cv = %v", vec.Dot(base, c))
	}
}

// The CV parser's guess no longer becomes target_role (it once took the
// owner's employer): an upload leaves it empty and the base is the CV.
func TestUploadCVLeavesTargetRoleEmpty(t *testing.T) {
	e := testutil.New()
	c := cvVector(e)
	role := "Graduate Software Engineer"
	e.Parser.Default.TargetRole = &role
	p, err := e.Core.UploadCV(ctx, "alice", cvTex)
	if err != nil || p.TargetRole != "" {
		t.Fatalf("%q %v", p.TargetRole, err)
	}
	if base := storedBase(t, e, p.SubID); !near(vec.Dot(base, c), 1) {
		t.Fatalf("base·cv = %v", vec.Dot(base, c))
	}
}

func orth(v, u []float64) []float64 {
	x := vec.Dot(v, u)
	out := make([]float64, len(v))
	for i := range v {
		out[i] = v[i] - x*u[i]
	}
	n, _ := vec.Normalize(out)
	return n
}

// A base blended toward a target role before 2026-12-03 is rewritten to
// the CV at start (MigrateSpokes), once; a CV base is left alone.
func TestStartupRewritesABlendedBase(t *testing.T) {
	e := testutil.New()
	c := cvVector(e)
	p, err := e.Core.UploadCV(ctx, "alice", cvTex)
	if err != nil {
		t.Fatal(err)
	}
	if n, err := e.Core.MigrateSpokes(ctx); err != nil || n != 0 {
		t.Fatalf("CV base rewritten: %d %v", n, err)
	}
	old := orth(testutil.Toward(c, 0.5, 31), testutil.RandUnit(5))
	if err := e.Blob.Put(ctx, "subs/"+p.SubID+"/base.f32", vec.EncodeF32(old)); err != nil {
		t.Fatal(err)
	}
	if n, err := e.Core.MigrateSpokes(ctx); err != nil || n != 1 {
		t.Fatalf("blended base: %d %v", n, err)
	}
	if base := storedBase(t, e, p.SubID); !near(vec.Dot(base, c), 1) {
		t.Fatalf("base·cv = %v", vec.Dot(base, c))
	}
	if n, _ := e.Core.MigrateSpokes(ctx); n != 0 {
		t.Fatalf("rewrote again: %d", n)
	}
}
