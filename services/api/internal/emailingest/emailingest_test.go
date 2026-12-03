package emailingest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestParseFixtures(t *testing.T) {
	for _, c := range []struct {
		file string
		want []Job
	}{
		{"alert_table.html", []Job{
			{Title: "Graduate Software Engineer", Company: "Northwind Ltd", Location: "London, England, United Kingdom (Hybrid)", JobID: "4100000001"},
			{Title: "Backend Engineer (Go)", Company: "Acme Robotics", Location: "Manchester, England, United Kingdom (On-site)", JobID: "4100000002"},
		}},
		{"similar_divs.html", []Job{
			{Title: "Junior Data Engineer", Company: "Fabrikam", Location: "United Kingdom (Remote)", JobID: "4100000003"},
			{Title: "Platform Engineer & SRE", Company: "Smith & Jones Consulting LLP", Location: "Edinburgh, Scotland, United Kingdom", JobID: "4100000004"},
		}},
		// Links off linkedin.com, plain http and lookalike hosts are not
		// jobs; script text never reaches a field; control and zero-width
		// characters are dropped.
		{"hostile.html", []Job{
			{Title: "Machine Learning Engineer, Graduate", Company: "Contoso Analytics", Location: "Cambridge, England, United Kingdom", JobID: "4100000005"},
			{Title: "Security Analyst", Company: "Tailspin Toys", Location: "Bristol, England, United Kingdom", JobID: "4100000006"},
		}},
	} {
		got, err := Parse(bytes.NewReader(fixture(t, c.file)))
		if err != nil {
			t.Fatalf("%s: %v", c.file, err)
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\n got %+v\nwant %+v", c.file, got, c.want)
		}
	}
}

func TestParseRejectsNonAlerts(t *testing.T) {
	for _, h := range []string{
		"",
		"<p>Hi, your order has shipped.</p>",
		`<a href="https://www.linkedin.com/feed/">Feed</a><p>Someone viewed your profile</p>`,
		`<a href="https://evil.example.invalid/jobs/view/4100000001">Job</a><p>Evil · London</p>`,
	} {
		if _, err := Parse(strings.NewReader(h)); !errors.Is(err, ErrFormat) {
			t.Errorf("%q: %v", h, err)
		}
	}
}

func TestSenderOK(t *testing.T) {
	for from, ok := range map[string]bool{
		"LinkedIn Job Alerts <jobalerts-noreply@linkedin.com>": true,
		"jobs-noreply@linkedin.com":                            true,
		"LinkedIn <JOBS-NOREPLY@LINKEDIN.COM>":                 true,
		"LinkedIn <messages-noreply@linkedin.com>":             false,
		"jobalerts-noreply@linkedin.com.evil.example":          false,
		"Someone <jobalerts-noreply@linkedin.co>":              false,
		"": false,
	} {
		if SenderOK(from) != ok {
			t.Errorf("%q: want %v", from, ok)
		}
	}
}

// Golden values from services/ingest/internal/jobs.SimHash: an alert and a
// board posting of the same job must hash identically.
func TestSimHashMatchesIngest(t *testing.T) {
	for _, c := range []struct {
		company, title, city string
		want                 uint64
	}{
		{"Northwind Ltd", "Graduate Software Engineer", "London", 0x87e7e3ff92020758},
		{"Acme Robotics", "Backend Engineer (Go)", "Manchester", 0x0e23b3c7c4b15a2b},
		{"Fabrikam", "Junior Data Engineer", "", 0x8d47f36e86010a18},
	} {
		if got := SimHash(c.company, c.title, c.city); got != c.want {
			t.Errorf("%v: %016x", c, got)
		}
	}
}

func TestReadPlace(t *testing.T) {
	for raw, want := range map[string]Place{
		"London, England, United Kingdom (Hybrid)": {City: "London", Country: "GB", Remote: "hybrid"},
		"United Kingdom (Remote)":                  {Country: "GB", Remote: "remote"},
		"Greater Manchester Area":                  {City: "Manchester", Remote: "unknown"},
		"Berlin, Germany (On-site)":                {City: "Berlin", Country: "DE", Remote: "onsite"},
		"":                                         {Remote: "unknown"},
	} {
		want.Raw = raw
		if got := ReadPlace(raw); got != want {
			t.Errorf("%q: %+v", raw, got)
		}
	}
}

type pub struct{ msgs []map[string]any }

func (p *pub) Publish(_ context.Context, b []byte) error {
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		return err
	}
	p.msgs = append(p.msgs, m)
	return nil
}

type index []Known

