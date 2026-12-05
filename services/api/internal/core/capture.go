package core

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/capture"
	"github.com/esharif20/wavelength/services/api/internal/store"
)

// Fetcher reads one ATS posting (capture.Client in production).
type Fetcher interface {
	Fetch(ctx context.Context, r capture.Ref) (capture.Posting, error)
}

// CaptureInput is POST /jobs/capture: a link, pasted text, or both. Title
// and Company override what is read from the posting or the text.
type CaptureInput struct {
	URL       string `json:"url"`
	Title     string `json:"title"`
	Company   string `json:"company"`
	Text      string `json:"text"`
	State     string `json:"state"`
	AppliedAt string `json:"applied_at"`
}

type CaptureResult struct {
	EventID       string `json:"event_id"`
	ApplicationID string `json:"application_id"`
	State         string `json:"state"`
	Title         string `json:"title"`
	Company       string `json:"company"`
	// Fetched says the text came from the ATS's API, not the owner.
	Fetched bool `json:"fetched"`
}

var bareURL = regexp.MustCompile(`^https?://\S+$`)

// CaptureJob adds one job the owner found elsewhere (JR-45). A Greenhouse,
// Lever, Ashby or Workable posting link is read through that ATS's public
// API, keyed like ingest keys it so the next board sweep is the same Event,
// and the company's board is registered for that sweep. Any other link is
// stored only, never fetched, with the owner's text supplying the ad.
func (s *Service) CaptureJob(ctx context.Context, uid string, in CaptureInput) (CaptureResult, error) {
	in.Title, in.Company, in.Text = strings.TrimSpace(in.Title), strings.TrimSpace(in.Company), strings.TrimSpace(in.Text)
	if in.URL == "" && bareURL.MatchString(in.Text) {
		in.URL, in.Text = in.Text, ""
	}
	link, err := cleanURL(in.URL)
	if err != nil {
		return CaptureResult{}, err
	}
	if len(in.Title) > 200 || len(in.Company) > 200 || len(in.Text) > 20000 {
		return CaptureResult{}, errf("invalid", "title and company are up to 200 characters, text up to 20000")
	}
	j := ownJob{Source: "capture", URL: link, State: in.State}
	switch in.State {
	case "", "new":
		j.State = "new"
	case "applied":
		at := s.now().UTC()
		if in.AppliedAt != "" {
			t, err := time.Parse("2006-01-02", in.AppliedAt)
			if err != nil {
				if t, err = time.Parse(time.RFC3339, in.AppliedAt); err != nil {
					return CaptureResult{}, errf("invalid", "applied_at is a date (YYYY-MM-DD)")
				}
			}
			at = t.UTC()
		}
		j.AppliedAt = &at
	default:
		return CaptureResult{}, errf("invalid", "state is new or applied")
	}

	var board *capture.Ref
	if ref, ok := capture.Parse(link); ok && s.Capture != nil {
		p, err := s.Capture.Fetch(ctx, ref)
		switch {
		case err == nil:
			j.Key, j.Title, j.Company, j.Text, j.Location, j.PublishedAt = ref.Key(), p.Title, p.Company, p.Text, p.Location, p.PublishedAt
			if p.URL != "" {
				j.URL = p.URL
			}
			board = &ref
		case errors.Is(err, capture.ErrNotFound) && in.Text == "":
			return CaptureResult{}, errf("not_found", "%s has no open posting at that link; paste the ad text instead", ref.Type)
		case in.Text == "":
			slog.Warn("capture fetch failed", "ats", ref.Type, "err", err)
			return CaptureResult{}, errf("model_unavailable", "could not read the posting from %s; paste the ad text instead", ref.Type)
		default:
			slog.Warn("capture fetch failed, using pasted text", "ats", ref.Type, "err", err)
		}
	}
	if board == nil {
		t, c := ReadAd(in.Text, in.Title, link)
		j.Title, j.Company, j.Text = t, c, in.Text
		if j.Text == "" {
			j.Text = j.Title
		}
		if j.Title == "" {
			return CaptureResult{}, errf("invalid", "paste the ad text, or a Greenhouse, Lever, Ashby or Workable link")
		}
		if in.Company != "" {
			j.Company = in.Company
		}
		if j.Company == "" {
			return CaptureResult{}, errf("invalid", "no company found in the text; add a line 'Company: <name>'")
		}
		j.Key = "capture:" + hexSum(normWords(j.Company), "|", normWords(j.Title), "|", normWords(j.Text))[:16]
	}
	// An owner-typed title wins over the posting's; for text, ReadAd has
	// already read it (it may be a page title with the site and company).
	if in.Title != "" && board != nil {
		j.Title = in.Title
	}
	if in.Company != "" {
		j.Company = in.Company
	}
	if board != nil {
		j.CompanyID = companyID(j.Company)
	}
	// Read before publishing: what counts is whether a sweep had the job
	// before the owner found it (JR-38a).
	eventID := hexSum("job:", j.Key)[:16]
	seen, err := s.Store.EventFirstSeen(ctx, eventID)
	if err != nil {
		return CaptureResult{}, err
	}
	a, err := s.addJob(ctx, uid, j)
	if err != nil {
		return CaptureResult{}, err
	}
	now := s.now().UTC()
	sg := store.NewSighting(uid, eventID, "capture", now, seen.First)
	sg.CompanyID, sg.Company, sg.Title, sg.CreatedAt = or(j.CompanyID, normWords(j.Company)), j.Company, j.Title, now
	if !seen.First.IsZero() {
		sg.OursSource, sg.PostedAt = seen.Source, seen.PublishedAt
	}
	if err := s.Store.CreateSighting(ctx, sg); err != nil && !errors.Is(err, store.ErrExists) {
		return CaptureResult{}, fmt.Errorf("record capture sighting: %w", err)
	}
	if board != nil {
		// Best effort: the job is already filed; a missed registration only
		// means the board is not swept until someone captures it again.
		if err := s.Store.RegisterBoard(ctx, j.CompanyID, j.Company, board.Type, board.Slug); err != nil {
			slog.Warn("capture: register board", "ats", board.Type, "err", err)
		}
	}
	return CaptureResult{EventID: a.EventID, ApplicationID: a.ID, State: a.State, Title: j.Title, Company: j.Company, Fetched: board != nil}, nil
}

