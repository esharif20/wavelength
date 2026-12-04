// Package estimate runs pay estimation over the archive's day packs: the
// jobs that state pay are the pool, every open job that states none gets
// an estimate (libs/go/payest) or nothing. It runs as a batch, apart from
// ingest's polls, and is re-run when the archive or ASHE data change.
package estimate

import (
	"encoding/base64"
	"encoding/binary"
	"errors"
	"math"
	"strings"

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
	Pay *struct {
		Min      *float64 `json:"min"`
		Max      *float64 `json:"max"`
		Currency string   `json:"currency"`
		Period   string   `json:"period"`
	} `json:"pay"`
	// V is the vector as base64 little-endian float32 (the api's pack).
	V string `json:"v"`
}

// Report counts what a run did.
type Report struct {
	Jobs, Open, Stated, KNN, ASHE, None int
	ByConfidence                        map[string]int
}

var perYear = map[string]float64{"": 1, "year": 1, "month": 12, "week": 52, "day": 260, "hour": 1950}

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
	rep := Report{ByConfidence: map[string]int{}}
	var pool []payest.Point
	type target struct {
		j   Job
		vec []float64
		g   payest.Group
	}
	var targets []target
	for _, id := range order {
		j := latest[id]
		rep.Jobs++
		if j.Lifecycle == "closed" {
			continue
		}
		rep.Open++
		vec, err := decodeVec(j.V)
		g := payest.Group{Field: j.Attrs["field"], Level: j.Attrs["seniority"], Region: payest.Region(j.Attrs["country"], j.Location.City)}
		if hasPay(j) {
			// A job that states pay is never estimated, even when its figure
			// is too odd to join the pool.
			rep.Stated++
			if annual, cur, ok := stated(j); ok && err == nil && len(vec) > 0 {
				pool = append(pool, payest.Point{ID: id, Vec: vec, Group: g, Currency: cur, Annual: annual})
			}
			continue
		}
		targets = append(targets, target{j, vec, g})
	}
	out := map[string]*jobs.Salary{}
	for _, t := range targets {
		e, ok := payest.Estimate{}, false
		if len(t.vec) > 0 && t.g.Region != "" {
			e, ok = payest.KNN(t.vec, t.g, currencyOf(t.g.Region), pool)
		}
		if !ok && strings.HasPrefix(t.g.Region, "GB") {
			e, ok = payest.ASHE(t.g.Field, t.g.Level)
		}
		if !ok {
			rep.None++
			continue
		}
		if e.Method == "knn" {
			rep.KNN++
		} else {
			rep.ASHE++
		}
		rep.ByConfidence[e.Confidence]++
		s := jobs.NewPay(e.Min, e.Max, e.Currency, "year", jobs.PayEstimated, e.Method)
		if s == nil {
			continue
		}
		s.Confidence, s.N = e.Confidence, e.N
		if e.Method == "ashe" {
			s.Source = "ashe"
		}
		out[t.j.EventID] = s
	}
	return out, rep
}

func hasPay(j Job) bool { return j.Pay != nil && (j.Pay.Min != nil || j.Pay.Max != nil) }

// stated is a job's stated yearly pay: the middle of its range or its one
// figure, times its period's factor.
func stated(j Job) (float64, string, bool) {
	p := j.Pay
	if p == nil || p.Currency == "" || (p.Min == nil && p.Max == nil) {
		return 0, "", false
	}
	f, ok := perYear[p.Period]
	if !ok {
		return 0, "", false
	}
	var v float64
	switch {
	case p.Min != nil && p.Max != nil:
		v = (*p.Min + *p.Max) / 2
	case p.Min != nil:
		v = *p.Min
	default:
		v = *p.Max
	}
	y := v * f
	// Outside these bounds a yearly figure is a misread (an hourly rate or
	// a total stored without its period), and one such point skews a
	// neighbourhood.
	return y, strings.ToUpper(p.Currency), y >= MinAnnual && y <= MaxAnnual
}

// Plausible yearly pay for the pool, in any of its currencies.
const (
	MinAnnual = 8000
	MaxAnnual = 1500000
)

// currencyOf is the currency a region's neighbours must state. Other
// regions get no kNN estimate rather than one mixed across currencies.
func currencyOf(region string) string {
	switch {
	case strings.HasPrefix(region, "GB"):
		return "GBP"
	case region == "US":
		return "USD"
	case region == "IE", region == "DE", region == "FR", region == "NL", region == "ES", region == "IT", region == "PT", region == "BE", region == "AT", region == "FI":
		return "EUR"
	}
	return ""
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
