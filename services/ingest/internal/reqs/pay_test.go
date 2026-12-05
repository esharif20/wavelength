package reqs

import (
	"fmt"
	"testing"

	"github.com/esharif20/wavelength/services/ingest/internal/clean"
)

func TestPay(t *testing.T) {
	cases := []struct {
		line        string
		lo, hi      float64 // 0: no bound
		cur, period string
		annualHi    float64 // 0: not checked
		variable    bool
		proRata     bool
		none        bool
		undisclosed bool
	}{
		{line: "Salary: £30,000 - £35,000 per annum", lo: 30000, hi: 35000, cur: "GBP", period: "year"},
		{line: "£32k plus benefits", lo: 32000, hi: 32000, cur: "GBP"},
		{line: "Pay: £20 per hour", lo: 20, hi: 20, cur: "GBP", period: "hour", annualHi: 0},
		{line: "A weekly lunch stipend of $75/£75", none: true},
		{line: "£150 per week towards travel", none: true},
		{line: "£450 per week", lo: 450, hi: 450, cur: "GBP", period: "week"},
		{line: "Day rate £40 a day", none: true},
		{line: "$120,000–$150,000 a year", lo: 120000, hi: 150000, cur: "USD", period: "year"},
		{line: "£30-40k depending on experience", lo: 30000, hi: 40000, cur: "GBP"},
		{line: "Salary up to £40,000", hi: 40000, cur: "GBP"},
		{line: "Salary from £30k", lo: 30000, cur: "GBP"},
		{line: "£30k+ for the right person", lo: 30000, cur: "GBP"},
		{line: "£30k+bonus", lo: 30000, hi: 30000, cur: "GBP", variable: true},
		{line: "£30k + bonus + equity", lo: 30000, hi: 30000, cur: "GBP", variable: true},
		{line: "£28,000 basic, £45,000 OTE", lo: 28000, hi: 28000, cur: "GBP", variable: true},
		{line: "OTE £60,000", lo: 60000, hi: 60000, cur: "GBP", variable: true},
		{line: "£24,000 pro rata (0.6 FTE)", lo: 24000, hi: 24000, cur: "GBP", proRata: true},
		{line: "Day rate: £400-£500", lo: 400, hi: 500, cur: "GBP", period: "day", annualHi: 130000},
		{line: "£450/day outside IR35", lo: 450, hi: 450, cur: "GBP", period: "day"},
		{line: "£2,500 per month", lo: 2500, hi: 2500, cur: "GBP", period: "month", annualHi: 0},
		{line: "EUR 50,000 to 60,000", lo: 50000, hi: 60000, cur: "EUR"},
		{line: "£2,000 sign-on bonus", none: true},
		{line: "We raised $40M in our Series B.", none: true},
		{line: "£500 learning budget every year", none: true},
		{line: "Earn £15 cashback", none: true},
		{line: "45p per mile travel", none: true},
		{line: "Salary: competitive", none: true, undisclosed: true},
		{line: "Competitive salary and benefits", none: true, undisclosed: true},
		{line: "Pay DOE", none: true, undisclosed: true},
		{line: "We are a competitive team", none: true},
	}
	for _, c := range cases {
		r := Pay([]clean.Line{{Text: c.line}})
		p := r.Salary
		if r.Undisclosed != c.undisclosed {
			t.Errorf("%q: undisclosed %v", c.line, r.Undisclosed)
		}
		if c.none {
			if p != nil {
				t.Errorf("%q: %s", c.line, show(p.Min, p.Max))
			}
			continue
		}
		if p == nil {
			t.Errorf("%q: nil", c.line)
			continue
		}
		bad := !eq(p.Min, c.lo) || !eq(p.Max, c.hi) || *p.Currency != c.cur ||
			(c.period != "") != (p.Period != nil) || (p.Period != nil && *p.Period != c.period) ||
			p.Variable != c.variable || p.ProRata != c.proRata || p.Layer != "stated_text"
		if c.annualHi != 0 && !eq(p.AnnualMax, c.annualHi) {
			bad = true
		}
		if bad {
			t.Errorf("%q: %s %v %v var=%v pro=%v %s annual %s", c.line, show(p.Min, p.Max), *p.Currency, p.Period, p.Variable, p.ProRata, p.Layer, show(p.AnnualMin, p.AnnualMax))
		}
	}
}

// The first base figure wins over an earlier OTE-only line.
func TestPayBaseBeatsOTE(t *testing.T) {
	r := Pay([]clean.Line{{Text: "OTE £60k"}, {Text: "Base salary £35,000"}})
	if r.Salary == nil || !eq(r.Salary.Min, 35000) || r.Salary.Variable {
		t.Fatalf("%+v", r.Salary)
	}
}

func TestPayHourAnnualised(t *testing.T) {
	r := Pay([]clean.Line{{Text: "£15 - £18 per hour"}})
	if r.Salary == nil || !eq(r.Salary.AnnualMin, 15*1950) || !eq(r.Salary.AnnualMax, 18*1950) || *r.Salary.Period != "hour" {
		t.Fatalf("%+v", r.Salary)
	}
}

func eq(p *float64, v float64) bool {
	if v == 0 {
		return p == nil
	}
	return p != nil && *p == v
}

func show(a, b *float64) string {
	f := func(p *float64) string {
		if p == nil {
			return "nil"
		}
		return fmt.Sprint(*p)
	}
	return f(a) + "-" + f(b)
}

func TestPayOTEOnlyIsLowConfidence(t *testing.T) {
	r := Pay([]clean.Line{{Text: "£28,000 basic, £45,000 OTE"}})
	if r.Salary == nil || r.Salary.Confidence != "medium" {
		t.Fatalf("base read as OTE: %+v", r.Salary)
	}
	r = Pay([]clean.Line{{Text: "OTE £60,000"}})
	if r.Salary == nil || r.Salary.Confidence != "low" {
		t.Fatalf("%+v", r.Salary)
	}
}
