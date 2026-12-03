package fill

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/search"
	"github.com/esharif20/wavelength/services/api/internal/testutil"
)

// JR-43 replay: a fixed fictional CV with no target role, filled before
// and after the upload infers one ("Graduate Software Engineer"). With the
// default stretch 0 the target does not enter the profile vector
// (core.MixBase), so the top 20 and the counts must be identical; with a
// stretch set, the inferred role now takes effect where before the stats
// said stretch_ignored. Run with -v to print the lists.
func TestReplayJR43InferredTargetRole(t *testing.T) {
	ctx := context.Background()
	run := func(target *string, stretch float64) (Result, string) {
		e := testutil.New()
		e.Parser.Default.TargetRole = target
		if _, err := e.Core.UploadCV(ctx, "alice", "\\begin{document}x\\end{document}"); err != nil {
			t.Fatal(err)
		}
		p, _ := e.Store.GetProfile(ctx, "alice")
		p.Stretch = stretch
		if err := e.Store.PutProfile(ctx, p); err != nil {
			t.Fatal(err)
		}
		ps := &search.Profiles{Store: e.Store, Blob: e.Blob, Concepts: testutil.Concepts()}
		v, err := ps.Load(ctx, "alice")
		if err != nil {
			t.Fatal(err)
		}
		a := &search.Archive{Blob: e.Blob, Lister: search.MemLister{Mem: e.Blob}, Now: e.Clock.Now}
		for i := 0; i < 40; i++ {
			j := search.Job{EventID: fmt.Sprintf("j%02d", i), Title: fmt.Sprintf("Graduate Engineer %02d", i),
				Company: search.Company{Name: fmt.Sprintf("Fictional %02d", i)}, Lifecycle: "opened",
				Vector:      testutil.Toward(v.Vector, 0.99-float64(i)*0.01, uint64(i+1)),
				Attrs:       map[string]string{"country": "GB", "seniority": "grad", "field": "software"},
				PublishedAt: e.Clock.Now().AddDate(0, 0, -2).Format(time.RFC3339)}
			if err := a.Put(ctx, j); err != nil {
				t.Fatal(err)
			}
		}
		f := &Filler{Profiles: ps, Archive: a, Core: e.Core, Now: e.Clock.Now}
		r, err := f.Run(ctx, "alice", false)
		if err != nil {
			t.Fatal(err)
		}
		p, _ = e.Store.GetProfile(ctx, "alice")
		return r, p.TargetRole
	}
	role := "Graduate Software Engineer"
	before, tb := run(nil, 0)
	after, ta := run(&role, 0)
	if tb != "" || ta != role {
		t.Fatalf("target before %q after %q", tb, ta)
	}
	if ids(before.Picks) != ids(after.Picks) || before.Stats.AboveBar != after.Stats.AboveBar || before.Stats.Picked != after.Stats.Picked {
		t.Fatalf("stretch 0 changed the fill:\nbefore %s %+v\nafter  %s %+v", ids(before.Picks), before.Stats, ids(after.Picks), after.Stats)
	}
	sb, _ := run(nil, 0.4)
	sa, _ := run(&role, 0.4)
	if !sb.Stats.StretchIgnored || sa.Stats.StretchIgnored {
		t.Fatalf("stretch_ignored before %v after %v", sb.Stats.StretchIgnored, sa.Stats.StretchIgnored)
	}
	same := 0
	for i := range sb.Picks {
		if i < len(sa.Picks) && sb.Picks[i].EventID == sa.Picks[i].EventID {
			same++
		}
	}
	t.Logf("target_role: %q -> %q", tb, ta)
	t.Logf("stretch 0: top %d identical; open %d passed %d above %d picked %d (both)", len(before.Picks),
		before.Stats.Open, before.Stats.PassedRules, before.Stats.AboveBar, before.Stats.Picked)
	t.Logf("stretch 0.4: same position %d/%d; above bar %d -> %d; before %s", same, len(sb.Picks), sb.Stats.AboveBar, sa.Stats.AboveBar, strings.Join(strings.Split(ids(sb.Picks), ",")[:5], ","))
	t.Logf("stretch 0.4 after: %s", strings.Join(strings.Split(ids(sa.Picks), ",")[:min(5, len(sa.Picks))], ","))
}
