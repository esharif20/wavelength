package jobs

import "strings"

// Pay layers, most trusted first.
const (
	PayStructured = "stated_structured"
	PayText       = "stated_text"
	PayEstimated  = "estimated"
)

// Yearly factors. Hours assume a UK full-time week of 37.5 h over 52 weeks;
// days assume 260 working days.
var perYear = map[string]float64{"year": 1, "month": 12, "week": 52, "day": 260, "hour": 1950}

// PeriodOf maps an ATS interval or a period word ("per-hour-wage",
// "1 HOUR", "MONTH", "annual") to year|month|week|day|hour, "" if none.
func PeriodOf(s string) string {
	s = strings.ToLower(s)
	switch {
	case strings.Contains(s, "hour"):
		return "hour"
	case strings.Contains(s, "day") || strings.Contains(s, "daily"):
		return "day"
	case strings.Contains(s, "week"):
		return "week"
	case strings.Contains(s, "month"):
		return "month"
	case strings.Contains(s, "year") || strings.Contains(s, "annual") || strings.Contains(s, "annum"):
		return "year"
	}
	return ""
}

// NewPay builds a pay record from a range; zero or negative bounds read as
// unknown, and Max equal to Min is a single figure, so a Min alone is a
// floor ("from £30k"). It returns nil when neither bound is usable or they
// cross.
func NewPay(min, max float64, currency, period, layer, source string) *Salary {
	s := &Salary{Layer: layer, Source: source}
	if min > 0 {
		s.Min = &min
	}
	if max > 0 {
		s.Max = &max
	}
	if s.Min == nil && s.Max == nil || s.Min != nil && s.Max != nil && *s.Max < *s.Min {
		return nil
	}
	if currency != "" {
		s.Currency = Str(strings.ToUpper(currency))
	}
	if period != "" {
		s.Period = Str(period)
	}
	return s.Annualise()
}

// Annualise fills AnnualMin and AnnualMax from Min, Max and Period, and the
// default confidence for the layer. It returns s for chaining.
func (s *Salary) Annualise() *Salary {
	if s == nil {
		return nil
	}
	f := 1.0
	if s.Period != nil {
		if v, ok := perYear[*s.Period]; ok {
			f = v
		}
	}
	mul := func(p *float64) *float64 {
		if p == nil {
			return nil
		}
		v := *p * f
		return &v
	}
	s.AnnualMin, s.AnnualMax = mul(s.Min), mul(s.Max)
	if s.Confidence == "" {
		switch s.Layer {
		case PayStructured:
			s.Confidence = "high"
		case PayText:
			s.Confidence = "medium"
		}
	}
	return s
}

func Bool(b bool) *bool { return &b }
