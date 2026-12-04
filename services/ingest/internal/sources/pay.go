package sources

import (
	"encoding/json"
	"strings"

	"github.com/esharif20/wavelength/services/ingest/internal/jobs"
)

// payInputRange is one Greenhouse pay transparency range
// (?pay_transparency=true). It has no period field; the title or blurb
// says "hourly" when it is not yearly.
type payInputRange struct {
	MinCents     float64 `json:"min_cents"`
	MaxCents     float64 `json:"max_cents"`
	CurrencyType string  `json:"currency_type"`
	Title        string  `json:"title"`
	Blurb        string  `json:"blurb"`
}

// greenhousePay picks the GBP range when a job lists one per country, else
// the first.
func greenhousePay(rs []payInputRange) *jobs.Salary {
	if len(rs) == 0 {
		return nil
	}
	r := rs[0]
	for _, x := range rs {
		if strings.EqualFold(x.CurrencyType, "GBP") {
			r = x
			break
		}
	}
	per := jobs.PeriodOf(r.Title + " " + r.Blurb)
	return jobs.NewPay(r.MinCents/100, r.MaxCents/100, r.CurrencyType, per, jobs.PayStructured, "greenhouse.pay_input_ranges")
}

// ashbyComponent is one part of an Ashby compensation tier. Only the
// Salary component is base pay; Bonus and EquityPercentage are not.
type ashbyComponent struct {
	CompensationType string   `json:"compensationType"`
	Interval         string   `json:"interval"`
	MinValue         *float64 `json:"minValue"`
	MaxValue         *float64 `json:"maxValue"`
	CurrencyCode     string   `json:"currencyCode"`
}

// ashbyPay reads the Salary component, preferring a GBP tier (tiers are
// per location), and marks pay with a bonus part as variable.
func ashbyPay(tiers [][]ashbyComponent) *jobs.Salary {
	var best *jobs.Salary
	for _, cs := range tiers {
		var s *jobs.Salary
		variable := false
		for _, c := range cs {
			switch c.CompensationType {
			case "Salary":
				if s == nil {
					s = jobs.NewPay(val(c.MinValue), val(c.MaxValue), c.CurrencyCode, jobs.PeriodOf(c.Interval), jobs.PayStructured, "ashby.compensationTiers")
				}
			case "Bonus", "Commission":
				variable = true
			}
		}
		if s == nil {
			continue
		}
		s.Variable = variable
		if best == nil {
			best = s
		}
		if s.Currency != nil && *s.Currency == "GBP" {
			return s
		}
	}
	return best
}

func val(p *float64) float64 {
	if p == nil {
		return 0
	}
	return *p
}

// BaseSalary reads schema.org JobPosting baseSalary: a MonetaryAmount
// whose value is a number or a QuantitativeValue {minValue, maxValue,
// value, unitText}. A string value ("Competitive") is no figure, so it
// returns nil with undisclosed true.
func BaseSalary(raw json.RawMessage) (s *jobs.Salary, undisclosed bool) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, false
	}
	var str string
	if json.Unmarshal(raw, &str) == nil {
		return nil, str != ""
	}
	var m struct {
		Currency string          `json:"currency"`
		Value    json.RawMessage `json:"value"`
		UnitText string          `json:"unitText"`
	}
	if json.Unmarshal(raw, &m) != nil {
		return nil, false
	}
	var n float64
	if json.Unmarshal(m.Value, &n) == nil {
		return jobs.NewPay(n, 0, m.Currency, jobs.PeriodOf(m.UnitText), jobs.PayStructured, "jsonld.baseSalary"), false
	}
	if json.Unmarshal(m.Value, &str) == nil {
		return nil, str != ""
	}
	var q struct {
		MinValue num    `json:"minValue"`
		MaxValue num    `json:"maxValue"`
		Value    num    `json:"value"`
		UnitText string `json:"unitText"`
	}
	if json.Unmarshal(m.Value, &q) != nil {
		return nil, false
	}
	unit := q.UnitText
	if unit == "" {
		unit = m.UnitText
	}
	lo, hi := float64(q.MinValue), float64(q.MaxValue)
	if lo == 0 && hi == 0 {
		lo = float64(q.Value)
	}
	return jobs.NewPay(lo, hi, m.Currency, jobs.PeriodOf(unit), jobs.PayStructured, "jsonld.baseSalary"), false
}

// num reads a JSON number or a numeric string; sites send both.
type num float64

func (n *num) UnmarshalJSON(b []byte) error {
	var f float64
	if json.Unmarshal(b, &f) == nil {
		*n = num(f)
		return nil
	}
	var s string
	if json.Unmarshal(b, &s) == nil {
		if v, ok := parseNum(s); ok {
			*n = num(v)
		}
	}
	return nil
}

func parseNum(s string) (float64, bool) {
	var f float64
	if err := json.Unmarshal([]byte(strings.ReplaceAll(strings.TrimSpace(s), ",", "")), &f); err != nil {
		return 0, false
	}
	return f, true
}
