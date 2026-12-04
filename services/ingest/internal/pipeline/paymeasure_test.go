//go:build measure

package pipeline

// Pay coverage before and after ingest v2 I1, run by hand:
//
//	PAY_JOBS=jobs.json PAY_BOARDS=greenhouse:stripe,ashby:x go test -tags measure -run TestPayCoverage ./internal/pipeline/
//
// jobs.json is [{id,url,pay}] from the day's archive objects, pay being
// whether the stored job had pay. Each board is fetched once with the new
// parsers and rebuilt; a job counts when its event_id is in jobs.json.

import (
	"context"
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/esharif20/wavelength/services/ingest/internal/fetch"
	"github.com/esharif20/wavelength/services/ingest/internal/jobs"
	"github.com/esharif20/wavelength/services/ingest/internal/sources"
)

var reBoard = regexp.MustCompile(`^https://(?:job-boards|boards)\.greenhouse\.io/([^/]+)/|^https://jobs\.lever\.co/([^/]+)/|^https://jobs\.ashbyhq\.com/([^/]+)/`)

func TestPayCoverage(t *testing.T) {
	b, err := os.ReadFile(os.Getenv("PAY_JOBS"))
	if err != nil {
		t.Skip("PAY_JOBS not set")
	}
	var day []struct {
		ID, URL string
		Pay     bool
	}
	if err := json.Unmarshal(b, &day); err != nil {
		t.Fatal(err)
	}
	before := map[string]bool{}
	boards := map[string]bool{}
	for _, j := range day {
		before[j.ID] = j.Pay
		if m := reBoard.FindStringSubmatch(j.URL); m != nil {
			kinds := []string{sources.Greenhouse, sources.Lever, sources.Ashby}
			for i, k := range kinds {
				if m[i+1] != "" {
					boards[k+":"+m[i+1]] = true
				}
			}
		}
	}
	for _, x := range strings.Split(os.Getenv("PAY_BOARDS"), ",") {
		if x != "" {
			boards[x] = true
		}
	}
	g := fetch.New("wavelength-measure/1.0")
	g.Interval = 2 * time.Second
	var n, had, has int
	layers := map[string]int{}
	gained := map[string]int{}
	lost := 0
	undisclosed := 0
	for k := range boards {
		kind, slug, _ := strings.Cut(k, ":")
		ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
		res, err := sources.Fetch(ctx, g, sources.Board(kind, slug, jobs.Company{ID: slug, Name: slug}), fetch.Validators{}, time.Now())
		cancel()
		if err != nil {
			t.Logf("%s: %v", k, err)
			continue
		}
		matched := 0
		for _, p := range res.Postings {
			e := Build(p, nil, nil)
			old, ok := before[e.EventID]
			if !ok {
				continue
			}
			matched++
			n++
			now := e.Salary != nil
			if old {
				had++
			}
			if now {
				has++
				layers[e.Salary.Layer+"/"+e.Salary.Source]++
				if !old {
					gained[e.Salary.Layer]++
				}
			} else if old {
				lost++
			}
			if e.PayDisclosed != nil && !*e.PayDisclosed {
				undisclosed++
			}
		}
		t.Logf("%s: %d postings, %d in today's archive", k, len(res.Postings), matched)
	}
	pct := func(a int) float64 { return 100 * float64(a) / float64(max(n, 1)) }
	t.Logf("jobs matched: %d; with pay before %d (%.1f%%), after %d (%.1f%%); gained %v; lost %d; undisclosed %d", n, had, pct(had), has, pct(has), gained, lost, undisclosed)
	t.Logf("after by layer/source: %v", layers)
}
