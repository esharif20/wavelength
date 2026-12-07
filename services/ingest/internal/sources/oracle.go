package sources

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"sync"

	"github.com/esharif20/wavelength/services/ingest/internal/fetch"
	"github.com/esharif20/wavelength/services/ingest/internal/jobs"
)

// Oracle Cloud HCM career sites (JPMorgan and others) are read through the
// REST the candidate-experience app calls: a paged finder for the list and a
// by-id finder for each ad. The slug is "host:siteNumber".
const (
	oraclePage = 25
	// oracleMaxPages bounds one poll at 2,500 listed jobs; the UK slice of the biggest site is about 530.
	oracleMaxPages = 100
	// oracleDetailsPerPoll bounds the ad fetches of one poll. Ads not fetched are named in Result.Unread: they stay
	// open, and the poll is Complete when the listing was read in full.
	oracleDetailsPerPoll = 150
	oracleUKName         = "United Kingdom"
)

// oracleDetailCap is a var so tests can lower it without building 150 ads.
var oracleDetailCap = oracleDetailsPerPoll

// oracleSeen keeps built Postings by source and requisition id, as workdaySeen
// does: a requisition's ad does not change under its id, so later polls fetch
// only new ads. A restart refetches them.
var oracleSeen sync.Map

type oracleReq struct {
	ID               string `json:"Id"`
	Title            string `json:"Title"`
	PostedDate       string `json:"PostedDate"`
	PrimaryLocation  string `json:"PrimaryLocation"`
	PrimaryCountry   string `json:"PrimaryLocationCountry"`
	WorkplaceType    string `json:"WorkplaceType"`
	ShortDescription string `json:"ShortDescriptionStr"`
	Secondary        []struct {
		Name        string `json:"Name"`
		CountryCode string `json:"CountryCode"`
	} `json:"secondaryLocations"`
}

type oracleList struct {
	Items []struct {
		Total int         `json:"TotalJobsCount"`
		Reqs  []oracleReq `json:"requisitionList"`
		Locs  []struct {
			ID   json.Number `json:"Id"`
			Name string      `json:"Name"`
		} `json:"locationsFacet"`
	} `json:"items"`
}

func oracleSlug(slug string) (host, site string, ok bool) {
	host, site, ok = strings.Cut(slug, ":")
	return host, site, ok && host != "" && site != ""
}

// inUK is the guard behind the location filter: the primary or any secondary
// location in Great Britain.
func (r oracleReq) inUK() bool {
	if r.PrimaryCountry == "GB" {
		return true
	}
	for _, l := range r.Secondary {
		if l.CountryCode == "GB" {
			return true
		}
	}
	return false
}

