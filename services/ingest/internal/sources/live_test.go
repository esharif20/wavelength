//go:build measure

package sources

// A dry run of the new sources against their live sites, by hand:
//
//	go test -tags measure -run TestLiveSources -v ./internal/sources/
//
// Calls are spaced 2 s per host; nothing is written.

import (
	"context"
	"testing"
	"time"

	"github.com/esharif20/wavelength/services/ingest/internal/fetch"
	"github.com/esharif20/wavelength/services/ingest/internal/jobs"
)

func TestLiveSources(t *testing.T) {
	g := fetch.New("wavelength-job-radar/1.0")
	g.Interval = 2 * time.Second
	for _, b := range [][2]string{
		{Ashby, "paddle"}, {Lever, "octoenergy"}, {Ashby, "checkout.com"},
		{Oracle, "jpmc.fa.oraclecloud.com:CX_1001"}, {Amazon, "GBR"},
		{JSONLD, "jobs.bt.com"}, {JSONLD, "careers.justeattakeaway.com"},
	} {
		start := time.Now()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		res, err := Fetch(ctx, g, Board(b[0], b[1], jobs.Company{ID: b[1], Name: b[1]}), fetch.Validators{}, time.Now())
		cancel()
		if err != nil {
			t.Logf("%s:%s: %v", b[0], b[1], err)
			continue
		}
		gb, pay, html := 0, 0, 0
		for _, p := range res.Postings {
			if p.Location.Country != nil && *p.Location.Country == "GB" {
				gb++
			}
			if p.Salary != nil {
				pay++
			}
			if len(p.HTML) > 200 {
				html++
			}
		}
		t.Logf("%s:%s: %d postings (GB %d, ad text %d, pay %d), complete=%v, %s", b[0], b[1], len(res.Postings), gb, html, pay, res.Complete, time.Since(start).Round(time.Second))
	}
}
