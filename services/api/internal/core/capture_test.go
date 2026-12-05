package core_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/capture"
	"github.com/esharif20/wavelength/services/api/internal/core"
	"github.com/esharif20/wavelength/services/api/internal/testutil"
)

type fakeATS struct {
	asked []capture.Ref
	p     capture.Posting
	err   error
}

func (f *fakeATS) Fetch(_ context.Context, r capture.Ref) (capture.Posting, error) {
	f.asked = append(f.asked, r)
	return f.p, f.err
}

func TestCaptureATSLinkFetchesKeysLikeIngestAndRegistersBoard(t *testing.T) {
	e := testutil.New()
	profileFor(t, e)
	ats := &fakeATS{p: capture.Posting{Title: "Graduate Software Engineer", Company: "Fictional Co Ltd", Location: "London",
		Text: "Requirements\n- Go\n- Kubernetes", URL: "https://job-boards.greenhouse.io/fictionalco/jobs/42",
		PublishedAt: time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC)}}
	e.Core.Capture = ats
	// A sweep had this posting a day before the owner captured it.
	e.Store.SeenEvent(eventIDOf("greenhouse:fictionalco:42"), "greenhouse", e.Clock.Now().Add(-24*time.Hour))
	res, err := e.Core.CaptureJob(ctx, "alice", core.CaptureInput{URL: "https://boards.greenhouse.io/fictionalco/jobs/42?gh_src=li"})
	if err != nil || !res.Fetched || res.State != "new" || res.Title != "Graduate Software Engineer" || res.Company != "Fictional Co Ltd" {
		t.Fatalf("%+v %v", res, err)
	}
	if len(ats.asked) != 1 || ats.asked[0] != (capture.Ref{Type: "greenhouse", Slug: "fictionalco", JobID: "42"}) {
		t.Fatalf("asked %+v", ats.asked)
	}
	var ev map[string]any
	_ = json.Unmarshal(e.Events.Msgs[len(e.Events.Msgs)-1], &ev)
	if ev["source"] != "capture" || ev["canonical_key"] != "greenhouse:fictionalco:42" || ev["published_at"] != "2026-11-20T00:00:00Z" {
		t.Fatalf("event %v", ev)
	}
	if reqs, _ := ev["requirements"].([]any); len(reqs) != 2 {
		t.Fatalf("requirements %v", ev["requirements"])
	}
	if c, _ := ev["company"].(map[string]any); c["id"] != "fictional-co" {
		t.Fatalf("company %v", ev["company"])
	}
	if sg := e.Store.Sightings("alice"); len(sg) != 1 || sg[0].Source != "capture" || sg[0].EventID != res.EventID || sg[0].LeadS == nil || *sg[0].LeadS < 23*3600 || sg[0].OursSource != "greenhouse" {
		t.Fatalf("sightings %+v", sg)
	}
	if e.Store.Boards["fictional-co"] != "greenhouse:fictionalco" {
		t.Fatalf("boards %v", e.Store.Boards)
	}
	// Captured again as applied elsewhere: same Event, application moves.
	res2, err := e.Core.CaptureJob(ctx, "alice", core.CaptureInput{URL: "https://boards.greenhouse.io/fictionalco/jobs/42", State: "applied", AppliedAt: "2026-11-30"})
	if err != nil || res2.EventID != res.EventID || res2.State != "applied" {
		t.Fatalf("%+v %v", res2, err)
	}
	apps, _ := e.Core.ListApplications(ctx, "alice")
	if len(apps) != 1 || apps[0].AppliedAt == nil || apps[0].AppliedAt.Format("2006-01-02") != "2026-11-30" {
		t.Fatalf("apps %+v", apps)
	}
}

