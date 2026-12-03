package capture

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
)

func TestParseAllowlistAndIDs(t *testing.T) {
	ok := map[string]Ref{
		"https://boards.greenhouse.io/acme/jobs/123?gh_src=x":                       {Greenhouse, "acme", "123"},
		"https://job-boards.greenhouse.io/gocardless/jobs/7525953":                  {Greenhouse, "gocardless", "7525953"},
		"https://boards.greenhouse.io/embed/job_app?for=acme&token=42":              {Greenhouse, "acme", "42"},
		"https://jobs.lever.co/acme/0b1c2d3e-aaaa-bbbb-cccc-0123456789ab/apply":     {Lever, "acme", "0b1c2d3e-aaaa-bbbb-cccc-0123456789ab"},
		"https://jobs.ashbyhq.com/fictionalco/aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee": {Ashby, "fictionalco", "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"},
		"https://apply.workable.com/fictional-co/j/AB12CD34EF/":                     {Workable, "fictional-co", "AB12CD34EF"},
	}
	for u, want := range ok {
		if got, k := Parse(u); !k || got != want {
			t.Errorf("%s: %+v %v", u, got, k)
		}
	}
	for _, u := range []string{
		"https://www.linkedin.com/jobs/view/123",
		"https://the-trackr.com/uk-technology/x",
		"https://boards.greenhouse.io.evil.example/acme/jobs/1",
		"https://evil.example/boards.greenhouse.io/acme/jobs/1",
		"https://boards.greenhouse.io/acme/jobs/1x",
		"https://boards.greenhouse.io:8443/acme/jobs/1",
		"https://user@jobs.lever.co/acme/0b1c2d3e-aaaa",
		"https://boards.greenhouse.io/..%2f..%2fx/jobs/1",
		"https://jobs.lever.co/acme",
		"file:///etc/passwd",
		"https://apply.workable.com/acme/",
	} {
		if r, k := Parse(u); k {
			t.Errorf("%s parsed as %+v", u, r)
		}
	}
}

// fixtures serves testdata by API URL and records what was requested.
type fixtures struct {
	files map[string]string
	asked []string
	reply func(*http.Request) *http.Response
}

func (f *fixtures) RoundTrip(r *http.Request) (*http.Response, error) {
	f.asked = append(f.asked, r.URL.String())
	if f.reply != nil {
		return f.reply(r), nil
	}
	name, ok := f.files[r.URL.String()]
	if !ok {
		return &http.Response{StatusCode: 404, Body: io.NopCloser(strings.NewReader("{}")), Request: r}, nil
	}
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		return nil, err
	}
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(b))), Request: r}, nil
}

func client(f *fixtures) *Client { return &Client{HTTP: &http.Client{Transport: f}} }

func TestFetchEachATSFromItsAPI(t *testing.T) {
	f := &fixtures{files: map[string]string{
		"https://boards-api.greenhouse.io/v1/boards/gocardless/jobs/7525953":      "greenhouse_one.json",
		"https://api.ashbyhq.com/posting-api/job-board/fictionalco":               "ashby_board.json",
		"https://apply.workable.com/api/v2/accounts/fictional-co/jobs/AB12CD34EF": "workable_one.json",
	}}
	c := client(f)
	ctx := context.Background()
	p, err := c.Fetch(ctx, Ref{Greenhouse, "gocardless", "7525953"})
	if err != nil || p.Title != "Data Science Manager" || p.Company != "GoCardless" || p.Location != "London, UK" || strings.Contains(p.Text, "<") || p.PublishedAt.IsZero() {
		t.Fatalf("greenhouse %+v %v", p, err)
	}
	p, err = c.Fetch(ctx, Ref{Ashby, "fictionalco", "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"})
	if err != nil || p.Title != "Graduate ML Engineer" || p.Company != "Fictionalco" || p.Text != "Requirements\n- Python\n- PyTorch & CUDA" {
		t.Fatalf("ashby %+v %v", p, err)
	}
	if _, err := c.Fetch(ctx, Ref{Ashby, "fictionalco", "99999999-0000-0000-0000-000000000000"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("ashby missing id: %v", err)
	}
	p, err = c.Fetch(ctx, Ref{Workable, "fictional-co", "AB12CD34EF"})
	if err != nil || p.Title != "Graduate Software Engineer" || p.Location != "London, United Kingdom" || !strings.Contains(p.Text, "Requirements") {
		t.Fatalf("workable %+v %v", p, err)
	}
	if _, err := c.Fetch(ctx, Ref{Greenhouse, "acme", "1"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("404: %v", err)
	}
}

func TestFetchLeverFixture(t *testing.T) {
	f := &fixtures{reply: func(r *http.Request) *http.Response {
		b, _ := os.ReadFile("testdata/lever_one.json")
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(b))), Request: r}
	}}
	p, err := client(f).Fetch(context.Background(), Ref{Lever, "palantir", "0b1c2d3e-aaaa-bbbb-cccc-0123456789ab"})
	if err != nil || p.Title == "" || p.Text == "" || p.Company != "Palantir" {
		t.Fatalf("lever %+v %v", p, err)
	}
	if f.asked[0] != "https://api.lever.co/v0/postings/palantir/0b1c2d3e-aaaa-bbbb-cccc-0123456789ab" {
		t.Fatalf("asked %v", f.asked)
	}
}

func TestFetchFollowsNoRedirectAndCapsSize(t *testing.T) {
	f := &fixtures{reply: func(r *http.Request) *http.Response {
		h := http.Header{}
		h.Set("Location", "http://169.254.169.254/computeMetadata/v1/")
		return &http.Response{StatusCode: 302, Header: h, Body: io.NopCloser(strings.NewReader("")), Request: r}
	}}
	if _, err := client(f).Fetch(context.Background(), Ref{Greenhouse, "acme", "1"}); err == nil || len(f.asked) != 1 {
		t.Fatalf("redirect: err %v asked %v", err, f.asked)
	}
	big := &fixtures{reply: func(r *http.Request) *http.Response {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(io.LimitReader(zeros{}, MaxBody+10)), Request: r}
	}}
	if _, err := client(big).Fetch(context.Background(), Ref{Greenhouse, "acme", "1"}); err == nil || !strings.Contains(err.Error(), "over") {
		t.Fatalf("size cap: %v", err)
	}
}

type zeros struct{}

func (zeros) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = ' '
	}
	return len(p), nil
}
