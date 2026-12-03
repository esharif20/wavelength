package signals

import (
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/esharif20/wavelength/services/ingest/internal/jobs"
)

// Watched is a company someone watches, with the handles the signal
// sources need. A missing handle skips that source for the company.
type Watched struct {
	Company   jobs.Company
	Website   string
	CHNumber  string // Companies House company number
	GitHubOrg string
}

// ---------- names in headlines ----------

// Matcher finds watched companies named in a headline. Names match with
// their own capitals at word boundaries, so "Wise raises" matches the
// company Wise and "a wise move" does not.
type Matcher struct {
	names []struct {
		re *regexp.Regexp
		c  jobs.Company
	}
}

// legal drops a trailing legal suffix and keeps the name's own capitals.
var legal = regexp.MustCompile(`(?i)[\s,]+(ltd|limited|plc|llp|llc|inc|incorporated|gmbh|corp|corporation|co)\.?$`)

func NewMatcher(ws []Watched) *Matcher {
	m := &Matcher{}
	for _, w := range ws {
		seen := map[string]bool{}
		for _, n := range []string{w.Company.Name, legal.ReplaceAllString(w.Company.Name, "")} {
			n = strings.TrimSpace(n)
			if len([]rune(n)) < 3 || seen[n] {
				continue
			}
			seen[n] = true
			re := regexp.MustCompile(`(^|[^\pL\pN])` + regexp.QuoteMeta(n) + `($|[^\pL\pN])`)
			m.names = append(m.names, struct {
				re *regexp.Regexp
				c  jobs.Company
			}{re, w.Company})
		}
	}
	return m
}

func (m *Matcher) Companies(text string) []jobs.Company {
	var out []jobs.Company
	seen := map[string]bool{}
	for _, n := range m.names {
		if !seen[n.c.ID] && n.re.MatchString(text) {
			seen[n.c.ID] = true
			out = append(out, n.c)
		}
	}
	return out
}

// ---------- RSS (Sifted, UKTN) ----------

// Feeds are the news sources, by signal source.
var Feeds = map[string]string{
	SrcSifted: "https://sifted.eu/feed",
	SrcUKTN:   "https://www.uktech.news/feed",
}

type Item struct {
	Title     string
	Link      string
	GUID      string
	Published time.Time
}

func ParseRSS(r io.Reader) ([]Item, error) {
	var doc struct {
		Items []struct {
			Title   string `xml:"title"`
			Link    string `xml:"link"`
			GUID    string `xml:"guid"`
			PubDate string `xml:"pubDate"`
		} `xml:"channel>item"`
	}
	d := xml.NewDecoder(r)
	d.Strict = false
	d.Entity = xml.HTMLEntity
	if err := d.Decode(&doc); err != nil {
		return nil, err
	}
	out := make([]Item, 0, len(doc.Items))
	for _, it := range doc.Items {
		at, err := parseRSSTime(strings.TrimSpace(it.PubDate))
		if err != nil {
			continue
		}
		out = append(out, Item{Title: strings.TrimSpace(it.Title), Link: strings.TrimSpace(it.Link),
			GUID: strings.TrimSpace(it.GUID), Published: at})
	}
	return out, nil
}

func parseRSSTime(s string) (time.Time, error) {
	for _, f := range []string{time.RFC1123Z, time.RFC1123, "Mon, 2 Jan 2006 15:04:05 -0700", "Mon, 2 Jan 2006 15:04:05 MST"} {
		if t, err := time.Parse(f, s); err == nil {
			return t.UTC(), nil
		}
	}
	return time.Time{}, fmt.Errorf("pubDate %q", s)
}

var (
	fundingRe = regexp.MustCompile(`(?i)\b(raises?|raised|raising|secures?|secured|bags?|lands?|closes?|nets?|banks?)\b[^.]*?([$£€]\s?\d|\b\d+(\.\d+)?\s?(m|bn|million|billion)\b|\bseed\b|\bseries [a-f]\b|\bfunding\b|\bround\b|\binvestment\b)` +
		`|(?i)\b(series [a-f]|pre-seed|seed round|funding round)\b|\bvaluation\b`)
	launchRe = regexp.MustCompile(`(?i)\b(launch(es|ed)?|unveils?|unveiled|debuts?|rolls? out|rolled out|introduces?|introduced|goes live)\b`)
)

// Classify reads a headline as funding, launch or neither. Funding wins:
// "raises £5m to launch X" is a funding story.
func Classify(headline string) string {
	switch {
	case fundingRe.MatchString(headline):
		return Funding
	case launchRe.MatchString(headline):
		return Launch
	}
	return ""
}

// RSSSignals are the funding and launch headlines that name a watched
// company.
func RSSSignals(src string, items []Item, m *Matcher) []Signal {
	var out []Signal
	for _, it := range items {
		typ := Classify(it.Title)
		if typ == "" {
			continue
		}
		key := it.GUID
		if key == "" {
			key = it.Link
		}
		for _, c := range m.Companies(it.Title) {
			out = append(out, Signal{Type: typ, Source: src, EvidenceURL: it.Link, At: it.Published,
				Title: it.Title, Company: c, Key: key})
		}
	}
	return out
}

// ---------- YC directory ----------

// YCURL is yc-oss/api's export of YC's directory (rebuilt from YC's own
// index daily, not scraped).
const YCURL = "https://yc-oss.github.io/api/companies/all.json"

type YCCompany struct {
	Name       string   `json:"name"`
	Slug       string   `json:"slug"`
	Website    string   `json:"website"`
	Batch      string   `json:"batch"`
	LaunchedAt int64    `json:"launched_at"`
	Regions    []string `json:"regions"`
}

