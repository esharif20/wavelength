package core_test

import (
	"math"
	"testing"

	"github.com/esharif20/wavelength/services/api/internal/store"
	"github.com/esharif20/wavelength/services/api/internal/testutil"
	"github.com/esharif20/wavelength/services/api/internal/vec"
)

// Spokes stored with the old contrast direction are rewritten at start
// with steer.OwnDir (e2e-live P0 #4); fresh ones are left.
func TestMigrateSpokes(t *testing.T) {
	e := testutil.New()
	p, err := e.Core.UploadCV(ctx, "alice", cvTex)
	if err != nil {
		t.Fatal(err)
	}
	sub, _ := e.Store.GetSubscription(ctx, p.SubID)
	sub.Spokes = []store.Spoke{{ID: "own:robotics", Label: "robotics", Dir: testutil.RandUnit(8), Phrase: testutil.RandUnit(9)}}
	if err := e.Store.UpdateSubscription(ctx, sub); err != nil {
		t.Fatal(err)
	}
	n, err := e.Core.MigrateSpokes(ctx)
	if err != nil || n != 1 {
		t.Fatalf("migrated %d %v", n, err)
	}
	got, _ := e.Store.GetSubscription(ctx, p.SubID)
	sp := got.Spokes[0]
	base, _, _ := e.Blob.Get(ctx, "subs/"+p.SubID+"/base.f32")
	rows, _ := vec.DecodeF32(base, vec.Dim)
	if sp.DirV != store.SpokeDirV || len(rows) != 1 || math.Abs(vec.Dot(sp.Dir, rows[0])) > 1e-6 || got.IndexVersion <= sub.IndexVersion {
		t.Fatalf("spoke %+v d·base %v index %d->%d", sp.DirV, vec.Dot(sp.Dir, rows[0]), sub.IndexVersion, got.IndexVersion)
	}
	if n, _ := e.Core.MigrateSpokes(ctx); n != 0 {
		t.Fatalf("migrated again: %d", n)
	}
}
