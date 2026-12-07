// Package sources reads job boards into Postings: Greenhouse, Lever and Ashby
// per company, the Workable XML feed (UK rows) and the HN "Who is hiring?"
// thread for the current month. All calls go through a polite fetch.Client.
package sources

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/esharif20/wavelength/services/ingest/internal/fetch"
	"github.com/esharif20/wavelength/services/ingest/internal/jobs"
	"github.com/esharif20/wavelength/services/ingest/internal/seed"
)

// Getter is the polite conditional GET (fetch.Client).
type Getter interface {
	Get(ctx context.Context, url string, v fetch.Validators) (*fetch.Response, error)
}

// Kinds of source.
const (
	Greenhouse = "greenhouse"
	Lever      = "lever"
	Ashby      = "ashby"
	Workable   = "workable"
	// WorkableBoard is one company's own Workable account (the public widget
	// API), as opposed to Workable, the shared UK feed.
	WorkableBoard = "workable_board"
	// Workday is one employer's Workday career site (public cxs JSON).
	Workday  = "workday"
	HNHiring = "hn_hiring"
	// JSONLD is any careers site whose sitemap lists job pages carrying
	// schema.org JobPosting JSON-LD (SuccessFactors, Phenom, iCIMS). Its
	// slug is the site host, e.g. "jobs.bt.com".
	JSONLD = "jsonld"
	// Oracle is an Oracle Cloud HCM career site (public REST, no auth). Its
	// slug is "host:siteNumber", e.g. "jpmc.fa.oraclecloud.com:CX_1001".
	Oracle = "oracle"
	// Amazon is amazon.jobs search.json; its slug is the ISO-3 country, "GBR".
	Amazon = "amazon"
)

// Source is one pollable listing: a company's board, the Workable feed or the
// HN thread. ID doubles as the Posting scope and the state doc id.
type Source struct {
	ID      string
	Kind    string
	Slug    string
	Company jobs.Company
	URL     string
}

// Result is one fetch. Complete is true when Postings is the whole listing,
// so a job missing from it has closed; HN is never complete because old
// comments drop out of the thread view without the job closing.
type Result struct {
	Postings   []jobs.Posting
	Validators fetch.Validators
	Complete   bool
	// Listed is how many open jobs the board listed when a capped poll read fewer ads than that (Postings is
	// then the ads read, Complete false); 0 means len(Postings). Health reports it as the board's size.
	Listed int
	// Unread are SourceIDs the board listed whose ad was not read this poll (a per-poll cap, a failed ad). They
	// are not postings, but they are open: the pipeline neither closes them nor counts a miss against them.
	Unread []string
	// FirstPoll is set by the ticker when the source had never been
	// polled: everything in it is new to the radar, not new on the board.
	FirstPoll bool
	// CloseLimit is the largest share of the source's open jobs one poll
	// may close (pipeline's circuit breaker); 0 turns the breaker off.
	CloseLimit float64
	// Gone are SourceIDs whose own page answered 404 or 410 this poll:
	// closed even when the listing is not complete.
	Gone []string
	// Report, when set, receives the poll's open and closing counts (the
	// ticker keeps them to set the next CloseLimit).
	Report *PollReport
}

// PollReport is one poll. Open and Closes are a complete poll's open jobs
// before it and how many it would close (the breaker's view). The rest
// count what the poll published, by lifecycle, for the sources table;
// Held is the closes the breaker held (nothing is published then).
type PollReport struct {
	Open, Closes                            int
	Opened, Closed, Edited, Refreshed, Held int
	// Embedded counts the published events the embedder will embed (all
	// but closed); NonGB and NonTech how many of them a country gate
	// (located outside the UK and not remote) or a field gate (non_tech)
	// would drop before embedding. Counted only: nothing is dropped.
	Embedded, NonGB, NonTech int
}

// Gate counts one published event for the cost guard.
func (r *PollReport) Gate(lifecycle, country, remote, field string) {
	if r == nil || lifecycle == "closed" {
		return
	}
	r.Embedded++
	if country != "" && country != "GB" && remote != "remote" {
		r.NonGB++
	}
	if field == "non_tech" {
		r.NonTech++
	}
}

// Count adds one published event's lifecycle.
func (r *PollReport) Count(lifecycle string) {
	if r == nil {
		return
	}
	switch lifecycle {
	case "opened":
		r.Opened++
	case "closed":
		r.Closed++
	case "edited":
		r.Edited++
	case "refreshed":
		r.Refreshed++
	}
}

