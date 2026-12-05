package reqs

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/esharif20/wavelength/services/ingest/internal/clean"
	"github.com/esharif20/wavelength/services/ingest/internal/jobs"
)

var (
	cur   = `(?:([£$€])|\b(GBP|USD|EUR)\s?)`
	num   = `(\d{1,3}(?:,\d{3})+|\d+(?:\.\d+)?)\s?([kK])?`
	rePay = regexp.MustCompile(cur + num + `(?:\s?(?:-|–|—|to)\s?(?:[£$€]|GBP|USD|EUR)?\s?` + num + `)?(\s?\+)?`)
	rePer = regexp.MustCompile(`(?i)(per (annum|year|month|week|day|hour)|an? (year|month|week|day|hour)|/ ?(year|yr|annum|month|mo|week|wk|day|hour|hr)\b|\bp\.?\s?a\.?\b|\bp/?h\b|\bp/?d\b|day rate|daily rate|hourly rate|annual|hourly|daily|monthly|weekly)`)
	// A line about money that is not pay. Bonus and equity are not here: "£30k
	// + bonus" states base pay, and the bonus only makes it variable.
	reNotPay = regexp.MustCompile(`(?i)(funding|raised|revenue|valuation|series [a-e]|million|billion|\bbn\b|\bm\b|users|customers|budget|allowance|stipend|lunch|meal|referral|learning budget|equipment|per mile|sq\.? ?ft|sqft|commission only|cashback|discount|voucher)`)
	// Words just after an amount that make it not base pay.
	reExtra = regexp.MustCompile(`(?i)^\s*(\w+\s)?(bonus|sign[- ]?on|signing|joining|relocation|commission|equity|in (stock|shares|rsus?))`)
	// Words just before an amount that bound it from one side.
	reUpTo = regexp.MustCompile(`(?i)(up to|upto|max(imum)?( of)?)\s*$`)
	reFrom = regexp.MustCompile(`(?i)(from|starting (at|from)|min(imum)?( of)?|at least|in excess of|over)\s*$`)
	reOTE  = regexp.MustCompile(`(?i)\bOTE\b|on[- ]target earnings`)
	reVar  = regexp.MustCompile(`(?i)\b(bonus|commission|OTE|equity|stock options|share options|rsus?)\b`)
	rePro  = regexp.MustCompile(`(?i)pro[- ]?rata|\bFTE\b|full[- ]time equivalent`)
	// "Competitive", "DOE": the ad speaks of pay without a figure.
	reUndisclosed = regexp.MustCompile(`(?i)\b(competitive|negotiable|market[- ]rate|(depending|dependent|depends) (on|upon) (skills and )?experience|commensurate with experience|attractive (salary|package))\b|\bDOE\b|\bD\.O\.E\b`)
	rePayWord     = regexp.MustCompile(`(?i)\b(salary|pay|compensation|remuneration|package|rate|wage)\b|\bDOE\b`)
)

var currencies = map[string]string{"£": "GBP", "$": "USD", "€": "EUR", "GBP": "GBP", "USD": "USD", "EUR": "EUR"}

// PayRead is what an ad's text says about pay: a stated range, or that pay
// is undisclosed ("competitive", "DOE") with no figure.
type PayRead struct {
	Salary      *jobs.Salary
	Undisclosed bool
}

// Pay reads stated pay from an ad's lines when the source gives no
// structured salary: the first line with a base pay amount and no sign of
// being a funding round or perk. "up to £40k" gives a max only, "from
// £30k" and "£30k+" a min only; an OTE figure is used only when the ad
// states no base. An unlabelled amount reads as yearly only from 10,000
// up; smaller ones need a period ("£20 per hour", "£400 day rate").
// Nothing is estimated.
func Pay(lines []clean.Line) PayRead {
	var out PayRead
	var ote *jobs.Salary
	for _, l := range lines {
		t := l.Text
		if reNotPay.MatchString(t) {
			continue
		}
		ms := rePay.FindAllStringSubmatchIndex(t, -1)
		if len(ms) == 0 {
			if reUndisclosed.MatchString(t) && rePayWord.MatchString(t) {
				out.Undisclosed = true
			}
			continue
		}
		for _, m := range ms {
			s, isOTE := payAt(t, m)
			if s == nil {
				continue
			}
			if isOTE {
				if ote == nil {
					s.Variable, s.Confidence = true, "low"
					ote = s
				}
				continue
			}
			s.Variable = reVar.MatchString(t)
			s.ProRata = rePro.MatchString(t)
			return PayRead{Salary: s}
		}
	}
	if ote != nil {
		return PayRead{Salary: ote}
	}
	return out
}

// payAt reads the match m of rePay in t, or nil when it is not base pay.
func payAt(t string, m []int) (*jobs.Salary, bool) {
	sub := func(i int) string {
		if m[2*i] < 0 {
			return ""
		}
		return t[m[2*i]:m[2*i+1]]
	}
	sym := sub(1) + sub(2)
	lo, hi := amount(sub(3), sub(4)), 0.0
	if sub(5) != "" {
		hi = amount(sub(5), sub(6))
		// "£30-40k": the k carries to the low end.
		if sub(4) == "" && sub(6) != "" && lo < 1000 {
			lo *= 1000
		}
	}
	end := m[1]
	if m[14] >= 0 {
		end = m[14]
	}
	after := t[end:]
	if reExtra.MatchString(after) {
		return nil, false
	}
	before := strings.ToLower(t[max(0, m[0]-24):m[0]])
	isOTE := reOTE.MatchString(before) || reOTE.MatchString(firstWords(after, 1))
	// "£30k+" and "£30k+ DOE" are floors; "£30k + bonus" and "£30k+bonus"
	// are base pay plus extras.
	rest := t[m[1]:]
	plus := sub(7) == "+" && !isLetter(rest)
	period := periodOf(t)
	// A yearly (or unlabelled) figure under 10,000 is not a salary:
	// "£500 learning budget", "$20 lunch".
	if lo <= 0 || (hi != 0 && hi < lo) || ((period == "" || period == "year") && lo < 10000) {
		return nil, false
	}
	// Floors per period: below these a figure is a perk, not pay ("a weekly
	// lunch stipend of $75", 2026-12-05).
	if floor := map[string]float64{"month": 800, "week": 200, "day": 50, "hour": 5}[period]; lo < floor {
		return nil, false
	}
	if hi == 0 {
		switch {
		case reUpTo.MatchString(before):
			lo, hi = 0, lo
		case reFrom.MatchString(before), plus:
		default:
			hi = lo
		}
	}
	return jobs.NewPay(lo, hi, currencies[sym], period, jobs.PayText, "text"), isOTE
}

func isLetter(s string) bool {
	return s != "" && (s[0]|0x20) >= 'a' && (s[0]|0x20) <= 'z'
}

func firstWords(s string, n int) string {
	f := strings.Fields(s)
	if len(f) > n {
		f = f[:n]
	}
	return strings.Join(f, " ")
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
	case strings.Contains(m, "hour") || strings.Contains(m, "hr") || strings.Contains(m, "p/h") || m == "ph":
		return "hour"
	case strings.Contains(m, "day") || strings.Contains(m, "daily") || strings.Contains(m, "p/d") || m == "pd":
		return "day"
	case strings.Contains(m, "week") || strings.Contains(m, "wk"):
		return "week"
	case strings.Contains(m, "month") || strings.Contains(m, "mo"):
		return "month"
	}
	return "year"
}
