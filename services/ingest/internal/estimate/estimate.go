// Package estimate runs pay estimation (libs/go/payest) over the archive's
// day packs for the payest command. The api's packer runs the same
// estimation on its schedule (services/api/internal/search/estimates.go);
// this is for runs by hand and measurement.
package estimate

import (
	"encoding/base64"
	"encoding/binary"
	"errors"
	"math"

	"github.com/esharif20/wavelength/libs/go/payest"
	"github.com/esharif20/wavelength/services/ingest/internal/jobs"
)

// Pack is one archive day pack (jobs/vectors/DAY.pack.json.gz, written by
// the api): only the fields estimation reads.
type Pack struct {
	Day  string `json:"day"`
	Jobs []Job  `json:"jobs"`
}

// Job is one archived job.
type Job struct {
	EventID   string            `json:"event_id"`
	Lifecycle string            `json:"lifecycle"`
	Attrs     map[string]string `json:"attrs"`
	Location  struct {
		City string `json:"city"`
	} `json:"location"`
	Pay *payest.Stated `json:"pay"`
	// V is the vector as base64 little-endian float32 (the api's pack).
	V string `json:"v"`
}

// Report counts what a run did.
type Report = payest.Report

// Run estimates pay for every open job in packs without stated pay. A job
// in several packs counts once, from the latest pack given.
func Run(packs []Pack) (map[string]*jobs.Salary, Report) {
	latest := map[string]Job{}
	var order []string
	for _, p := range packs {
		for _, j := range p.Jobs {
			if _, ok := latest[j.EventID]; !ok {
				order = append(order, j.EventID)
			}
			latest[j.EventID] = j
		}
	}
	in := make([]payest.Job, 0, len(order))
	for _, id := range order {
		in = append(in, input(latest[id]))
	}
	est, rep := payest.Run(in)
	out := make(map[string]*jobs.Salary, len(est))
	for id, e := range est {
		s := jobs.NewPay(e.Min, e.Max, e.Currency, "year", jobs.PayEstimated, e.Method)
		if s == nil {
			continue
		}
		s.Confidence, s.N = e.Confidence, e.N
		out[id] = s
	}
	return out, rep
}

func input(j Job) payest.Job {
	vec, _ := decodeVec(j.V)
	return payest.Job{ID: j.EventID, Vec: vec, Closed: j.Lifecycle == "closed", Pay: j.Pay,
		Group: payest.Group{Field: j.Attrs["field"], Level: j.Attrs["seniority"], Region: payest.Region(j.Attrs["country"], j.Location.City)}}
}

func decodeVec(s string) ([]float64, error) {
	if s == "" {
		return nil, nil
	}
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil || len(b)%4 != 0 {
		return nil, errors.New("bad packed vector")
	}
	v := make([]float64, len(b)/4)
	for i := range v {
		v[i] = float64(math.Float32frombits(binary.LittleEndian.Uint32(b[4*i:])))
	}
	return v, nil
}
