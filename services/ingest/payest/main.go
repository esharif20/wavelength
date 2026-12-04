// Command payest estimates pay for archived jobs that state none and
// writes the estimates for the api to attach as pay_estimate. Run from
// services/ingest:
//
//	go run ./payest -packs day1.pack.json.gz,day2.pack.json.gz -out est.json.gz
//	go run ./payest -bucket B -days 30 -write   # jobs/pay_estimates.json.gz
//
// Estimates are never stated pay: the output keys them by event_id with
// layer "estimated", and nothing sorts on them unless the reader asks.
package main

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"log"
	"os"
	"strings"
	"time"

	"cloud.google.com/go/storage"

	"github.com/esharif20/wavelength/services/ingest/internal/estimate"
	"github.com/esharif20/wavelength/services/ingest/internal/jobs"
)

// Output is jobs/pay_estimates.json.gz.
type Output struct {
	At        time.Time               `json:"at"`
	Report    estimate.Report         `json:"report"`
	Estimates map[string]*jobs.Salary `json:"estimates"`
	// Attribution is shown wherever an ASHE estimate is.
	Attribution string `json:"attribution"`
}

const attribution = "Contains public sector information from the ONS Annual Survey of Hours and Earnings 2025, licensed under the Open Government Licence v3.0."

func main() {
	packs := flag.String("packs", "", "comma-separated local day packs")
	bucket := flag.String("bucket", "", "GCS bucket with jobs/vectors/DAY.pack.json.gz")
	days := flag.Int("days", 30, "days of packs to read from the bucket")
	out := flag.String("out", "pay_estimates.json.gz", "local output file")
	write := flag.Bool("write", false, "write jobs/pay_estimates.json.gz to the bucket")
	flag.Parse()
	ctx := context.Background()
	var ps []estimate.Pack
	var gcs *storage.Client
	if *bucket != "" {
		var err error
		if gcs, err = storage.NewClient(ctx); err != nil {
			log.Fatal(err)
		}
		defer gcs.Close()
		// Oldest first, so a job's latest pack wins.
		for i := *days - 1; i >= 0; i-- {
			day := time.Now().UTC().AddDate(0, 0, -i).Format("2006-01-02")
			r, err := gcs.Bucket(*bucket).Object("jobs/vectors/" + day + ".pack.json.gz").ReadCompressed(true).NewReader(ctx)
			if errors.Is(err, storage.ErrObjectNotExist) {
				continue
			}
			if err != nil {
				log.Fatal(err)
			}
			p, err := read(r)
			r.Close()
			if err != nil {
				log.Fatalf("%s: %v", day, err)
			}
			ps = append(ps, p)
		}
	}
	for _, f := range strings.Split(*packs, ",") {
		if f == "" {
			continue
		}
		r, err := os.Open(f)
		if err != nil {
			log.Fatal(err)
		}
		p, err := read(r)
		r.Close()
		if err != nil {
			log.Fatalf("%s: %v", f, err)
		}
		ps = append(ps, p)
	}
	est, rep := estimate.Run(ps)
	o := Output{At: time.Now().UTC(), Report: rep, Estimates: est, Attribution: attribution}
	pct := func(n int) float64 { return 100 * float64(n) / float64(max(rep.Open, 1)) }
	log.Printf("open jobs %d: stated pay %d (%.1f%%), estimated %d (knn %d, ashe %d), none %d; stated or estimated %.1f%%; confidence %v",
		rep.Open, rep.Stated, pct(rep.Stated), rep.KNN+rep.ASHE, rep.KNN, rep.ASHE, rep.None, pct(rep.Stated+rep.KNN+rep.ASHE), rep.ByConfidence)
	var w io.WriteCloser
	if *write {
		ow := gcs.Bucket(*bucket).Object("jobs/pay_estimates.json.gz").NewWriter(ctx)
		ow.ContentType, ow.ContentEncoding = "application/json", "gzip"
		w = ow
	} else {
		f, err := os.Create(*out)
		if err != nil {
			log.Fatal(err)
		}
		w = f
	}
	gz := gzip.NewWriter(w)
	if err := json.NewEncoder(gz).Encode(o); err != nil {
		log.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		log.Fatal(err)
	}
	if err := w.Close(); err != nil {
		log.Fatal(err)
	}
}

func read(r io.Reader) (estimate.Pack, error) {
	var p estimate.Pack
	br := io.Reader(r)
	head := make([]byte, 2)
	n, _ := io.ReadFull(r, head)
	br = io.MultiReader(strings.NewReader(string(head[:n])), r)
	if n == 2 && head[0] == 0x1f && head[1] == 0x8b {
		gz, err := gzip.NewReader(br)
		if err != nil {
			return p, err
		}
		defer gz.Close()
		br = gz
	}
	return p, json.NewDecoder(br).Decode(&p)
}
