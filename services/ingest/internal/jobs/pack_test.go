package jobs

import (
	"compress/gzip"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"testing"

	"github.com/esharif20/wavelength/services/ingest/internal/geo"
)

// TestPackLocations re-parses the location lines of a day's pack (WL_PACK=path to jobs/vectors/DAY.pack.json.gz)
// and prints the before/after counts used in the ingest-quality report. It is skipped without WL_PACK.
func TestPackLocations(t *testing.T) {
	path := os.Getenv("WL_PACK")
	if path == "" {
		t.Skip("WL_PACK not set")
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	zr, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	var raw struct {
		Jobs []struct {
			Attrs struct {
				Country  string `json:"country"`
				Field    string `json:"field"`
				RoleType string `json:"role_type"`
			} `json:"attrs"`
			Location struct {
				City string `json:"city"`
				Raw  string `json:"raw"`
			} `json:"location"`
		} `json:"jobs"`
	}
	if err := json.NewDecoder(zr).Decode(&raw); err != nil {
		t.Fatal(err)
	}
	var beforeBad, afterBad, beforeNoCity, afterNoCity, beforeNoCountry, afterNoCountry int
	bad := map[string]int{}
	lost := map[string]int{}
	for _, j := range raw.Jobs {
		if j.Location.City != "" && len(geo.Cities(j.Location.City)) == 0 {
			beforeBad++
			bad[j.Location.City]++
		}
		if j.Location.City == "" {
			beforeNoCity++
		}
		if j.Attrs.Country == "" {
			beforeNoCountry++
		}
		l := ParseLocation(j.Location.Raw)
		if l.City == nil && j.Location.City != "" && len(geo.Cities(j.Location.City)) > 0 {
			lost[j.Location.Raw]++
		}
		switch {
		case l.City == nil:
			afterNoCity++
		case len(geo.Cities(*l.City)) == 0:
			afterBad++
		}
		if l.Country == nil {
			afterNoCountry++
		}
	}
	type kv struct {
		k string
		v int
	}
	var top []kv
	for k, v := range bad {
		top = append(top, kv{k, v})
	}
	sort.Slice(top, func(i, j int) bool { return top[i].v > top[j].v })
	if len(top) > 12 {
		top = top[:12]
	}
	var lo []kv
	for k, v := range lost {
		lo = append(lo, kv{k, v})
	}
	sort.Slice(lo, func(i, j int) bool { return lo[i].v > lo[j].v })
	if len(lo) > 25 {
		lo = lo[:25]
	}
	fmt.Println("lost a real city:", lo)
	fmt.Printf("jobs %d\nnon-place cities: before %d after %d\nno city: before %d after %d\nno country: before %d after %d\nbefore top non-places: %v\n",
		len(raw.Jobs), beforeBad, afterBad, beforeNoCity, afterNoCity, beforeNoCountry, afterNoCountry, top)
}
