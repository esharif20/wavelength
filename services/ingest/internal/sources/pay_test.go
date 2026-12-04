package sources

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/esharif20/wavelength/services/ingest/internal/jobs"
)

func TestLeverPayInterval(t *testing.T) {
	body := `[{"id":"a","text":"Barista","salaryRange":{"min":12.5,"max":14,"currency":"GBP","interval":"per-hour-wage"},"createdAt":0},
	{"id":"b","text":"Engineer","salaryRange":{"min":40000,"max":50000,"currency":"GBP","interval":"per-year-salary"},"createdAt":0},
	{"id":"c","text":"Intern","salaryRange":{"min":2000,"max":2000,"currency":"GBP","interval":"per-month-salary"},"createdAt":0},
	{"id":"d","text":"Gift","salaryRange":{"min":500,"max":500,"currency":"GBP","interval":"one-time"},"createdAt":0}]`
	ps, err := parseLever(strings.NewReader(body), Source{ID: "lever:x", Slug: "x"})
	if err != nil {
		t.Fatal(err)
	}
	want := []struct {
		period   string
		annualLo float64
	}{{"hour", 12.5 * 1950}, {"year", 40000}, {"month", 24000}}
	for i, w := range want {
		s := ps[i].Salary
		if s == nil || *s.Period != w.period || *s.AnnualMin != w.annualLo || s.Layer != jobs.PayStructured || s.Source != "lever.salaryRange" {
			t.Errorf("%d: %+v", i, s)
		}
	}
	if m := ps[2].Salary.Max; m == nil || *m != 2000 {
		t.Errorf("a single figure keeps max = min: %v", m)
	}
	if ps[3].Salary != nil {
		t.Errorf("one-time pay is not salary: %+v", ps[3].Salary)
	}
}

func TestGreenhousePayTransparency(t *testing.T) {
	body := `{"jobs":[{"id":1,"title":"Analyst","pay_input_ranges":[
	  {"min_cents":9000000,"max_cents":12000000,"currency_type":"USD","title":"US","blurb":""},
	  {"min_cents":4500000,"max_cents":5500000,"currency_type":"GBP","title":"London","blurb":""}]},
	  {"id":2,"title":"Support","pay_input_ranges":[{"min_cents":1800,"max_cents":2200,"currency_type":"GBP","title":"Hourly rate","blurb":""}]},
	  {"id":3,"title":"None","pay_input_ranges":[]}]}`
	ps, err := parseGreenhouse(strings.NewReader(body), Source{ID: "greenhouse:x", Slug: "x"})
	if err != nil {
		t.Fatal(err)
	}
	if s := ps[0].Salary; s == nil || *s.Currency != "GBP" || *s.Min != 45000 || *s.Max != 55000 || s.Source != "greenhouse.pay_input_ranges" {
		t.Errorf("GBP range: %+v", s)
	}
	if s := ps[1].Salary; s == nil || *s.Period != "hour" || *s.Min != 18 {
		t.Errorf("hourly: %+v", s)
	}
	if ps[2].Salary != nil {
		t.Errorf("empty ranges: %+v", ps[2].Salary)
	}
}

func TestAshbyCompensationTiers(t *testing.T) {
	body := `{"jobs":[{"id":"a","title":"Engineer","isListed":true,"compensation":{
	  "compensationTiers":[
	    {"title":"US","components":[{"compensationType":"Salary","interval":"1 YEAR","currencyCode":"USD","minValue":150000,"maxValue":200000}]},
	    {"title":"UK","components":[
	      {"compensationType":"EquityPercentage","interval":"NONE","minValue":0.1,"maxValue":0.2},
	      {"compensationType":"Bonus","interval":"1 YEAR","currencyCode":"GBP","minValue":5000,"maxValue":5000},
	      {"compensationType":"Salary","interval":"1 YEAR","currencyCode":"GBP","minValue":70000,"maxValue":90000}]}],
	  "summaryComponents":[]}},
	  {"id":"b","title":"Contractor","isListed":true,"compensation":{"compensationTiers":[],
	  "summaryComponents":[{"compensationType":"Salary","interval":"1 HOUR","currencyCode":"EUR","minValue":50,"maxValue":60}]}}]}`
	ps, err := parseAshby(strings.NewReader(body), Source{ID: "ashby:x", Slug: "x"})
	if err != nil {
		t.Fatal(err)
	}
	if s := ps[0].Salary; s == nil || *s.Currency != "GBP" || *s.Min != 70000 || !s.Variable || *s.Period != "year" {
		t.Errorf("UK tier: %+v", s)
	}
	if s := ps[1].Salary; s == nil || *s.Period != "hour" || *s.AnnualMax != 60*1950 {
		t.Errorf("summary: %+v", s)
	}
}

func TestBaseSalary(t *testing.T) {
	cases := []struct {
		raw         string
		lo, hi      float64
		period      string
		undisclosed bool
	}{
		{raw: `{"@type":"MonetaryAmount","currency":"GBP","value":{"@type":"QuantitativeValue","minValue":30000,"maxValue":35000,"unitText":"YEAR"}}`, lo: 30000, hi: 35000, period: "year"},
		{raw: `{"currency":"GBP","value":{"value":"15.50","unitText":"HOUR"}}`, lo: 15.5, period: "hour"},
		{raw: `{"currency":"GBP","value":32000,"unitText":"YEAR"}`, lo: 32000, period: "year"},
		{raw: `{"currency":"GBP","value":"Competitive"}`, undisclosed: true},
		{raw: `"Competitive"`, undisclosed: true},
	}
	for _, c := range cases {
		s, und := BaseSalary(json.RawMessage(c.raw))
		if und != c.undisclosed {
			t.Errorf("%s: undisclosed %v", c.raw, und)
		}
		if c.undisclosed {
			if s != nil {
				t.Errorf("%s: %+v", c.raw, s)
			}
			continue
		}
		if s == nil || *s.Min != c.lo || (c.hi == 0) != (s.Max == nil) || (s.Max != nil && *s.Max != c.hi) || *s.Period != c.period || s.Source != "jsonld.baseSalary" {
			t.Errorf("%s: %+v", c.raw, s)
		}
	}
}
