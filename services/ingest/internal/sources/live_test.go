//go:build measure

package sources

// A dry run of the new sources against their live sites, by hand:
//
//	go test -tags measure -run TestLiveSources -v ./internal/sources/
//
// LIVE_ROWS replaces the default rows: "type=slug,type=slug". LIVE_OUT
// names a file for one JSON line per row. Calls are spaced 2 s per host;
// nothing is published.

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/esharif20/wavelength/services/ingest/internal/fetch"
	"github.com/esharif20/wavelength/services/ingest/internal/jobs"
)

func TestLiveSources(t *testing.T) {
	g := fetch.New("wavelength-job-radar/1.0")
	g.Interval = 2 * time.Second
	rows := [][2]string{
		{Ashby, "paddle"}, {Lever, "octoenergy"}, {Ashby, "checkout.com"},
		{Oracle, "jpmc.fa.oraclecloud.com:CX_1001"}, {Amazon, "GBR"},
		{JSONLD, "jobs.bt.com"}, {JSONLD, "careers.justeattakeaway.com"},
	}
	if env := os.Getenv("LIVE_ROWS"); env != "" {
		rows = nil
		for _, r := range strings.Split(env, ",") {
			if k, v, ok := strings.Cut(strings.TrimSpace(r), "="); ok {
				rows = append(rows, [2]string{k, v})
			}
		}
	}
	var out *json.Encoder
	if f := os.Getenv("LIVE_OUT"); f != "" {
		w, err := os.Create(f)
		if err != nil {
			t.Fatal(err)
		}
		defer w.Close()
		out = json.NewEncoder(w)
	}
	type row struct {
		Type, Slug, Err           string
		Postings, GB, AdText, Pay int
		Complete                  bool
		Secs                      int
	}
	for _, b := range rows {
		start := time.Now()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		res, err := Fetch(ctx, g, Board(b[0], b[1], jobs.Company{ID: b[1], Name: b[1]}), fetch.Validators{}, time.Now())
		cancel()
		if err != nil {
			t.Logf("%s:%s: %v", b[0], b[1], err)
			if out != nil {
				out.Encode(row{Type: b[0], Slug: b[1], Err: err.Error(), Secs: int(time.Since(start).Seconds())})
			}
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
		if out != nil {
			out.Encode(row{Type: b[0], Slug: b[1], Postings: len(res.Postings), GB: gb, AdText: html, Pay: pay, Complete: res.Complete, Secs: int(time.Since(start).Seconds())})
		}
		t.Logf("%s:%s: %d postings (GB %d, ad text %d, pay %d), complete=%v, %s", b[0], b[1], len(res.Postings), gb, html, pay, res.Complete, time.Since(start).Round(time.Second))
	}
}