// ParseYC streams the directory and keeps UK companies.
func ParseYC(r io.Reader) ([]YCCompany, error) {
	d := json.NewDecoder(r)
	if _, err := d.Token(); err != nil {
		return nil, err
	}
	var out []YCCompany
	for d.More() {
		var c YCCompany
		if err := d.Decode(&c); err != nil {
			return nil, err
		}
		for _, reg := range c.Regions {
			if reg == "United Kingdom" {
				out = append(out, c)
				break
			}
		}
	}
	return out, nil
}

func domain(site string) string {
	if !strings.Contains(site, "://") {
		site = "https://" + site
	}
	u, err := url.Parse(site)
	if err != nil {
		return ""
	}
	return strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
}

func nameKey(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, jobs.CompanyName(s))
}

// YCSignals are launches of watched companies in the directory, matched by
// website domain, else by name. YC's investment and its launch are one
// event, so a YC listing counts once, as a launch.
func YCSignals(cs []YCCompany, ws []Watched) []Signal {
	byDomain, byName := map[string]Watched{}, map[string]Watched{}
	for _, w := range ws {
		if d := domain(w.Website); d != "" {
			byDomain[d] = w
		}
		byName[nameKey(w.Company.Name)] = w
	}
	var out []Signal
	for _, c := range cs {
		w, ok := byDomain[domain(c.Website)]
		if !ok || domain(c.Website) == "" {
			w, ok = byName[nameKey(c.Name)]
		}
		if !ok || c.LaunchedAt == 0 {
			continue
		}
		out = append(out, Signal{Type: Launch, Source: SrcYC, EvidenceURL: "https://www.ycombinator.com/companies/" + c.Slug,
			At: time.Unix(c.LaunchedAt, 0).UTC(), Title: "Launched on YC (" + c.Batch + ")", Company: w.Company, Key: c.Slug})
	}
	return out
}

// ---------- Companies House ----------

// CHBase is the Companies House public data API.
const CHBase = "https://api.company-information.service.gov.uk"

type Filing struct {
	Type          string `json:"type"`
	Date          string `json:"date"`
	Description   string `json:"description"`
	TransactionID string `json:"transaction_id"`
}

func ParseFilings(r io.Reader) ([]Filing, error) {
	var doc struct {
		Items []Filing `json:"items"`
	}
	if err := json.NewDecoder(r).Decode(&doc); err != nil {
		return nil, err
	}
	return doc.Items, nil
}

// CHSignals turn SH01 filings (a return of allotment of shares: new
// shares issued, which is how a UK company records a funding round) into
// funding signals.
func CHSignals(w Watched, fs []Filing) []Signal {
	var out []Signal
	for _, f := range fs {
		if f.Type != "SH01" || f.TransactionID == "" {
			continue
		}
		at, err := time.Parse("2006-01-02", f.Date)
		if err != nil {
			continue
		}
		out = append(out, Signal{Type: Funding, Source: SrcCompaniesHouse,
			EvidenceURL: "https://find-and-update.company-information.service.gov.uk/company/" + w.CHNumber + "/filing-history",
			At:          at, Title: "Allotted new shares (SH01 filing)", Company: w.Company, Key: f.TransactionID})
	}
	return out
}

// ---------- GitHub ----------

// GitHubEvents is the public events API of an organisation: up to 300
// events from the last 90 days, 100 a page.
func GitHubEvents(org string, page int) string {
	return fmt.Sprintf("https://api.github.com/orgs/%s/events?per_page=100&page=%d", url.PathEscape(org), page)
}

func ParseGitHubEvents(r io.Reader) ([]time.Time, error) {
	var evs []struct {
		CreatedAt time.Time `json:"created_at"`
	}
	if err := json.NewDecoder(r).Decode(&evs); err != nil {
		return nil, err
	}
	out := make([]time.Time, len(evs))
	for i, e := range evs {
		out[i] = e.CreatedAt
	}
	return out, nil
}

// Spike thresholds: the last week needs SpikeMin public events and
// SpikeRatio times the weekly mean of the three weeks before it.
const (
	SpikeMin   = 20
	SpikeRatio = 3.0
)

// Spike reports a jump in an org's public activity in the week before
// now. The events must reach back four weeks; when 300 events do not
// cover that, the org is too busy for a weekly baseline and no spike is
// claimed.
func Spike(times []time.Time, now time.Time) (bool, int, float64) {
	week := 7 * 24 * time.Hour
	oldest := now
	var last, before int
	for _, t := range times {
		if t.Before(oldest) {
			oldest = t
		}
		switch age := now.Sub(t); {
		case age < 0:
		case age < week:
			last++
		case age < 4*week:
			before++
		}
	}
	mean := float64(before) / 3
	if now.Sub(oldest) < 4*week && len(times) >= 300 {
		return false, last, mean
	}
	return last >= SpikeMin && float64(last) >= SpikeRatio*maxf(mean, 1), last, mean
}

func maxf(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}

// GitHubSignal is the spike signal for an org in the ISO week of now.
func GitHubSignal(w Watched, n int, mean float64, now time.Time) Signal {
	y, wk := now.ISOWeek()
	return Signal{Type: GitHubSpike, Source: SrcGitHub, EvidenceURL: "https://github.com/" + w.GitHubOrg,
		At: now.UTC(), Title: fmt.Sprintf("GitHub activity spike: %d public events this week, %.0f a week before", n, mean),
		Company: w.Company, Key: fmt.Sprintf("%s:%d-W%02d", w.GitHubOrg, y, wk)}
}