func (x index) SharingBand(_ context.Context, bands []string) ([]Known, error) {
	var out []Known
	for _, k := range x {
		h, _ := parseHex64(k.SimHash)
		for _, b := range Bands(h) {
			if contains(bands, b) {
				out = append(out, k)
				break
			}
		}
	}
	return out, nil
}

func contains(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}

const sender = "LinkedIn Job Alerts <jobalerts-noreply@linkedin.com>"

func TestIngestPublishesJobEvents(t *testing.T) {
	p := &pub{}
	now := time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)
	s := &Service{Index: index{}, Events: p, Now: func() time.Time { return now }}
	res, err := s.Ingest(context.Background(), sender, bytes.NewReader(fixture(t, "alert_table.html")))
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Published) != 2 || len(res.Duplicates) != 0 || len(p.msgs) != 2 {
		t.Fatalf("%+v, %d msgs", res, len(p.msgs))
	}
	e := p.msgs[0]
	key := "simhash:87e7e3ff92020758"
	want := map[string]any{
		"event_id": EventID(key), "kind": "job", "source": "linkedin_alert", "source_id": "4100000001",
		"url": "https://www.linkedin.com/jobs/view/4100000001", "apply_url": "https://www.linkedin.com/jobs/view/4100000001",
		"title": "Graduate Software Engineer", "text": "Graduate Software Engineer", "canonical_key": key,
		"lifecycle": "opened", "remote": "hybrid", "seniority": "unknown", "published_at": "2026-12-03T09:00:00Z",
	}
	for k, v := range want {
		if e[k] != v {
			t.Errorf("%s = %v, want %v", k, e[k], v)
		}
	}
	if res.Published[0] != EventID(key) {
		t.Errorf("result id %s", res.Published[0])
	}
	loc := e["location"].(map[string]any)
	if loc["city"] != "London" || loc["country"] != "GB" {
		t.Errorf("location %v", loc)
	}
	if c := e["company"].(map[string]any); c["name"] != "Northwind Ltd" || c["id"] != "northwind" {
		t.Errorf("company %v", c)
	}
	// Same email again (Gmail label failed, script retried): same event ids.
	res2, _ := s.Ingest(context.Background(), sender, bytes.NewReader(fixture(t, "alert_table.html")))
	if !reflect.DeepEqual(res2.Published, res.Published) {
		t.Errorf("retry ids %v vs %v", res2.Published, res.Published)
	}
}

func TestIngestCollapsesIntoBoardEvent(t *testing.T) {
	p := &pub{}
	board := Known{EventID: "board0000000001", Kind: "job", CanonicalKey: "greenhouse:northwind:77", Lifecycle: "opened",
		SimHash: "87e7e3ff92020758", Title: "Graduate Software Engineer"}
	board.Company.Name = "Northwind"
	// Same company and title, city written differently: SimHashes far apart.
	renamed := Known{EventID: "board0000000002", Kind: "job", CanonicalKey: "lever:acme:9", Lifecycle: "opened",
		SimHash: "0e23b3c7c4b15a2b", Title: "Backend Engineer (Go)"}
	renamed.Company.Name = "Acme Robotics Ltd"
	s := &Service{Index: index{board, renamed}, Events: p, Now: time.Now}
	res, err := s.Ingest(context.Background(), sender, bytes.NewReader(fixture(t, "alert_table.html")))
	if err != nil {
		t.Fatal(err)
	}
	if len(p.msgs) != 0 || !reflect.DeepEqual(res.Duplicates, []string{"board0000000001", "board0000000002"}) {
		t.Fatalf("%+v, %d published", res, len(p.msgs))
	}
	// A closed board job no longer stands for the alert's job.
	board.Lifecycle = "closed"
	s.Index = index{board}
	res, _ = s.Ingest(context.Background(), sender, bytes.NewReader(fixture(t, "alert_table.html")))
	if len(res.Published) != 2 {
		t.Fatalf("%+v", res)
	}
}

func TestIngestRejects(t *testing.T) {
	p := &pub{}
	s := &Service{Index: index{}, Events: p, Now: time.Now}
	ok := fixture(t, "alert_table.html")
	big := append(bytes.Repeat([]byte(" "), MaxBody), ok...)
	for _, c := range []struct {
		from string
		body []byte
		want error
	}{
		{"Friend <friend@example.org>", ok, ErrSender},
		{"", ok, ErrSender},
		{sender, []byte("<p>Your order has shipped</p>"), ErrFormat},
		{sender, big, ErrSize},
	} {
		if _, err := s.Ingest(context.Background(), c.from, bytes.NewReader(c.body)); !errors.Is(err, c.want) {
			t.Errorf("%q: %v, want %v", c.from, err, c.want)
		}
	}
	if len(p.msgs) != 0 {
		t.Fatalf("published %d", len(p.msgs))
	}
}
