package families

import (
	"context"
	"os"
	"testing"
	"time"

	"cloud.google.com/go/storage"

	"github.com/esharif20/wavelength/services/api/internal/blob"
	"github.com/esharif20/wavelength/services/api/internal/search"
)

// LIVE_FAMILIES=<bucket> builds the families from the real archive, read
// only and without the model (the counts pick), and logs them. Nothing is
// written: the build is not stored.
func TestLiveFamilies(t *testing.T) {
	bucket := os.Getenv("LIVE_FAMILIES")
	if bucket == "" {
		t.Skip("LIVE_FAMILIES not set")
	}
	ctx := context.Background()
	gcs, err := storage.NewClient(ctx)
	if err != nil {
		t.Fatal(err)
	}
	a := &search.Archive{Blob: blob.GCS{Bucket: gcs.Bucket(bucket), Name: bucket}, Lister: search.GCSLister{Bucket: gcs.Bucket(bucket)}, Now: time.Now}
	t0 := time.Now()
	jobs, err := a.Recent(ctx, Window)
	if err != nil {
		t.Fatal(err)
	}
	t1 := time.Now()
	if os.Getenv("LIVE_FAMILIES_DEBUG") != "" {
		debugClusters(t, jobs)
	}
	set := (&Builder{}).Build(ctx, jobs)
	t.Logf("jobs=%d scan=%v build=%v families=%d", len(jobs), t1.Sub(t0).Round(time.Millisecond), time.Since(t1).Round(time.Millisecond), len(set.Families))
	for _, f := range set.Families {
		var must []string
		for i, m := range f.Must {
			if i == 8 {
				break
			}
			must = append(must, m.Skill)
		}
		t.Logf("%-32s jobs=%4d week=%3d must=%v rising=%v", f.Name, f.Jobs, f.Week, must, f.Rising)
	}
}

func debugClusters(t *testing.T, jobs []search.Job) {
	var js []search.Job
	now := time.Now()
	for _, j := range jobs {
		if j.Lifecycle != "closed" && now.Sub(posted(j)) < Window*24*time.Hour && len(j.Vector) == 384 {
			js = append(js, j)
		}
	}
	t.Logf("open in window with vectors: %d", len(js))
	fields := map[string]int{}
	for _, j := range js {
		fields[j.Attrs["field"]+" / "+j.Attrs["role_type"]]++
	}
	t.Logf("field/role_type: %v", fields)
	for _, centred := range []bool{true} {
		in := js
		if centred {
			in = centre(js)
		}
		gs := kmeans(in, K)
		t.Logf("centred=%v", centred)
		cents := make([][]float64, len(gs))
		for i, g := range gs {
			sum := make([]float64, 384)
			for _, j := range g {
				for d, x := range j.Vector {
					sum[d] += x
				}
			}
			cents[i] = unit(sum)
		}
		for i, g := range gs {
			coh := 0.0
			for _, j := range g {
				coh += dot(j.Vector, cents[i])
			}
			mx := -2.0
			for k := range gs {
				if k != i {
					mx = max(mx, dot(cents[i], cents[k]))
				}
			}
			var ts []string
			for x := 0; x < len(g) && x < 40; x += 5 {
				ts = append(ts, g[x].Title)
			}
			t.Logf("  %-30s n=%5d coh=%.3f nearest=%.3f %q", Name(g, in), len(g), coh/float64(len(g)), mx, ts)
		}
	}
}
