// Package resolve finds where a company's jobs can be read from, given its
// domain: the careers page, the ATS it links to (a supported ATS becomes a
// seed row once its public API answers with jobs), or JobPosting pages in
// its sitemap (a jsonld source row). Anything else is recorded with its
// class and the reason, for a person to review. It writes nothing.
package resolve

import (
	"context"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"

	"github.com/esharif20/wavelength/services/ingest/internal/fetch"
	"github.com/esharif20/wavelength/services/ingest/internal/jobs"
	"github.com/esharif20/wavelength/services/ingest/internal/sources"
)

// Classes follow .tsf/research/careers-coverage.md.
const (
	ClassA = "A" // a supported ATS whose board answered with jobs
	ClassB = "B" // JobPosting pages in the sitemap: a jsonld source
	ClassC = "C" // a known but unsupported ATS
	ClassD = "D" // nothing found, or the site refused us
)

// Result is one domain's outcome. Seed is a row for
// seed/graduate-employers.json when the class is A or B.
type Result struct {
	Domain  string `json:"domain"`
	Careers string `json:"careers_url,omitempty"`
	ATS     string `json:"ats,omitempty"`
	Slug    string `json:"slug,omitempty"`
	Jobs    int    `json:"jobs,omitempty"`
	Class   string `json:"class"`
	Reason  string `json:"reason"`
	Seed    *Seed  `json:"seed,omitempty"`
}

// Seed is the seed file's company row.
type Seed struct {
	Name   string   `json:"name"`
	Domain string   `json:"domain"`
	ATS    SeedATS  `json:"ats"`
	Tags   []string `json:"tags"`
}

type SeedATS struct {
	Type string `json:"type"`
	Slug string `json:"slug"`
}

// Getter is the polite conditional GET (fetch.Client).
type Getter interface {
	Get(ctx context.Context, url string, v fetch.Validators) (*fetch.Response, error)
}

// Resolver holds the client and how a host becomes a URL (tests point
// every host at one httptest server).
type Resolver struct {
	Getter Getter
	// Base maps a host to its scheme and authority; nil is "https://"+host.
	Base func(host string) string
	// Board builds the Source used to validate a found ATS board; nil is
	// sources.Board.
	Board func(kind, slug string) sources.Source
}

// Paths tried on the domain and on careers./jobs. subdomains, in order.
var careerPaths = []string{"/careers", "/careers/", "/jobs", "/"}

// atsPatterns are the ATS markers a careers page links or embeds; the
// slug group is the board name. Unsupported ATSs have no slug group.
var atsPatterns = []struct {
	kind string
	re   *regexp.Regexp
}{
	{sources.Greenhouse, regexp.MustCompile(`(?i)(?:boards|job-boards)(?:-api)?\.greenhouse\.io/(?:embed/job_board(?:/js)?\?for=|v1/boards/)?([a-z0-9_-]+)`)},
	{sources.Lever, regexp.MustCompile(`(?i)jobs\.(?:eu\.)?lever\.co/([a-z0-9_.-]+)`)},
	{sources.Ashby, regexp.MustCompile(`(?i)jobs\.ashbyhq\.com/([a-z0-9_.%-]+)`)},
	{sources.WorkableBoard, regexp.MustCompile(`(?i)apply\.workable\.com/([a-z0-9_-]+)`)},
	{sources.Workday, regexp.MustCompile(`(?i)([a-z0-9-]+)\.(wd\d+)\.myworkdayjobs\.com/(?:[a-z]{2}-[A-Z]{2}/)?([A-Za-z0-9_-]+)`)},
	{sources.Oracle, regexp.MustCompile(`(?i)([a-z0-9-]+\.fa(?:\.[a-z0-9-]+)?\.oraclecloud\.com)/hcmUI/CandidateExperience/[a-z]{2}/sites/([A-Za-z0-9_]+)`)},
	{"icims", regexp.MustCompile(`(?i)[a-z0-9-]+\.icims\.com`)},
	{"eightfold", regexp.MustCompile(`(?i)eightfold\.ai|/api/apply/v2/`)},
	{"phenom", regexp.MustCompile(`(?i)phenompeople|cdn\.phenompeople\.com`)},
	{"smartrecruiters", regexp.MustCompile(`(?i)(?:careers|jobs)\.smartrecruiters\.com/([A-Za-z0-9_-]+)`)},
	{"teamtailor", regexp.MustCompile(`(?i)[a-z0-9-]+\.teamtailor\.com`)},
	{"successfactors", regexp.MustCompile(`(?i)successfactors\.(?:com|eu)|career\d*\.sapsf`)},
	{"avature", regexp.MustCompile(`(?i)[a-z0-9-]+\.avature\.net`)},
}

func (r Resolver) base(host string) string {
	if r.Base != nil {
		return r.Base(host)
	}
	return "https://" + host
}

