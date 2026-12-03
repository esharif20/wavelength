package reqs

import (
	"testing"

	"github.com/esharif20/wavelength/services/ingest/internal/clean"
)

func TestPay(t *testing.T) {
	cases := []struct {
		line        string
		lo, hi      float64 // hi 0: no max
		cur, period string
		none        bool
	}{
		{line: "Salary: £30,000 - £35,000 per annum", lo: 30000, hi: 35000, cur: "GBP", period: "year"},
		{line: "£32k plus benefits", lo: 32000, cur: "GBP"},
		{line: "Pay: £20 per hour", lo: 20, cur: "GBP", period: "hour"},
		{line: "$120,000–$150,000 a year", lo: 120000, hi: 150000, cur: "USD", period: "year"},
		{line: "We raised $40M in our Series B.", none: true},
		{line: "£500 learning budget every year", none: true},
		{line: "Earn £15 cashback", none: true},
	}
	for _, c := range cases {
		p := Pay([]clean.Line{{Text: c.line}})
		if c.none {
			if p != nil {
				t.Errorf("%q: %+v", c.line, *p.Min)
			}
			continue
		}
		if p == nil || *p.Min != c.lo || *p.Currency != c.cur || (c.hi != 0) != (p.Max != nil) || (c.hi != 0 && *p.Max != c.hi) ||
			(c.period != "") != (p.Period != nil) || (p.Period != nil && *p.Period != c.period) {
			t.Errorf("%q: %+v", c.line, p)
		}
	}
}
