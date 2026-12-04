// Package payest estimates pay for a job that states none. First choice:
// the job's nearest neighbours by embedding among postings that state pay
// in the same field, level and region. Fallback for UK jobs: ONS ASHE
// annual pay for the field's SOC 2020 occupation. An estimate is always
// labelled (Layer "estimated") and carries what it rests on.
//
// ASHE data: Office for National Statistics, Annual Survey of Hours and
// Earnings 2025 (revised), Table 14.7a. Contains public sector information
// licensed under the Open Government Licence v3.0.
package payest

import (
	_ "embed"
	"encoding/json"
	"math"
	"sort"
	"strings"
)

// Point is a posting with stated pay, annualised, in the pool.
type Point struct {
	ID       string
	Vec      []float64
	Group    Group
	Currency string
	// Annual is the posting's yearly pay: the middle of its range, or its
	// one figure.
	Annual float64
}

// Group is what neighbours must share: comparing a London senior
// engineer's pay with a Berlin intern's says nothing.
type Group struct {
	Field  string // jobclass field: software, data, ml, ...
	Level  string // seniority: intern, grad, junior, mid, senior, "" unknown
	Region string // Region()
}

// Estimate is a pay interval for one job.
type Estimate struct {
	Min, Max, Point float64
	Currency        string
	N               int
	// Confidence is high, medium or low.
	Confidence string
	// Method is "knn" or "ashe"; Source says what it rests on.
	Method, Source string
}

// KNN settings. MinN is the fewest neighbours an estimate may rest on;
// MinSim drops neighbours too far away to say anything about this job.
const (
	K      = 20
	MinN   = 8
	MinSim = 0.6
)

// Region is the estimate's region: London and the rest of the UK pay
// differently enough to keep apart; elsewhere the country is the region.
func Region(country, city string) string {
	if country == "" {
		return ""
	}
	if country == "GB" {
		if strings.EqualFold(strings.TrimSpace(city), "London") {
			return "GB-London"
		}
		return "GB"
	}
	return country
}

// KNN estimates from the K nearest pool postings in t's group and
// currency: the similarity-weighted 20th to 80th percentile of their
// annual pay, with the weighted median as the point. ok is false with
// fewer than MinN neighbours at MinSim or more.
func KNN(vec []float64, g Group, currency string, pool []Point) (Estimate, bool) {
	type nb struct{ sim, pay float64 }
	var nbs []nb
	for _, p := range pool {
		if p.Group != g || p.Currency != currency || p.Annual <= 0 {
			continue
		}
		if s := cosine(vec, p.Vec); s >= MinSim {
			nbs = append(nbs, nb{s, p.Annual})
		}
	}
	if len(nbs) < MinN {
		return Estimate{}, false
	}
	sort.Slice(nbs, func(i, j int) bool { return nbs[i].sim > nbs[j].sim })
	if len(nbs) > K {
		nbs = nbs[:K]
	}
	pays, ws := make([]float64, len(nbs)), make([]float64, len(nbs))
	mean := 0.0
	for i, n := range nbs {
		pays[i], ws[i] = n.pay, n.sim
		mean += n.sim
	}
	mean /= float64(len(nbs))
	conf := "low"
	switch {
	case len(nbs) >= 15 && mean >= 0.8:
		conf = "high"
	case len(nbs) >= 10 && mean >= 0.7:
		conf = "medium"
	}
	return Estimate{
		Min: wpct(pays, ws, 0.2), Max: wpct(pays, ws, 0.8), Point: wpct(pays, ws, 0.5),
		Currency: currency, N: len(nbs), Confidence: conf, Method: "knn",
		Source: "nearest postings with stated pay",
	}, true
}

// wpct is the weighted percentile q of xs: the smallest x whose
// cumulative weight reaches q of the total.
func wpct(xs, ws []float64, q float64) float64 {
	idx := make([]int, len(xs))
	for i := range idx {
		idx[i] = i
	}
	sort.Slice(idx, func(a, b int) bool { return xs[idx[a]] < xs[idx[b]] })
	total := 0.0
	for _, w := range ws {
		total += w
	}
	acc := 0.0
	for _, i := range idx {
		acc += ws[i]
		if acc >= q*total {
			return xs[i]
		}
	}
	return xs[idx[len(idx)-1]]
}

func cosine(a, b []float64) float64 {
	if len(a) != len(b) || len(a) == 0 {
		return 0
	}
	var d, na, nb float64
	for i := range a {
		d += a[i] * b[i]
		na += a[i] * a[i]
		nb += b[i] * b[i]
	}
	if na == 0 || nb == 0 {
		return 0
	}
	return d / math.Sqrt(na*nb)
}

//go:embed ashe2025.json
var asheJSON []byte

type asheRow struct {
	Name                              string
	P10, P20, P25, P30, P50, P70, P80 float64
}

type asheFile struct {
	Source      string                     `json:"source"`
	Year        int                        `json:"year"`
	Occupations map[string]json.RawMessage `json:"occupations"`
}

var ashe = func() map[string]asheRow {
	var f asheFile
	if err := json.Unmarshal(asheJSON, &f); err != nil {
		panic(err)
	}
	out := map[string]asheRow{}
	for code, raw := range f.Occupations {
		var m map[string]any
		if err := json.Unmarshal(raw, &m); err != nil {
			panic(err)
		}
		num := func(k string) float64 { v, _ := m[k].(float64); return v }
		name, _ := m["name"].(string)
		out[code] = asheRow{Name: name, P10: num("p10"), P20: num("p20"), P25: num("p25"), P30: num("p30"), P50: num("p50"), P70: num("p70"), P80: num("p80")}
	}
	return out
}()

// SOC is the SOC 2020 unit group each field's jobs fall in. ML and data
// engineering have no unit group of their own; 2139 (IT professionals
// n.e.c.) holds them.
var SOC = map[string]string{
	"software":          "2134",
	"ml":                "2139",
	"data":              "2139",
	"infra":             "2139",
	"security":          "2135",
	"other_engineering": "2129",
}

// ASHE estimates a UK job's pay from its field's occupation. Graduate,
// intern and junior jobs take the 10th to 30th percentile (all-age
// medians overstate a first job); others the 20th to 80th. A percentile
// ONS suppresses falls back to the occupation's parent group.
func ASHE(field, level string) (Estimate, bool) {
	code, ok := SOC[field]
	if !ok {
		return Estimate{}, false
	}
	lo, mid, hi := func(r asheRow) float64 { return r.P20 }, func(r asheRow) float64 { return r.P50 }, func(r asheRow) float64 { return r.P80 }
	if level == "intern" || level == "grad" || level == "junior" {
		lo, mid, hi = func(r asheRow) float64 { return r.P10 }, func(r asheRow) float64 { return r.P20 }, func(r asheRow) float64 { return r.P30 }
	}
	for c := code; c != ""; c = c[:len(c)-1] {
		r, ok := ashe[c]
		if !ok || lo(r) == 0 || mid(r) == 0 || hi(r) == 0 {
			continue
		}
		return Estimate{Min: lo(r), Max: hi(r), Point: mid(r), Currency: "GBP", Confidence: "low", Method: "ashe",
			Source: "ONS ASHE 2025, SOC 2020 " + c + " " + r.Name + " (Open Government Licence v3.0)"}, true
	}
	return Estimate{}, false
}
