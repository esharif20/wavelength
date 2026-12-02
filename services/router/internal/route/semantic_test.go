package route

import (
	"context"
	"encoding/json"
	"math"
	"math/rand/v2"
	"strconv"
	"testing"

	"github.com/esharif20/wavelength/services/router/internal/snapshot"
)

// writePartitions clusters subs around P random centroids the way the ml
// lane's lab/partitions.py does: radius is the max member angle, and
// min_threshold the lowest member threshold.
func writePartitions(f *fixture, P int) {
	rng := rand.New(rand.NewPCG(7, 8))
	cents := make([][]float32, P)
	for i := range cents {
		cents[i] = randUnit(rng)
	}
	members := map[string][]string{}
	radii := make([]float64, P)
	minTh := make([]float64, P)
	for i := range minTh {
		minTh[i] = 1
	}
	for _, s := range f.subs {
		best, bestSim := 0, float32(-2)
		for i, c := range cents {
			if d := snapshot.Dot(s.vec, c); d > bestSim {
				best, bestSim = i, d
			}
		}
		k := strconv.Itoa(best)
		members[k] = append(members[k], s.id)
		radii[best] = math.Max(radii[best], math.Acos(math.Min(1, float64(bestSim))))
		minTh[best] = math.Min(minTh[best], s.th)
	}
	raw, _ := json.Marshal(map[string]any{
		"version": 1, "P": P, "centroids": cents, "radii_rad": radii, "min_threshold": minTh, "members": members,
	})
	f.st.put(snapshot.PartitionsPath, raw)
}

func TestBoundedIsLossless(t *testing.T) {
	f := newFixture(t, Config{})
	writePartitions(f, 8)
	for i, v := range f.events {
		m, err := f.r.Route(context.Background(), labEvent("e", v, ModeBounded, 0))
		if err != nil {
			t.Fatal(err)
		}
		if *m.RecallVsExact != 1 {
			t.Fatalf("event %d: bounded recall %v", i, *m.RecallVsExact)
		}
		for _, c := range m.Route.Calls {
			if c.Worker != localWorker || c.Role != RolePartition || len(c.Shards) != 1 {
				t.Fatalf("call %+v", c)
			}
		}
	}
}

func TestNearestKFanOutAndRecall(t *testing.T) {
	f := newFixture(t, Config{})
	writePartitions(f, 8)
	lossy := false
	for _, v := range f.events {
		all, err := f.r.Route(context.Background(), labEvent("e", v, ModeNearestK, 8))
		if err != nil {
			t.Fatal(err)
		}
		if *all.RecallVsExact != 1 || len(all.Route.Calls) != 8 {
			t.Fatalf("k=P: recall %v calls %d", *all.RecallVsExact, len(all.Route.Calls))
		}
		one, _ := f.r.Route(context.Background(), labEvent("e", v, ModeNearestK, 1))
		if len(one.Route.Calls) != 1 {
			t.Fatalf("k=1: %d calls", len(one.Route.Calls))
		}
		lossy = lossy || *one.RecallVsExact < 1
	}
	if !lossy {
		t.Fatal("k=1 of 8 never lost a match; the fixture does not exercise nearest-k")
	}
}

func TestPartitionsReloadOnNewIndexVersion(t *testing.T) {
	f := newFixture(t, Config{})
	writePartitions(f, 4)
	ctx := context.Background()
	if _, err := f.r.Route(ctx, labEvent("e", f.events[0], ModeBounded, 0)); err != nil {
		t.Fatal(err)
	}
	first := f.r.parts
	writeIndex(f.st, 2, f.subs)
	if _, err := f.r.Route(ctx, labEvent("e", f.events[0], ModeBounded, 0)); err != nil {
		t.Fatal(err)
	}
	if f.r.parts == first || f.r.partsVersion != 2 {
		t.Fatal("partitions not re-resolved against index v2")
	}
}
