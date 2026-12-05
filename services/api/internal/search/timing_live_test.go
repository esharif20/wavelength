package search

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	"cloud.google.com/go/firestore"
	"cloud.google.com/go/storage"

	"github.com/esharif20/wavelength/services/api/internal/blob"
	"github.com/esharif20/wavelength/services/api/internal/embed"
	"github.com/esharif20/wavelength/services/api/internal/steer"
	"github.com/esharif20/wavelength/services/api/internal/store"
)

// TestSearchTimingLive times Service.Search as the api runs it, against the
// live archive, Firestore (read-only) and the embedder, on distinct
// (uncached) queries in both modes, and logs the p50 of the total and of
// each stage. SEARCH_EVAL_BUCKET, SEARCH_EVAL_EMBED, SEARCH_EVAL_TOKEN as
// for TestSearchEvalLive; TIMING_UID (a profile, e.g. the e2e account) and
// TIMING_RADAR (the radars directory).
func TestSearchTimingLive(t *testing.T) {
	bucket, uid, radar := os.Getenv("SEARCH_EVAL_BUCKET"), os.Getenv("TIMING_UID"), os.Getenv("TIMING_RADAR")
	if bucket == "" || uid == "" {
		t.Skip()
	}
	ctx := context.Background()
	gc, _ := storage.NewClient(ctx)
	fs, err := firestore.NewClient(ctx, "demo1-ff0f7")
	if err != nil {
		t.Fatal(err)
	}
	b := gc.Bucket(bucket)
	bs := blob.GCS{Bucket: b, Name: bucket}
	tech, err := steer.LoadRadar(radar+"/tech.json", radar+"/vectors/tech")
	if err != nil {
		t.Fatal(err)
	}
	a := &Archive{Blob: bs, Lister: GCSLister{Bucket: b}, Now: time.Now}
	ec := &embed.Client{URL: os.Getenv("SEARCH_EVAL_EMBED"), HTTP: &http.Client{Timeout: 60 * time.Second, Transport: bearer{os.Getenv("SEARCH_EVAL_TOKEN")}}}
	s := &Service{Profiles: &Profiles{Store: store.Firestore{C: fs}, Blob: bs, Concepts: tech}, Archive: a, Embed: ec, Concepts: tech}
	rt := []string{"graduate", "junior"}
	// Warm the archive snapshot and the background loads, as a running api has.
	if _, err := s.Search(ctx, uid, Query{Text: "warm up", RoleTypes: &rt}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(20 * time.Second)
	_, _ = s.Search(ctx, uid, Query{Text: "warm up two", RoleTypes: &rt})
	qs := []string{"golang developer", "devops engineer", "quant analyst", "ios developer", "security engineer", "ux designer", "ai engineer", "data analyst", "backend engineer"}
	for _, all := range []bool{false, true} {
		var tot []float64
		stages := map[string][]float64{}
		for _, q := range qs {
			t0 := time.Now()
			res, err := s.Search(ctx, uid, Query{Text: q + fmt.Sprintf(" %v", all), RoleTypes: &rt, All: all})
			if err != nil {
				t.Fatal(err)
			}
			tot = append(tot, float64(time.Since(t0).Microseconds())/1000)
			for _, st := range res.Stages {
				stages[st.Name] = append(stages[st.Name], st.Ms)
			}
		}
		med := func(xs []float64) float64 {
			s := append([]float64(nil), xs...)
			sort.Float64s(s)
			return s[(len(s)-1)/2]
		}
		var parts []string
		for _, n := range []string{"profile", "archive", "lexicon", "embed", "setup", "judge", "bar", "collect", "sort"} {
			parts = append(parts, fmt.Sprintf("%s %.0f", n, med(stages[n])))
		}
		t.Logf("all=%v p50 total %.0f ms; stage p50s: %s", all, med(tot), strings.Join(parts, ", "))
	}
}
