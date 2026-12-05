package core_test

import (
	"context"
	"fmt"
	"math"
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	"cloud.google.com/go/firestore"
	"cloud.google.com/go/storage"

	"github.com/esharif20/wavelength/services/api/internal/blob"
	"github.com/esharif20/wavelength/services/api/internal/core"
	"github.com/esharif20/wavelength/services/api/internal/search"
	"github.com/esharif20/wavelength/services/api/internal/steer"
	"github.com/esharif20/wavelength/services/api/internal/store"
	"github.com/esharif20/wavelength/services/api/internal/verdict"
	"github.com/esharif20/wavelength/services/api/internal/vec"
)

// TestRadarEvalLive replays the last 14 days of the live archive against
// one profile (RADAR_EVAL_UID) and sweeps each dial from -0.6 to 0.6 in
// steps of 0.1, the others at the profile's weights, under the old maths
// (one steered vector, a bar recalibrated on every move, a top-8 cut) and
// radar v2 (additive dials, the CV match's bar, SelectPicks). It prints a
// markdown table for .tsf/review/radar-v2/eval.md. Read-only.
// RADAR_EVAL_BUCKET, RADAR_EVAL_PROJECT, RADAR_EVAL_UID, RADAR_EVAL_RADAR
// (the radars directory).
func TestRadarEvalLive(t *testing.T) {
	bucket, project, uid, radar := os.Getenv("RADAR_EVAL_BUCKET"), os.Getenv("RADAR_EVAL_PROJECT"), os.Getenv("RADAR_EVAL_UID"), os.Getenv("RADAR_EVAL_RADAR")
	if bucket == "" || project == "" || uid == "" || radar == "" {
		t.Skip("RADAR_EVAL_BUCKET, RADAR_EVAL_PROJECT, RADAR_EVAL_UID or RADAR_EVAL_RADAR not set")
	}
	ctx := context.Background()
	gc, err := storage.NewClient(ctx)
	if err != nil {
		t.Fatal(err)
	}
	fs, err := firestore.NewClient(ctx, project)
	if err != nil {
		t.Fatal(err)
	}
	b := gc.Bucket(bucket)
	bs := blob.GCS{Bucket: b, Name: bucket}
	tech, err := steer.LoadRadar(radar+"/tech.json", radar+"/vectors/tech")
	if err != nil {
		t.Fatal(err)
	}
	st := store.Firestore{C: fs}
	v, err := (&search.Profiles{Store: st, Blob: bs, Concepts: tech}).Load(ctx, uid)
	if err != nil {
		t.Fatal(err)
	}
	a := &search.Archive{Blob: bs, Lister: search.GCSLister{Bucket: b}, Now: time.Now}
	all, err := a.Recent(ctx, 14)
	if err != nil {
		t.Fatal(err)
	}
	// The rules as the profile has them (no gate: the old one is gone, and
	// it is the same for both maths).
	vj := verdict.WithGate(v.Sub.Rules, nil)
	var jobs []search.Job
	for _, j := range all {
		if j.Lifecycle != "closed" && len(j.Vector) == vec.Dim && !search.JunkTitle(j.Title) && vj.Judge(j.VerdictJob()).Show {
			jobs = append(jobs, j)
		}
	}
	sample := make([][]float64, 0, 4000)
	for i := 0; i < len(all); i += max(1, len(all)/4000) {
		if len(all[i].Vector) == vec.Dim {
			sample = append(sample, all[i].Vector)
		}
	}
	add := v.Set.WithStats(v.Set.Stats(sample))
	const k, n = core.DefaultProfilePickK, 8
	kth := func(xs []float64) float64 {
		s := append([]float64(nil), xs...)
		sort.Sort(sort.Reverse(sort.Float64Slice(s)))
		return s[min(k, len(s))-1]
	}
	// The fixed bar of v2: the k-th best CV match.
	cvs := make([]float64, len(jobs))
	for i, j := range jobs {
		u, _ := vec.Normalize(v.Base)
		cvs[i] = vec.Dot(j.Vector, u)
	}
	barV2 := kth(cvs)
	labels := map[string]string{}
	if apps, err := st.ListApplications(ctx, uid); err == nil {
		for _, ap := range apps {
			labels[ap.EventID] = ap.State
		}
	}

	type state struct {
		picks    map[string]string // id → top dial ("cv" when none added)
		above    int
		reserved map[string]bool // v2: picks that hold a dial's reserved slot
	}
	topDial := func(parts map[string]float64) string {
		best, id := 0.0, "cv"
		for k, x := range parts {
			if k != "base" && x > best {
				best, id = x, k
			}
		}
		return id
	}
	oldAt := func(w map[string]float64) state {
		sc := make([]float64, len(jobs))
		parts := make([]map[string]float64, len(jobs))
		for i, j := range jobs {
			sc[i], parts[i] = v.Set.Explain(j.Vector, v.Base, w)
		}
		bar := kth(sc) // recalibrated on every move, as before
		idx := make([]int, 0, len(jobs))
		for i := range jobs {
			if sc[i] >= bar {
				idx = append(idx, i)
			}
		}
		sort.Slice(idx, func(x, y int) bool { return sc[idx[x]] > sc[idx[y]] })
		s := state{picks: map[string]string{}, above: len(idx)}
		for _, i := range idx[:min(n, len(idx))] {
			s.picks[jobs[i].EventID] = topDial(parts[i])
		}
		return s
	}
	newAt := func(w map[string]float64, prev map[string]bool) state {
		var cs []core.PickCand
		for _, j := range jobs {
			sc, cv, parts := core.JobScore(add, j.Vector, v.Base, w)
			if core.Above(sc, cv, barV2) {
				cs = append(cs, core.PickCand{ID: j.EventID, Score: sc, CV: cv, Parts: parts})
			}
		}
		s := state{picks: map[string]string{}, above: len(cs), reserved: map[string]bool{}}
		for _, i := range core.SelectPicks(cs, n, w, prev) {
			s.picks[cs[i].ID] = topDial(cs[i].Parts)
		}
		for _, i := range core.ReservedPicks(cs, n, w) {
			s.reserved[cs[i].ID] = true
		}
		return s
	}
	keys := func(m map[string]string) map[string]bool {
		out := map[string]bool{}
		for k := range m {
			out[k] = true
		}
		return out
	}
	type sweep struct {
		collateral, displaced, churn  float64
		reservedLost                  int
		steps                         int
		ledLo, ledZero, ledHi         int
		aboveMin, aboveMax, picksSeen int
	}
	run := func(old bool, d string) sweep {
		s := sweep{aboveMin: math.MaxInt}
		var prev state
		for x := -6; x <= 6; x++ {
			w := map[string]float64{}
			for k, y := range v.Sub.Weights {
				w[k] = y
			}
			w[d] = float64(x) / 10
			var cur state
			if old {
				cur = oldAt(w)
			} else {
				var pv map[string]bool
				if prev.picks != nil {
					pv = keys(prev.picks)
				}
				cur = newAt(w, pv)
			}
			s.aboveMin, s.aboveMax = min(s.aboveMin, cur.above), max(s.aboveMax, cur.above)
			led := 0
			for _, td := range cur.picks {
				if td == d {
					led++
				}
			}
			switch x {
			case -6:
				s.ledLo = led
			case 0:
				s.ledZero = led
			case 6:
				s.ledHi = led
			}
			if prev.picks != nil && x > 0 {
				// A positive move of d: picks led by another dial (or the CV) that left.
				// Another dial's picks that left are the zero-sum fault; CV-led
				// ones giving way to d's jobs are the dial working.
				left, cvLeft, inter := 0, 0, 0
				for id, td := range prev.picks {
					if _, ok := cur.picks[id]; ok {
						inter++
					} else if td == "cv" {
						cvLeft++
					} else if td != d {
						left++
						if prev.reserved[id] {
							s.reservedLost++
						}
						if os.Getenv("RADAR_EVAL_WHY") != "" && !old {
							t.Logf("%s %+.1f: %s (led by %s, reserved %v) left", d, float64(x)/10, id, td, prev.reserved[id])
						}
					}
				}
				s.collateral += float64(left) / float64(max(1, len(prev.picks)))
				s.displaced += float64(cvLeft) / float64(max(1, len(prev.picks)))
				union := len(prev.picks) + len(cur.picks) - inter
				s.churn += 1 - float64(inter)/float64(max(1, union))
				s.steps++
			}
			prev = cur
		}
		s.collateral /= float64(max(1, s.steps))
		s.displaced /= float64(max(1, s.steps))
		s.churn /= float64(max(1, s.steps))
		return s
	}
	var out strings.Builder
	fmt.Fprintf(&out, "jobs passing the rules: %d of %d (14 days); v2 bar %.4f (k %d); labels %d\n\n", len(jobs), len(all), barV2, k, len(labels))
	fmt.Fprintf(&out, "| dial | maths | other-dial picks evicted per +0.1 | of them reserved (sweep total) | CV-led picks displaced per +0.1 | churn per +0.1 | picks led by dial at -0.6 / 0 / +0.6 | above bar min-max |\n|---|---|---|---|---|---|---|---|\n")
	ids := v.Set.IDs()
	for _, d := range ids {
		for _, old := range []bool{true, false} {
			s := run(old, d)
			name := "v2"
			if old {
				name = "old"
			}
			res := fmt.Sprint(s.reservedLost)
			if old {
				res = "n/a"
			}
			fmt.Fprintf(&out, "| %s | %s | %.3f | %s | %.3f | %.3f | %d / %d / %d | %d-%d |\n", d, name, s.collateral, res, s.displaced, s.churn, s.ledLo, s.ledZero, s.ledHi, s.aboveMin, s.aboveMax)
		}
	}
	// The owner's case: ML at 0.6, then Frontend from 0 to 0.6, the rest at
	// the profile's weights. How many ML-led picks stay?
	at := func(fe float64) map[string]float64 {
		w := map[string]float64{"ml_ai": 0.6, "frontend": fe}
		for k, y := range v.Sub.Weights {
			w[k] = y
		}
		return w
	}
	mlKept := func(a, b map[string]string) string {
		n, kept := 0, 0
		for id, td := range a {
			if td == "ml_ai" {
				n++
				if _, ok := b[id]; ok {
					kept++
				}
			}
		}
		return fmt.Sprintf("%d of %d", kept, n)
	}
	o0, o1 := oldAt(at(0)), oldAt(at(0.6))
	n0 := newAt(at(0), nil)
	n1 := newAt(at(0.6), keys(n0.picks))
	fmt.Fprintf(&out, "\nOwner's case (ML 0.6, Frontend 0 to 0.6): ML-led picks kept: old %s; v2 %s\n", mlKept(o0.picks, o1.picks), mlKept(n0.picks, n1.picks))
	// Precision@8 against the profile's keep/skip labels, at its weights.
	p8 := func(picks map[string]string) string {
		kept, judged := 0, 0
		for id := range picks {
			switch labels[id] {
			case "shortlist", "applied", "interview", "offer":
				kept++
				judged++
			case "skipped":
				judged++
			}
		}
		if judged == 0 {
			return "not measured (no labelled picks)"
		}
		return fmt.Sprintf("%d of %d labelled picks kept", kept, judged)
	}
	fmt.Fprintf(&out, "\nP@8 at the profile's weights: old %s; v2 %s\n", p8(oldAt(v.Sub.Weights).picks), p8(newAt(v.Sub.Weights, nil).picks))
	fmt.Fprintf(&out, "profile weights: %v\n", v.Sub.Weights)
	t.Log("\n" + out.String())
	if p := os.Getenv("RADAR_EVAL_OUT"); p != "" {
		if err := os.WriteFile(p, []byte(out.String()), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}
