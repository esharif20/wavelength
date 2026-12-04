package resolve

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/esharif20/wavelength/services/ingest/internal/fetch"
	"github.com/esharif20/wavelength/services/ingest/internal/jobs"
	"github.com/esharif20/wavelength/services/ingest/internal/sources"
)

// One server plays every host: /h/<host>/<path>.
func site(t *testing.T) *httptest.Server {
	var srv *httptest.Server
	file := func(name string) string {
		b, err := os.ReadFile("../sources/testdata/" + name)
		if err != nil {
			t.Fatal(err)
		}
		return strings.ReplaceAll(string(b), "{{base}}", srv.URL+"/h/careers.beta.com")
	}
	pages := map[string]func() string{
		"/h/acme.com/careers":             func() string { return `<a href="https://job-boards.greenhouse.io/acme">Open roles</a>` },
		"/gh/acme":                        func() string { return file("greenhouse.json") },
		"/h/beta.com/careers":             func() string { return `<a href="https://careers.beta.com/global/en">Careers</a>` },
		"/h/careers.beta.com/careers":     func() string { return `<script src="https://cdn.phenompeople.com/x.js"></script>` },
		"/h/careers.beta.com/robots.txt":  func() string { return file("jsonld_robots.txt") },
		"/h/careers.beta.com/sitemap.xml": func() string { return file("jsonld_sitemap.xml") },
		"/h/careers.beta.com/global/en/job/TAKEGLOBALR051960ENGLOBAL/Loyalty-Growth-Manager":                 func() string { return file("jsonld_phenom.html") },
		"/h/careers.beta.com/BTGroup/job/Cheltenham-Software-Engineering-Professional-GL50-1BA/55445-en_GB/": func() string { return file("jsonld_sf.html") },
		"/h/delta.com/careers": func() string { return `<iframe src="https://careers-delta.icims.com/jobs"></iframe>` },
	}
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/h/gamma.com") {
			http.Error(w, "forbidden", 403)
			return
		}
		f, ok := pages[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte(f()))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestResolve(t *testing.T) {
	srv := site(t)
	c := fetch.New("wavelength-test")
	c.Interval = 0
	r := Resolver{
		Getter: c,
		Base:   func(host string) string { return srv.URL + "/h/" + host },
		Board: func(kind, slug string) sources.Source {
			s := sources.Board(kind, slug, jobs.Company{ID: slug, Name: slug})
			switch kind {
			case sources.Greenhouse:
				s.URL = srv.URL + "/gh/" + slug
			case sources.JSONLD:
				s.URL = srv.URL + "/h/" + slug + "/robots.txt"
			}
			return s
		},
	}
	cases := []struct {
		domain, class, ats, slug string
		seed                     bool
	}{
		{"acme.com", ClassA, sources.Greenhouse, "acme", true},
		{"beta.com", ClassB, sources.JSONLD, "", true},
		{"gamma.com", ClassD, "", "", false},
		{"delta.com", ClassC, "icims", "", false},
	}
	for _, tc := range cases {
		got := r.Resolve(context.Background(), tc.domain, "")
		if got.Class != tc.class || got.ATS != tc.ats || (tc.slug != "" && got.Slug != tc.slug) || (got.Seed != nil) != tc.seed {
			t.Errorf("%s: %+v", tc.domain, got)
		}
		if got.Reason == "" {
			t.Errorf("%s: no reason", tc.domain)
		}
	}
}
