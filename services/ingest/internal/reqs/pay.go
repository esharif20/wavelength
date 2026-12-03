package reqs

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/esharif20/wavelength/services/ingest/internal/clean"
	"github.com/esharif20/wavelength/services/ingest/internal/jobs"
)

var (
	money    = `([£$€])\s?(\d{1,3}(?:,\d{3})+|\d+(?:\.\d+)?)\s?(k|K)?`
	rePay    = regexp.MustCompile(money + `(?:\s?(?:-|–|to)\s?(?:[£$€])?\s?(\d{1,3}(?:,\d{3})+|\d+(?:\.\d+)?)\s?(k|K)?)?`)
	rePer    = regexp.MustCompile(`(?i)(per (annum|year|month|week|day|hour)|a (year|month|week|day|hour)|/ ?(year|yr|month|mo|week|day|hour|hr)\b|\bp\.?a\.?\b|annual|hourly|daily|monthly|weekly)`)
	reNotPay = regexp.MustCompile(`(?i)(funding|raised|revenue|valuation|series [a-e]|million|billion|\bbn\b|\bm\b|users|customers|budget|allowance|stipend for|bonus|referral|learning budget|equipment)`)
)

var currencies = map[string]string{"£": "GBP", "$": "USD", "€": "EUR"}

// Pay reads a stated pay range from an ad's lines when the source gives no
// structured salary: the first line with a currency amount and no sign of
// being a funding round or perk. An unlabelled amount reads as yearly only
// from 10,000 up; smaller ones need a period ("£20 per hour"). Nothing is
// estimated.
func Pay(lines []clean.Line) *jobs.Salary {
	for _, l := range lines {
		if reNotPay.MatchString(l.Text) {
			continue
		}
		m := rePay.FindStringSubmatch(l.Text)
		if m == nil {
			continue
		}
		lo := amount(m[2], m[3])
		hi := lo
		if m[4] != "" {
			hi = amount(m[4], m[5])
		}
		period := periodOf(l.Text)
		// A yearly (or unlabelled) figure under 10,000 is not a salary:
		// "£500 learning budget", "$20 lunch".
		if lo <= 0 || hi < lo || ((period == "" || period == "year") && lo < 10000) {
			continue
		}
		cur := currencies[m[1]]
		s := &jobs.Salary{Min: &lo, Currency: &cur}
		if hi != lo {
			s.Max = &hi
		}
		if period != "" {
			s.Period = &period
		}
		return s
	}
	return nil
}

func amount(n, k string) float64 {
	x, err := strconv.ParseFloat(strings.ReplaceAll(n, ",", ""), 64)
	if err != nil {
		return 0
	}
	if k != "" {
		x *= 1000
	}
	return x
}

func periodOf(s string) string {
	m := strings.ToLower(rePer.FindString(s))
	switch {
	case m == "":
		return ""
	case strings.Contains(m, "hour") || strings.Contains(m, "hr"):
		return "hour"
	case strings.Contains(m, "day") || strings.Contains(m, "daily"):
		return "day"
	case strings.Contains(m, "week"):
		return "week"
	case strings.Contains(m, "month") || strings.Contains(m, "mo"):
		return "month"
	}
	return "year"
}