// companyID matches ingest's seed.CompanyID: lowercase alphanumeric tokens
// joined by "-", trailing corporate suffixes dropped, so a captured
// company is the same companies doc the seed writes.
func companyID(name string) string {
	toks := strings.FieldsFunc(strings.ToLower(name), func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9')
	})
	for len(toks) > 1 && corpSuffix[toks[len(toks)-1]] {
		toks = toks[:len(toks)-1]
	}
	return strings.Join(toks, "-")
}

var corpSuffix = map[string]bool{"ltd": true, "limited": true, "plc": true, "llp": true, "inc": true, "uk": true, "group": true, "llc": true}

var (
	companyLine = regexp.MustCompile(`(?i)^(company|employer|organisation|organization)\s*[:\-]\s*(.{1,120})$`)
	titleLine   = regexp.MustCompile(`(?i)^(job title|title|role|position)\s*[:\-]\s*(.{1,200})$`)
	hiringRe    = regexp.MustCompile(`^(.{1,80}?) hiring (.{1,150}?)(?: in .{1,80})?$`)
	atRe        = regexp.MustCompile(`^(.{1,150}?) at (.{1,80})$`)
	// A page's structured data (schema.org JobPosting) names the employer exactly.
	ldOrg = regexp.MustCompile(`"hiringOrganization"\s*:\s*\{[^{}]*?"name"\s*:\s*"([^"]{1,120})"`)
	// "... at <Company>" inside a line ("Join the data team at Fernhill Logistics."): capitalised words after "at".
	atInLine = regexp.MustCompile(`\bat ((?:[A-Z][\w&'.-]*)(?: (?:[A-Z][\w&'.-]*|&|of|and)){0,4})`)
	// "<Title>, <Company>" on the first line, when the part before the comma ends in a role word.
	roleComma = regexp.MustCompile(`(?i)^(.{2,120}?\b(?:engineer|developer|scientist|analyst|manager|designer|lead|intern|graduate|architect|consultant|researcher|specialist|administrator|technician|officer))\s*,\s*(.{2,80})$`)
	siteSuffix  = regexp.MustCompile(`(?i)\s+[|\-–—]\s+(linkedin|indeed|glassdoor|greenhouse|lever|ashby|workable|wellfound|the trackr|trackr)\s*$`)
)

