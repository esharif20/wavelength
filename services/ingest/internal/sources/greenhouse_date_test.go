package sources

import (
	"strings"
	"testing"

	"github.com/esharif20/wavelength/services/ingest/internal/jobs"
)

// updated_at moves on every edit, so it is not when the job was posted:
// without first_published the posted date is unknown (zero), and loop 1's
// posted -> inbox lag never counts an edit as a new posting.
func TestGreenhouseWithoutFirstPublishedHasNoPostedDate(t *testing.T) {
	body := `{"jobs":[
	 {"id":1,"title":"Graduate Engineer","absolute_url":"https://job-boards.greenhouse.io/x/jobs/1","location":{"name":"London"},"content":"","first_published":"2026-11-20T10:00:00Z","updated_at":"2026-12-02T10:00:00Z"},
	 {"id":2,"title":"Junior Engineer","absolute_url":"https://job-boards.greenhouse.io/x/jobs/2","location":{"name":"London"},"content":"","updated_at":"2026-12-02T10:00:00Z"}]}`
	ps, err := parseGreenhouse(strings.NewReader(body), Board(Greenhouse, "x", jobs.Company{ID: "x", Name: "X"}))
	if err != nil || len(ps) != 2 {
		t.Fatalf("%v %d", err, len(ps))
	}
	if got := ps[0].PublishedAt.Format("2006-01-02"); got != "2026-11-20" {
		t.Errorf("first_published: %s", got)
	}
	if !ps[1].PublishedAt.IsZero() {
		t.Errorf("no first_published should be unknown, got %v (updated_at)", ps[1].PublishedAt)
	}
}
