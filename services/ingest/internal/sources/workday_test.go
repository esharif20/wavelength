package sources

import (
	"context"
	"io"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/esharif20/wavelength/services/ingest/internal/fetch"
	"github.com/esharif20/wavelength/services/ingest/internal/jobs"
)

type wdClient struct {
	list, detail          string
	posts, gets           atomic.Int32
	postBodies, getURLs   []string
	rateLimitDetailsAfter int
}

func (c *wdClient) body(path string) *fetch.Response {
	b, _ := os.ReadFile(path)
	return &fetch.Response{Body: io.NopCloser(strings.NewReader(string(b)))}
}

func (c *wdClient) Post(_ context.Context, url string, body []byte) (*fetch.Response, error) {
	c.posts.Add(1)
	c.postBodies = append(c.postBodies, url+" "+string(body))
	return c.body(c.list), nil
}

func (c *wdClient) Get(_ context.Context, url string, _ fetch.Validators) (*fetch.Response, error) {
	n := int(c.gets.Add(1))
	c.getURLs = append(c.getURLs, url)
	if c.rateLimitDetailsAfter > 0 && n > c.rateLimitDetailsAfter {
		return nil, fetch.ErrRateLimited
	}
	return c.body(c.detail), nil
}

func TestWorkdayBoard(t *testing.T) {
	src := Board(Workday, "lbg.wd3.LBG_Careers", jobs.Company{ID: "lloyds", Name: "Lloyds Banking Group"})
	if src.URL != "https://lbg.wd3.myworkdayjobs.com/wday/cxs/lbg/LBG_Careers/jobs" {
		t.Fatalf("url %q", src.URL)
	}
	c := &wdClient{list: "testdata/workday_list.json", detail: "testdata/workday_detail.json"}
	res, err := Fetch(context.Background(), c, src, fetch.Validators{}, time.Now())
	if err != nil || len(res.Postings) != 3 || !res.Complete {
		t.Fatalf("%d postings complete=%v err=%v", len(res.Postings), res.Complete, err)
	}
	if !strings.Contains(c.postBodies[0], `"limit":20`) || !strings.Contains(c.postBodies[0], `"offset":0`) {
		t.Errorf("list body %q", c.postBodies[0])
	}
	if c.getURLs[0] != "https://lbg.wd3.myworkdayjobs.com/wday/cxs/lbg/LBG_Careers/job/Manchester-East-Embankment-Tower/Credit-Controller---Lloyds-Living_165392" {
		t.Errorf("detail url %q", c.getURLs[0])
	}
	p := res.Postings[0]
	if p.ATS.Type != Workday || p.ATS.Slug != "lbg.wd3.LBG_Careers" || p.ATS.JobID != "170001" || p.Scope != "workday:lbg.wd3.LBG_Careers" {
		t.Errorf("ats %+v scope %q", p.ATS, p.Scope)
	}
	if p.Location.City == nil || *p.Location.City != "London" || *p.Location.Country != "GB" || p.Remote != "hybrid" {
		t.Errorf("location %+v remote %q", p.Location, p.Remote)
	}
	if p.PublishedAt.Format("2006-01-02") != "2026-12-01" || p.Company.Name != "Lloyds Banking Group" || !strings.Contains(p.HTML, "graduate scheme") {
		t.Errorf("posting %+v", p)
	}
	if jobs.Seniority("", p.Title) != "grad" {
		t.Errorf("seniority")
	}
}

func TestWorkdayDetailsAreFetchedOnce(t *testing.T) {
	src := Board(Workday, "once.wd3.Site", jobs.Company{ID: "once", Name: "Once"})
	c := &wdClient{list: "testdata/workday_list.json", detail: "testdata/workday_detail.json"}
	for i := 0; i < 2; i++ {
		if _, err := Fetch(context.Background(), c, src, fetch.Validators{}, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	if c.posts.Load() != 2 || c.gets.Load() != 3 {
		t.Errorf("posts %d gets %d, want 2 and 3", c.posts.Load(), c.gets.Load())
	}
}

func TestWorkdayRateLimitStopsAndIsNotComplete(t *testing.T) {
	src := Board(Workday, "rl.wd3.Site", jobs.Company{ID: "rl", Name: "RL"})
	c := &wdClient{list: "testdata/workday_list.json", detail: "testdata/workday_detail.json", rateLimitDetailsAfter: 1}
	res, err := Fetch(context.Background(), c, src, fetch.Validators{}, time.Now())
	if err != nil || res.Complete || len(res.Postings) != 1 {
		t.Fatalf("%d postings complete=%v err=%v", len(res.Postings), res.Complete, err)
	}
	if c.gets.Load() != 2 {
		t.Errorf("gets %d: the first 429 must stop the ad fetches", c.gets.Load())
	}
}

func TestWorkdayBadSlug(t *testing.T) {
	src := Source{ID: "workday:x", Kind: Workday, Slug: "x"}
	if _, err := Fetch(context.Background(), &wdClient{}, src, fetch.Validators{}, time.Now()); err == nil {
		t.Error("a slug that is not tenant.wdN.site must fail")
	}
}

// The recorded Lloyds Banking Group response (2026-12-04): the country has a descriptor and no alpha-2 code, the
// hiring organisation is a legal entity name, and endDate is the application deadline.
func TestWorkdayRecordedDetail(t *testing.T) {
	src := Board(Workday, "lbgrec.wd3.LBG_Careers", jobs.Company{ID: "lloyds", Name: "Lloyds Banking Group"})
	c := &wdClient{list: "testdata/workday_list_lbg.json", detail: "testdata/workday_detail_lbg.json"}
	res, err := Fetch(context.Background(), c, src, fetch.Validators{}, time.Now())
	if err != nil || len(res.Postings) != 4 {
		t.Fatalf("%d postings, %v", len(res.Postings), err)
	}
	p := res.Postings[0]
	if p.Company.Name != "Lloyds Banking Group" || p.ATS.JobID != "165392" || p.Title != "Credit Controller - Lloyds Living" {
		t.Errorf("posting %+v", p)
	}
	if p.Location.City == nil || *p.Location.City != "Manchester" || p.Location.Country == nil || *p.Location.Country != "GB" {
		t.Errorf("location %+v", p.Location)
	}
	if p.PublishedAt.Format("2006-01-02") != "2026-12-04" || p.ClosesAt == nil || p.ClosesAt.Format("2006-01-02") != "2026-12-18" {
		t.Errorf("dates %v %v", p.PublishedAt, p.ClosesAt)
	}
}
