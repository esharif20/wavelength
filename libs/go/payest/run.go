package payest

import "strings"

// Job is one job as a batch run sees it.
type Job struct {
	ID     string
	Vec    []float64
	Group  Group
	Closed bool
	// Pay is the job's stated pay, nil when it states none.
	Pay *Stated
}

// Stated is stated pay as archived: either bound may be missing.
type Stated struct {
	Min      *float64 `json:"min"`
	Max      *float64 `json:"max"`
	Currency string   `json:"currency"`
	Period   string   `json:"period"` // year|month|week|day|hour, "" for yearly
}

// Report counts what a run did.
type Report struct {
	Jobs, Open, Stated, KNN, ASHE, None int
	ByConfidence                        map[string]int `json:"by_confidence"`
}

// Plausible yearly pay for the pool, in any of its currencies. Outside
// these a yearly figure is a misread (an hourly rate or a total stored
// without its period), and one such point skews a neighbourhood.
const (
	MinAnnual = 8000
	MaxAnnual = 1500000
)

var perYear = map[string]float64{"": 1, "year": 1, "month": 12, "week": 52, "day": 260, "hour": 1950}

// Run estimates pay for every open job in js that states none: kNN over
// the open jobs that state plausible pay, then ASHE for UK jobs. A job
// that states pay is never estimated, even when its figure is too odd to
// join the pool. Each ID should appear once.
func Run(js []Job) (map[string]Estimate, Report) {
	rep := Report{ByConfidence: map[string]int{}}
	var pool []Point
	var targets []Job
	for _, j := range js {
		rep.Jobs++
		if j.Closed {
			continue
		}
		rep.Open++
		if j.Pay != nil && (j.Pay.Min != nil || j.Pay.Max != nil) {
			rep.Stated++
			if a, cur, ok := Annual(j.Pay); ok && len(j.Vec) > 0 {
				pool = append(pool, Point{ID: j.ID, Vec: j.Vec, Group: j.Group, Currency: cur, Annual: a})
			}
			continue
		}
		targets = append(targets, j)
	}
	out := map[string]Estimate{}
	for _, t := range targets {
		e, ok := Estimate{}, false
		if cur := CurrencyOf(t.Group.Region); len(t.Vec) > 0 && cur != "" {
			e, ok = KNN(t.Vec, t.Group, cur, pool)
		}
		if !ok && strings.HasPrefix(t.Group.Region, "GB") {
			e, ok = ASHE(t.Group.Field, t.Group.Level)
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
		out[t.ID] = e
	}
	return out, rep
}

// Annual is stated pay as a yearly figure: the middle of its range or its
// one figure, times its period's factor. ok is false when it is not
// plausible yearly pay.
func Annual(p *Stated) (float64, string, bool) {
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
	return y, strings.ToUpper(p.Currency), y >= MinAnnual && y <= MaxAnnual
}

// CurrencyOf is the currency a region's neighbours must state. Other
// regions get no kNN estimate rather than one mixed across currencies.
func CurrencyOf(region string) string {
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
