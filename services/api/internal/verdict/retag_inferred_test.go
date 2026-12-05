package verdict

import "testing"

// Ingest's inferred role type survives the retag while the title states no
// level and the ad asks at most 2 years; otherwise it is dropped with its source.
func TestRetagKeepsInferredRoleType(t *testing.T) {
	attrs := map[string]string{"role_type": "graduate", "level_source": "inferred", "level_evidence": "recent graduates"}
	got := RetagStated("AI Engineer", attrs, nil)
	if got["role_type"] != "graduate" || got["level_source"] != "inferred" || got["level_evidence"] != "recent graduates" {
		t.Fatalf("kept: %v", got)
	}
	two := []Stated{{Kind: "years", Value: "2", Essential: true}}
	if got := RetagStated("AI Engineer", attrs, two); got["role_type"] != "graduate" {
		t.Fatalf("2 years (the cutoff): %v", got)
	}
	five := []Stated{{Kind: "years", Value: "5", Essential: true}}
	if got := RetagStated("AI Engineer", attrs, five); got["role_type"] != "unstated" || got["level_source"] != "" {
		t.Fatalf("5 years: %v", got)
	}
	if got := RetagStated("Senior AI Engineer", attrs, nil); got["role_type"] != "experienced" || got["level_source"] != "" {
		t.Fatalf("senior title: %v", got)
	}
	if got := RetagStated("AI Engineer", map[string]string{"role_type": "unstated"}, nil); got["role_type"] != "unstated" {
		t.Fatalf("no inference: %v", got)
	}
}

// A stored inferred type is dropped when an essential years ask reaches past entry level by its top.
func TestRetagDropsAnInferenceWhoseRangeTopIsPastEntryLevel(t *testing.T) {
	attrs := map[string]string{"role_type": "junior", "level_source": "inferred", "level_evidence": "2 – 4+ years"}
	stated := []Stated{{Kind: "years", Value: "2", Essential: true, Quote: "2 – 4+ years of experience in an implementation role"}}
	if got := RetagStated("Implementation Consultant", attrs, stated); got["role_type"] != "unstated" || got["level_source"] != "" {
		t.Fatalf("%v", got)
	}
	stated[0].Quote = "1+ years of experience in a closing sales role"
	if got := RetagStated("Account Executive", attrs, stated); got["role_type"] != "junior" {
		t.Fatalf("%v", got)
	}
}