// noCompanyHosts are job sites whose host names the site, not the employer.
var noCompanyHosts = map[string]bool{"linkedin": true, "the-trackr": true, "indeed": true, "glassdoor": true,
	"greenhouse": true, "lever": true, "ashbyhq": true, "workable": true, "google": true, "wellfound": true, "otta": true}

// ReadAd finds a title and company in text the owner pasted (or a page
// title): explicit "Company:" / "Title:" lines first, then "<Co> hiring
// <Title>" (LinkedIn) and "<Title> at <Co>", then the first line as the
// title and a short second line as the company, then the link's host.
// title and company win when given.
func ReadAd(text, title, link string) (string, string) {
	var lines []string
	for _, l := range strings.Split(text, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			lines = append(lines, l)
		}
	}
	t, c := "", ""
	for _, l := range lines {
		if m := companyLine.FindStringSubmatch(l); m != nil && c == "" {
			c = strings.TrimSpace(m[2])
		}
		if m := titleLine.FindStringSubmatch(l); m != nil && t == "" {
			t = strings.TrimSpace(m[2])
		}
	}
	head := title
	if head == "" && len(lines) > 0 {
		head = lines[0]
	}
	head = strings.TrimSpace(siteSuffix.ReplaceAllString(head, ""))
	if m := ldOrg.FindStringSubmatch(text); m != nil && c == "" {
		c = strings.TrimSpace(m[1])
	}
	if m := hiringRe.FindStringSubmatch(head); m != nil {
		c, head = or(c, m[1]), m[2]
	} else if m := atRe.FindStringSubmatch(head); m != nil {
		c, head = or(c, m[2]), m[1]
	} else if m := roleComma.FindStringSubmatch(head); m != nil && title == "" {
		c, head = or(c, m[2]), m[1]
	}
	// Live 08:28: a pasted ad's second line ("Data engineer, remote within the UK.") became the company. An
	// "at <Company>" in the ad's opening lines comes before that guess.
	for i, l := range lines {
		if c != "" || i > 5 {
			break
		}
		if m := atInLine.FindStringSubmatch(l); m != nil && i > 0 {
			c = strings.TrimRight(m[1], ".")
		}
	}
	if t == "" && len(head) <= 200 && !companyLine.MatchString(head) {
		t = head
	}
	// A short second line is the company only when it reads as a name, not a sentence (no closing full stop).
	if c == "" && title == "" && len(lines) > 1 && len(lines[1]) <= 60 && !titleLine.MatchString(lines[1]) && !strings.HasSuffix(lines[1], ".") {
		c = lines[1]
	}
	if c == "" && link != "" {
		if u, err := url.Parse(link); err == nil {
			parts := strings.Split(strings.TrimPrefix(strings.ToLower(u.Hostname()), "www."), ".")
			for _, p := range parts {
				if p != "careers" && p != "jobs" && p != "apply" && p != "boards" && !noCompanyHosts[p] && len(parts) > 1 && p != parts[len(parts)-1] {
					c = strings.ToUpper(p[:1]) + p[1:]
					break
				}
			}
		}
	}
	return strings.TrimSpace(t), strings.TrimSpace(c)
}

func or(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
