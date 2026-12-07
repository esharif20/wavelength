package sources

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	"github.com/esharif20/wavelength/services/ingest/internal/fetch"
	"github.com/esharif20/wavelength/services/ingest/internal/jobs"
)

// Workday boards are read through the public cxs JSON the career sites
// themselves call: a paged POST for the list (20 a page at most) and a GET
// per job for the ad. A board's slug is "tenant.wdN.site" (no slash: it is a Firestore
// document id), for example "lbg.wd3.LBG_Careers" for https://lbg.wd3.myworkdayjobs.com/LBG_Careers.
const (
	workdayPage = 20
	// workdayMaxPages bounds one poll at 1,200 jobs; the biggest UK boards hold under 600.
	workdayMaxPages = 60
	// workdayDetailsPerPoll bounds the ad fetches of one poll (10 s apart on a host, about 10 minutes). Jobs not fetched yet are
	// left out of the result and the poll is not Complete, so nothing closes because of the cap.
	workdayDetailsPerPoll = 60
)

// Poster is the polite POST (fetch.Client). Workday's list needs one.
type Poster interface {
	Post(ctx context.Context, url string, body []byte) (*fetch.Response, error)
}

// workdaySeen keeps the Postings already built, by board and path: an ad on
// Workday does not change under its path (the requisition id is in it), so a
// later poll lists the board with one call per 20 jobs and fetches only new ads.
// A restart refetches them. An edited ad is read again after one.
var workdaySeen sync.Map

func workdayURLs(slug string) (host, tenant, site string, ok bool) {
	p := strings.SplitN(slug, ".", 3)
	if len(p) != 3 || p[0] == "" || p[1] == "" || p[2] == "" {
		return "", "", "", false
	}
	return p[0] + "." + p[1] + ".myworkdayjobs.com", p[0], p[2], true
}

func fetchWorkday(ctx context.Context, g Getter, s Source) (Result, error) {
	host, tenant, site, ok := workdayURLs(s.Slug)
	if !ok {
		return Result{}, fmt.Errorf("%s: slug must be tenant.wdN.site", s.ID)
	}
	post, ok := g.(Poster)
	if !ok {
		return Result{}, fmt.Errorf("%s: client cannot POST", s.ID)
	}
	base := "https://" + host + "/wday/cxs/" + tenant + "/" + site
	var items []workdayItem
	for page, total := 0, 0; page < workdayMaxPages; page++ {
		body, _ := json.Marshal(map[string]any{"appliedFacets": map[string]any{}, "limit": workdayPage, "offset": page * workdayPage, "searchText": ""})
		resp, err := post.Post(ctx, base+"/jobs", body)
		if err != nil {
			return Result{}, fmt.Errorf("%s: %w", s.ID, err)
		}
		var l struct {
			Total int           `json:"total"`
			Posts []workdayItem `json:"jobPostings"`
		}
		err = decode(resp.Body, &l)
		resp.Body.Close()
		if err != nil {
			return Result{}, fmt.Errorf("%s: %w", s.ID, err)
		}
		// Workday reports the total on the first page only; later pages say 0.
		if page == 0 {
			total = l.Total
		}
		items = append(items, l.Posts...)
		if len(l.Posts) == 0 || len(items) >= total {
			break
		}
	}
	complete := true
	var out []jobs.Posting
	fetched := 0
	for _, it := range items {
		if it.ExternalPath == "" {
			continue
		}
		key := s.ID + it.ExternalPath
		if v, ok := workdaySeen.Load(key); ok {
			out = append(out, v.(jobs.Posting))
			continue
		}
		if fetched == workdayDetailsPerPoll {
			complete = false
			continue
		}
		resp, err := g.Get(ctx, base+it.ExternalPath, fetch.Validators{})
		if err != nil {
			if errors.Is(err, fetch.ErrRateLimited) {
				complete = false
				break
			}
			// One ad that will not load is left out of this poll, not the board.
			complete = false
			continue
		}
		fetched++
		p, err := parseWorkdayDetail(resp.Body, s, it)
		resp.Body.Close()
		if err != nil {
			complete = false
			continue
		}
		workdaySeen.Store(key, p)
		out = append(out, p)
	}
	return Result{Postings: out, Complete: complete}, nil
}

type workdayItem struct {
	Title        string   `json:"title"`
	ExternalPath string   `json:"externalPath"`
	Locations    string   `json:"locationsText"`
	PostedOn     string   `json:"postedOn"`
	Bullets      []string `json:"bulletFields"`
}

func parseWorkdayDetail(r io.Reader, s Source, it workdayItem) (jobs.Posting, error) {
	var d struct {
		Info struct {
			ID         string   `json:"id"`
			Title      string   `json:"title"`
			Desc       string   `json:"jobDescription"`
			Location   string   `json:"location"`
			Extra      []string `json:"additionalLocations"`
			StartDate  string   `json:"startDate"`
			EndDate    string   `json:"endDate"`
			ReqID      string   `json:"jobReqId"`
			RemoteType string   `json:"remoteType"`
			URL        string   `json:"externalUrl"`
			Country    struct {
				Alpha2 string `json:"alpha2Code"`
				Name   string `json:"descriptor"`
			} `json:"country"`
		} `json:"jobPostingInfo"`
		Org struct {
			Name string `json:"name"`
		} `json:"hiringOrganization"`
	}
	if err := json.NewDecoder(r).Decode(&d); err != nil {
		return jobs.Posting{}, err
	}
	i := d.Info
	id := i.ReqID
	if id == "" {
		id = i.ID
	}
	if id == "" || i.Title == "" {
		return jobs.Posting{}, errors.New("workday: no id or title")
	}
	raw := strings.TrimSpace(i.Location)
	if raw == "" {
		raw = it.Locations
	}
	// The list says "2 Locations" for a multi-site job; the detail's first location is the one to read.
	loc := jobs.ParseLocation(strings.Trim(raw+", "+i.Country.Name, ", "))
	if cc := strings.ToUpper(i.Country.Alpha2); len(cc) == 2 {
		loc.Country = jobs.Str(cc)
	}
	p := jobs.Posting{
		Source: Workday, SourceID: id, Scope: s.ID,
		ATS:     &jobs.ATS{Type: Workday, Slug: s.Slug, JobID: id},
		Company: companyOr(s, d.Org.Name),
		Title:   i.Title, HTML: i.Desc,
		Location: loc, Remote: jobs.RemoteFrom(i.RemoteType),
		PublishedAt: parseTime([]string{"2006-01-02", time.RFC3339}, i.StartDate),
		URL:         i.URL, ApplyURL: i.URL,
	}
	// endDate is the application deadline ("2026-12-18").
	if t := parseTime([]string{"2006-01-02"}, i.EndDate); !t.IsZero() {
		p.ClosesAt = &t
	}
	if p.URL == "" {
		host, _, site, _ := workdayURLs(s.Slug)
		p.URL = "https://" + host + "/" + site + it.ExternalPath
		p.ApplyURL = p.URL
	}
	return p, nil
}