func TestCaptureNeverFetchesOtherSites(t *testing.T) {
	e := testutil.New()
	profileFor(t, e)
	ats := &fakeATS{}
	e.Core.Capture = ats
	res, err := e.Core.CaptureJob(ctx, "alice", core.CaptureInput{URL: "https://www.linkedin.com/jobs/view/123",
		Title: "Acme Rail hiring Graduate Engineer in London | LinkedIn", Text: "We run trains.\n- Python"})
	if err != nil || res.Fetched || len(ats.asked) != 0 {
		t.Fatalf("%+v %v asked %v", res, err, ats.asked)
	}
	if res.Title != "Graduate Engineer" || res.Company != "Acme Rail" {
		t.Fatalf("read %+v", res)
	}
	if sg := e.Store.Sightings("alice"); len(sg) != 1 || sg[0].LeadS != nil || sg[0].OursFirst != nil {
		t.Fatalf("missed job sighting %+v", sg)
	}
	// A link alone with no text and no title is refused, not fetched.
	if _, err := e.Core.CaptureJob(ctx, "alice", core.CaptureInput{Text: "https://the-trackr.com/uk/job/9"}); codeOf(err) != "invalid" || len(ats.asked) != 0 {
		t.Fatalf("bare trackr link: %v", err)
	}
}

func TestCaptureFetchFailure(t *testing.T) {
	e := testutil.New()
	profileFor(t, e)
	e.Core.Capture = &fakeATS{err: capture.ErrNotFound}
	link := "https://jobs.lever.co/acme/0b1c2d3e-aaaa-bbbb-cccc-0123456789ab"
	if _, err := e.Core.CaptureJob(ctx, "alice", core.CaptureInput{URL: link}); codeOf(err) != "not_found" {
		t.Fatalf("closed posting: %v", err)
	}
	e.Core.Capture = &fakeATS{err: errors.New("timeout")}
	res, err := e.Core.CaptureJob(ctx, "alice", core.CaptureInput{URL: link, Text: "Platform Engineer\nAcme\n- Go"})
	if err != nil || res.Fetched || res.Company != "Acme" {
		t.Fatalf("fallback to text: %+v %v", res, err)
	}
}

func TestCaptureValidates(t *testing.T) {
	e := testutil.New()
	profileFor(t, e)
	for _, in := range []core.CaptureInput{
		{Text: "Engineer\n- Go", State: "shortlisted"},
		{Text: "Engineer\nAcme", State: "applied", AppliedAt: "yesterday"},
		{URL: "javascript:alert(1)", Text: "x\ny"},
		{},
	} {
		if _, err := e.Core.CaptureJob(ctx, "alice", in); codeOf(err) != "invalid" {
			t.Errorf("%+v: %v", in, err)
		}
	}
}

func eventIDOf(key string) string {
	h := sha256.Sum256([]byte("job:" + key))
	return hex.EncodeToString(h[:])[:16]
}

func TestReadAd(t *testing.T) {
	for _, c := range []struct{ text, title, link, t, co string }{
		{"Senior Engineer at Fictional Co\nWe build things", "", "", "Senior Engineer", "Fictional Co"},
		{"Role: Data Engineer\nCompany: Fictional Co\n- SQL", "", "", "Data Engineer", "Fictional Co"},
		{"Platform Engineer\nAcme\nMore text here", "", "", "Platform Engineer", "Acme"},
		{"", "ML Engineer - LinkedIn", "https://careers.fictionalco.com/jobs/1", "ML Engineer", "Fictionalco"},
		{"", "ML Engineer", "https://www.linkedin.com/jobs/view/1", "ML Engineer", ""},
		// Live 08:28: "<Title>, <Company>", and a sentence on line 2 is not a company.
		{"Data Engineer, Northgate Analytics (fictional)\n\nData engineer, remote within the UK.\n- SQL", "", "", "Data Engineer", "Northgate Analytics (fictional)"},
		{"Backend Engineer\nWe are hiring.\nJoin the platform team at Fernhill Logistics.", "", "", "Backend Engineer", "Fernhill Logistics"},
		{"Backend Engineer\nA remote role.", "", "", "Backend Engineer", ""},
		{"Backend Engineer\n" + `{"@type":"JobPosting","hiringOrganization":{"@type":"Organization","name":"Harbourline Data"}}`, "", "", "Backend Engineer", "Harbourline Data"},
	} {
		if t2, co := core.ReadAd(c.text, c.title, c.link); t2 != c.t || co != c.co {
			t.Errorf("%q/%q: got %q %q", c.text, c.title, t2, co)
		}
	}
}