func (r Resolver) board(kind, slug string) sources.Source {
	if r.Board != nil {
		return r.Board(kind, slug)
	}
	return sources.Board(kind, slug, jobs.Company{ID: slug, Name: slug})
}

// Resolve tries one domain. name is the company's display name for the seed
// row ("" uses the domain).
func (r Resolver) Resolve(ctx context.Context, domain, name string) Result {
	domain = strings.TrimPrefix(strings.TrimPrefix(strings.ToLower(strings.TrimSpace(domain)), "https://"), "www.")
	res := Result{Domain: domain, Class: ClassD}
	if name == "" {
		name = domain
	}
	// Every host's careers page is read (at most one per host): the main
	// site often only links to a careers subdomain that holds the markers.
	var page, at string
	var hosts []string
	var refused int
	for _, host := range []string{domain, "careers." + domain, "jobs." + domain} {
		for _, p := range careerPaths {
			b, final, err := r.get(ctx, r.base(host)+p)
			if err != nil {
				if strings.Contains(err.Error(), " 403") || errors.Is(err, fetch.ErrRateLimited) {
					refused++
					// A site that refuses a plain client is left alone, not worked around.
					break
				}
				continue
			}
			if p == "/" && host == domain && !strings.Contains(strings.ToLower(string(b)), "career") {
				continue
			}
			if at == "" {
				at = final
			}
			page += "\n" + string(b)
			hosts = append(hosts, host)
			break
		}
	}
	if page == "" {
		if refused > 0 {
			res.Reason = "site refused a non-browser client (403 or 429)"
		} else {
			res.Reason = "no careers page found"
		}
		return res
	}
	res.Careers = at
	for _, a := range atsPatterns {
		m := a.re.FindStringSubmatch(page + " " + at)
		if m == nil {
			continue
		}
		res.ATS = a.kind
		slug := ""
		switch a.kind {
		case sources.Workday:
			slug = strings.ToLower(m[1]) + "." + strings.ToLower(m[2]) + "." + m[3]
		case sources.Oracle:
			slug = strings.ToLower(m[1]) + ":" + m[2]
		case sources.Greenhouse, sources.Lever, sources.Ashby, sources.WorkableBoard:
			slug = m[1]
			if slug == "embed" || slug == "v1" {
				continue
			}
		}
		if slug == "" {
			res.Class, res.Reason = ClassC, a.kind+" is not a supported ATS"
			break
		}
		res.Slug = slug
		n, err := r.count(ctx, a.kind, slug)
		if err != nil {
			res.Class, res.Reason = ClassD, fmt.Sprintf("%s board %q did not answer: %v", a.kind, slug, err)
			return res
		}
		if n == 0 {
			res.Class, res.Reason, res.Jobs = ClassD, fmt.Sprintf("%s board %q has no jobs", a.kind, slug), 0
			return res
		}
		res.Class, res.Jobs, res.Reason = ClassA, n, "board answered"
		res.Seed = &Seed{Name: name, Domain: domain, ATS: SeedATS{a.kind, slug}, Tags: []string{"tech", "graduate"}}
		return res
	}
	// No supported ATS: JobPosting pages in a sitemap make a jsonld source.
	// Subdomains go first: a careers.* host is the likelier job site.
	for i := len(hosts) - 1; i >= 0; i-- {
		host := hosts[i]
		if n, err := r.sample(ctx, host); err == nil && n > 0 {
			res.Class, res.ATS, res.Slug, res.Jobs, res.Reason = ClassB, sources.JSONLD, host, n, "sitemap lists JobPosting pages"
			res.Seed = &Seed{Name: name, Domain: domain, ATS: SeedATS{sources.JSONLD, host}, Tags: []string{"tech", "graduate"}}
			return res
		}
	}
	if res.Class != ClassC {
		res.Reason = "no supported ATS and no JobPosting pages in the sitemap"
	}
	return res
}

func (r Resolver) get(ctx context.Context, u string) ([]byte, string, error) {
	resp, err := r.Getter.Get(ctx, u, fetch.Validators{})
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	return b, u, err
}

// count validates a board through the same adapter the ticker uses. A
// jsonld check reads only what one poll would; its cap keeps it bounded.
func (r Resolver) count(ctx context.Context, kind, slug string) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	res, err := sources.Fetch(ctx, r.Getter, r.board(kind, slug), fetch.Validators{}, time.Now())
	if err != nil {
		return 0, err
	}
	return len(res.Postings), nil
}

// sample reads 3 job pages of a jsonld candidate and returns how many job
// pages its sitemaps list, or 0 when none of the 3 has a JobPosting.
func (r Resolver) sample(ctx context.Context, host string) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	got, listed, err := sources.SampleJSONLD(ctx, r.Getter, r.board(sources.JSONLD, host), 3)
	if err != nil || got == 0 {
		return 0, err
	}
	return listed, nil
}