func fetchOracle(ctx context.Context, g Getter, s Source) (Result, error) {
	host, site, ok := oracleSlug(s.Slug)
	if !ok {
		return Result{}, fmt.Errorf("%s: slug must be host:siteNumber", s.ID)
	}
	base := strings.TrimRight(s.URL, "/")
	if base == "" {
		base = "https://" + host
	}
	listURL := func(finder string) string {
		return base + "/hcmRestApi/resources/latest/recruitingCEJobRequisitions?onlyData=true&expand=requisitionList.secondaryLocations&finder=" + url.QueryEscape(finder)
	}
	getList := func(finder string) (oracleList, error) {
		var l oracleList
		resp, err := g.Get(ctx, listURL(finder), fetch.Validators{})
		if err != nil {
			return l, err
		}
		defer resp.Body.Close()
		return l, decode(resp.Body, &l)
	}

	// The finder filters by location id, and ids differ per site, so read the
	// "United Kingdom" facet off a one-row page instead of hard-coding one.
	head, err := getList("findReqs;siteNumber=" + site + ",limit=1,offset=0")
	if err != nil {
		return Result{}, fmt.Errorf("%s: %w", s.ID, err)
	}
	var ukID string
	if len(head.Items) > 0 {
		for _, f := range head.Items[0].Locs {
			if f.Name == oracleUKName {
				ukID = f.ID.String()
			}
		}
	}
	if ukID == "" {
		return Result{}, fmt.Errorf("%s: no %q location facet", s.ID, oracleUKName)
	}

	var reqs []oracleReq
	complete := true
	for page := 0; ; page++ {
		if page == oracleMaxPages {
			complete = false
			break
		}
		l, err := getList("findReqs;siteNumber=" + site + ",limit=" + strconv.Itoa(oraclePage) + ",offset=" + strconv.Itoa(page*oraclePage) + ",locationId=" + ukID + ",sortBy=POSTING_DATES_DESC")
		if err != nil {
			if page == 0 {
				return Result{}, fmt.Errorf("%s: %w", s.ID, err)
			}
			// A later page that fails leaves the list short: keep what was read, close nothing.
			complete = false
			break
		}
		if len(l.Items) == 0 || len(l.Items[0].Reqs) == 0 {
			break
		}
		reqs = append(reqs, l.Items[0].Reqs...)
		if (page+1)*oraclePage >= l.Items[0].Total {
			break
		}
	}

	// The listing itself is what says a job is still open. An ad left unread (the per-poll cap on a cold cache, a
	// failed ad, a 429) is named in Unread, so its stored job is kept and the poll can still be Complete.
	var out []jobs.Posting
	var unread []string
	fetched, listed := 0, 0
	limited := false
	for _, r := range reqs {
		if r.ID == "" || !r.inUK() {
			continue
		}
		listed++
		key := s.ID + "/" + r.ID
		if v, ok := oracleSeen.Load(key); ok {
			out = append(out, v.(jobs.Posting))
			continue
		}
		if limited || fetched == oracleDetailCap {
			unread = append(unread, r.ID)
			continue
		}
		html, err := oracleDetail(ctx, g, base, site, r.ID)
		if err != nil {
			// One ad that will not load is left unread, not the site; after a 429 the rest are.
			unread = append(unread, r.ID)
			limited = errors.Is(err, fetch.ErrRateLimited)
			continue
		}
		fetched++
		p := buildOracle(s, host, site, r, html)
		oracleSeen.Store(key, p)
		out = append(out, p)
	}
	return Result{Postings: out, Complete: complete, Listed: listed, Unread: unread}, nil
}

func oracleDetail(ctx context.Context, g Getter, base, site, id string) (string, error) {
	finder := `ById;Id="` + id + `",siteNumber=` + site
	resp, err := g.Get(ctx, base+"/hcmRestApi/resources/latest/recruitingCEJobRequisitionDetails?expand=all&onlyData=true&finder="+url.QueryEscape(finder), fetch.Validators{})
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	var d struct {
		Items []struct {
			Description      string `json:"ExternalDescriptionStr"`
			Qualifications   string `json:"ExternalQualificationsStr"`
			Responsibilities string `json:"ExternalResponsibilitiesStr"`
		} `json:"items"`
	}
	if err := decode(resp.Body, &d); err != nil {
		return "", err
	}
	if len(d.Items) == 0 {
		return "", errors.New("oracle: no detail row")
	}
	i := d.Items[0]
	var parts []string
	for _, p := range []string{i.Description, i.Responsibilities, i.Qualifications} {
		if strings.TrimSpace(p) != "" {
			parts = append(parts, p)
		}
	}
	if len(parts) == 0 {
		return "", errors.New("oracle: empty ad")
	}
	return strings.Join(parts, "\n"), nil
}

func buildOracle(s Source, host, site string, r oracleReq, html string) jobs.Posting {
	loc := jobs.ParseLocation(r.PrimaryLocation)
	if r.PrimaryCountry == "GB" {
		loc.Country = jobs.Str("GB")
	}
	// The ad page is on the real host even when a test points the API elsewhere.
	u := "https://" + host + "/hcmUI/CandidateExperience/en/sites/" + site + "/job/" + r.ID
	return jobs.Posting{
		Source: Oracle, SourceID: r.ID, Scope: s.ID,
		ATS:     &jobs.ATS{Type: Oracle, Slug: s.Slug, JobID: r.ID},
		Company: companyOr(s, host),
		Title:   r.Title, HTML: html,
		Location: loc, Remote: jobs.RemoteFrom(r.WorkplaceType),
		PublishedAt: parseTime([]string{"2006-01-02"}, r.PostedDate),
		URL:         u, ApplyURL: u,
	}
}
