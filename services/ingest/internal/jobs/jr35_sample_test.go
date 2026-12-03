package jobs

import (
	"encoding/json"
	"os"
	"testing"
)

// TestJR35SamplePrecision replays 100 hand-labelled titles from the live
// archive (2026-12-03, UK or remote-UK, a random sample of the jobs either
// classifier calls entry-level CS; titles only, no ads). seniority and field
// are what the old classifier stored; real is the hand label "a real
// entry-level CS role". New seniority: the title, else the stored value
// (with a silent title that was exactly the source hint). New field: the
// title only; the source category is not in the archive, so a title-silent
// job counts as undecided here (only specific categories still decide).
func TestJR35SamplePrecision(t *testing.T) {
	b, err := os.ReadFile("testdata/jr35_sample.json")
	if err != nil {
		t.Fatal(err)
	}
	var rows []struct {
		Title, Seniority, Field string
		Real                    bool
	}
	if err := json.Unmarshal(b, &rows); err != nil {
		t.Fatal(err)
	}
	entry := map[string]bool{"intern": true, "grad": true, "junior": true}
	cs := map[string]bool{FieldSoftware: true, FieldData: true, FieldML: true, FieldSecurity: true, FieldInfra: true}
	var oldPos, oldTP, newPos, newTP, real int
	for _, r := range rows {
		s := titleSeniority(r.Title)
		if s == "" {
			s = r.Seniority
		}
		f := Field(r.Title, "")
		if r.Real {
			real++
		}
		if entry[r.Seniority] && cs[r.Field] {
			oldPos++
			if r.Real {
				oldTP++
			}
		}
		if entry[s] && cs[f] {
			newPos++
			if r.Real {
				newTP++
			} else {
				t.Logf("new false positive: %q (%s, %s)", r.Title, s, f)
			}
		} else if r.Real {
			t.Logf("new miss: %q (%s, %s)", r.Title, s, f)
		}
	}
	before, after := float64(oldTP)/float64(oldPos), float64(newTP)/float64(newPos)
	t.Logf("labelled real %d/%d; before: %d/%d = %.2f precision, recall %d/%d; after: %d/%d = %.2f precision, recall %d/%d",
		real, len(rows), oldTP, oldPos, before, oldTP, real, newTP, newPos, after, newTP, real)
	if len(rows) != 100 || after < 0.75 || after <= before || newTP < oldTP-3 {
		t.Fatalf("precision %.2f -> %.2f, true positives %d -> %d", before, after, oldTP, newTP)
	}
}
