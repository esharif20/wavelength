package sources

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/esharif20/wavelength/services/ingest/internal/fetch"
	"github.com/esharif20/wavelength/services/ingest/internal/jobs"
)

const (
	amazonPage = 100
	// amazonMaxPages bounds one poll at 1,000 jobs; the UK holds about 700.
	amazonMaxPages = 10
)

// fetchAmazon reads amazon.jobs search.json, newest first. The filter that
// works is normalized_country_code[]; country[] is accepted and ignored.
func fetchAmazon(ctx context.Context, g Getter, s Source) (Result, error) {
	base := strings.TrimRight(s.URL, "/")
	if base == "" {
		base = "https://www.amazon.jobs"
	}
	slug := strings.ToUpper(s.Slug)
	var out []jobs.Posting
	seen := map[string]bool{}
	complete := true
	for page := 0; ; page++ {
		if page == amazonMaxPages {
			complete = false
			break
		}
		u := base + "/en-gb/search.json?normalized_country_code%5B%5D=" + url.QueryEscape(slug) +
			"&result_limit=" + strconv.Itoa(amazonPage) + "&offset=" + strconv.Itoa(page*amazonPage) + "&sort=recent"
		resp, err := g.Get(ctx, u, fetch.Validators{})
		var l struct {
			Hits int         `json:"hits"`
			Jobs []amazonJob `json:"jobs"`
		}
		if err == nil {
			err = decode(resp.Body, &l)
			resp.Body.Close()
		}
		if err != nil {
			if page == 0 {
				return Result{}, fmt.Errorf("%s: %w", s.ID, err)
			}
			// A later page that fails leaves the list short: keep what was read, close nothing.
			complete = false
			break
		}
		for _, j := range l.Jobs {
			if j.ID == "" || j.Title == "" || seen[j.ID] || (j.Country != "GBR" && j.Country != "GB") {
				continue
			}
			seen[j.ID] = true
			out = append(out, buildAmazon(s, j))
		}
		if len(l.Jobs) < amazonPage || (page+1)*amazonPage >= l.Hits {
			break
		}
	}
	return Result{Postings: out, Complete: complete}, nil
}

type amazonJob struct {
	ID        string `json:"id_icims"`
	Title     string `json:"title"`
	Desc      string `json:"description"`
	Basic     string `json:"basic_qualifications"`
	Preferred string `json:"preferred_qualifications"`
	City      string `json:"city"`
	Location  string `json:"location"`
	Country   string `json:"country_code"`
	Posted    string `json:"posted_date"`
	Path      string `json:"job_path"`
	Company   string `json:"company_name"`
}

func buildAmazon(s Source, j amazonJob) jobs.Posting {
	html := j.Desc
	if strings.TrimSpace(j.Basic) != "" {
		html += "<h3>Basic qualifications</h3>" + j.Basic
	}
	if strings.TrimSpace(j.Preferred) != "" {
		html += "<h3>Preferred qualifications</h3>" + j.Preferred
	}
	raw := j.Location
	if j.City != "" {
		raw = j.City + ", United Kingdom"
	}
	loc := jobs.ParseLocation(raw)
	loc.Country = jobs.Str("GB")
	// The ad lives on the public site, not on a test server standing in for the API.
	u := "https://www.amazon.jobs" + j.Path
	// Amazon pads the day ("December  4, 2026"); parseTime trims only the ends.
	posted := strings.Join(strings.Fields(j.Posted), " ")
	return jobs.Posting{
		Source: Amazon, SourceID: j.ID, Scope: s.ID,
		ATS:     &jobs.ATS{Type: Amazon, Slug: s.Slug, JobID: j.ID},
		Company: companyOr(s, "Amazon"),
		Title:   j.Title, HTML: html,
		Location: loc, Remote: jobs.Remote(j.Title),
		PublishedAt: parseTime([]string{"January 2, 2006"}, posted),
		URL:         u, ApplyURL: u,
	}
}
