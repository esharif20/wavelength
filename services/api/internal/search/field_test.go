package search

import (
	"context"
	"encoding/json"
	"os"
	"testing"

	"github.com/esharif20/wavelength/services/api/internal/testutil"
)

// A job ingest left without a field takes its vector's nearest field when
// it is read back; a stored field is kept.
func TestArchiveFillsFieldFromVector(t *testing.T) {
	b, err := os.ReadFile("../../../../libs/go/jobclass/field_centroids.json")
	if err != nil {
		t.Fatal(err)
	}
	var c struct{ Centroids map[string][]float64 }
	if err := json.Unmarshal(b, &c); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	e := testutil.New()
	a := newArchive(e)
	for _, j := range []Job{
		{EventID: "bare", Title: "Team Member", Vector: c.Centroids["ml"]},
		{EventID: "tagged", Title: "Team Member", Vector: c.Centroids["ml"], Attrs: map[string]string{"field": "non_tech"}},
	} {
		if err := a.Put(ctx, j); err != nil {
			t.Fatal(err)
		}
	}
	jobs, err := a.Recent(ctx, RecentDays)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, j := range jobs {
		got[j.EventID] = j.Attrs["field"]
	}
	if got["bare"] != "ml" || got["tagged"] != "non_tech" {
		t.Fatalf("fields %v", got)
	}
	if j := withField(Job{Title: "x"}); j.Attrs != nil {
		t.Fatal("a job with no vector got a field")
	}
}