// Board returns the Source for a company's ATS board.
func Board(kind, slug string, company jobs.Company) Source {
	var u string
	switch kind {
	case Greenhouse:
		u = "https://boards-api.greenhouse.io/v1/boards/" + slug + "/jobs?content=true&pay_transparency=true"
	case Lever:
		u = "https://api.lever.co/v0/postings/" + slug + "?mode=json"
	case Ashby:
		u = "https://api.ashbyhq.com/posting-api/job-board/" + slug + "?includeCompensation=true"
	case Workday:
		if h, t, site, ok := workdayURLs(slug); ok {
			u = "https://" + h + "/wday/cxs/" + t + "/" + site + "/jobs"
		}
	case WorkableBoard:
		u = "https://apply.workable.com/api/v1/widget/accounts/" + slug + "?details=true"
	case JSONLD:
		u = "https://" + slug + "/robots.txt"
	}
	return Source{ID: kind + ":" + slug, Kind: kind, Slug: slug, Company: company, URL: u}
}

// WorkableFeed and HNThread are the two fixed sources.
// WorkableBudget is how long the Workable feed may take, body included.
const WorkableBudget = 10 * time.Minute

// WorkableMaxGzip bounds the spooled feed: 148 MB gzip on 2026-12-04, and ingest has 512 Mi (the spool plus
// the parse peaked at 333 MB on that feed).
const WorkableMaxGzip = 220 << 20

func WorkableFeed() Source {
	return Source{ID: "workable:feed", Kind: Workable, URL: "https://www.workable.com/boards/workable.xml"}
}

func HNThread() Source {
	return Source{ID: "hn_hiring", Kind: HNHiring, URL: "https://hn.algolia.com/api/v1"}
}

// Fetch reads one source. It returns fetch.ErrNotModified when the server
// says nothing changed since v. now picks the HN month.
func Fetch(ctx context.Context, g Getter, s Source, v fetch.Validators, now time.Time) (Result, error) {
	if s.Kind == HNHiring {
		return fetchHN(ctx, g, s, v, now)
	}
	switch s.Kind {
	case Workday:
		return fetchWorkday(ctx, g, s)
	case JSONLD:
		return fetchJSONLD(ctx, g, s)
	case Oracle:
		return fetchOracle(ctx, g, s)
	case Amazon:
		return fetchAmazon(ctx, g, s)
	}
	if s.Kind == Workable {
		// One document of every UK job, read while it parses: 60 s cut it
		// mid-body (2026-12-04 15:47).
		ctx = fetch.WithSpool(fetch.WithBudget(ctx, WorkableBudget), WorkableMaxGzip)
	}
	resp, err := g.Get(ctx, s.URL, v)
	if err != nil {
		return Result{}, err
	}
	defer resp.Body.Close()
	var ps []jobs.Posting
	switch s.Kind {
	case Greenhouse:
		ps, err = parseGreenhouse(resp.Body, s)
	case Lever:
		ps, err = parseLever(resp.Body, s)
	case Ashby:
		ps, err = parseAshby(resp.Body, s)
	case WorkableBoard:
		ps, err = parseWorkableBoard(resp.Body, s)
	case Workable:
		ps, err = ParseWorkable(resp.Body, s)
	default:
		err = fmt.Errorf("unknown source kind %q", s.Kind)
	}
	if err != nil {
		return Result{}, fmt.Errorf("%s: %w", s.ID, err)
	}
	return Result{Postings: ps, Validators: resp.Validators, Complete: true}, nil
}

func parseTime(layouts []string, s string) time.Time {
	s = strings.TrimSpace(s)
	for _, l := range layouts {
		if t, err := time.Parse(l, s); err == nil {
			return t.UTC()
		}
	}
	return time.Time{}
}

func decode(r io.Reader, v any) error { return json.NewDecoder(r).Decode(v) }

// Slug is the companies/{id} form of a name. It is the seed's CompanyID so a
// job from the Workable feed or HN lands on the same company doc.
func Slug(name string) string { return seed.CompanyID(name) }

func companyOr(s Source, name string) jobs.Company {
	c := s.Company
	if c.Name == "" {
		c.Name = name
	}
	if c.ID == "" {
		c.ID = Slug(c.Name)
	}
	return c
}

func f64(v float64) *float64 { return &v }
