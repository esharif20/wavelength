// Package capture reads one job posting the owner captured by link. Only
// Greenhouse, Lever, Ashby and Workable postings are fetched, and only
// through each ATS's public API: the request URL is built from the parsed
// host allowlist plus the extracted slug and id, never from the supplied
// URL, so a captured link cannot point the api at an arbitrary host.
package capture

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

const (
	Greenhouse = "greenhouse"
	Lever      = "lever"
	Ashby      = "ashby"
	Workable   = "workable"
)

// MaxBody caps a response. Ashby has no single-posting endpoint, so its
// whole board is read; boards seen so far are well under this.
const MaxBody = 8 << 20

// ErrNotFound means the ATS has no such posting (closed or wrong id).
var ErrNotFound = errors.New("posting not found")

// Ref names one posting on one ATS board.
type Ref struct {
	Type, Slug, JobID string
}

// Key is the canonical_key ingest gives the same posting, so a capture and
// a later board sweep are one Event.
func (r Ref) Key() string { return r.Type + ":" + r.Slug + ":" + r.JobID }

// Posting is the plain-text posting.
type Posting struct {
	Title, Company, Location, Text, URL string
	PublishedAt                         time.Time
}

var (
	slugRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,99}$`)
	digits = regexp.MustCompile(`^[0-9]{1,20}$`)
	uuidRe = regexp.MustCompile(`^[0-9a-fA-F-]{8,64}$`)
	codeRe = regexp.MustCompile(`^[A-Za-z0-9]{4,32}$`)
)

// Parse returns the posting a link names, or false when the link is not a
// single posting on a supported ATS.
func Parse(raw string) (Ref, bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Port() != "" || u.User != nil {
		return Ref{}, false
	}
	parts := strings.FieldsFunc(u.Path, func(r rune) bool { return r == '/' })
	host := strings.ToLower(u.Hostname())
	var ref Ref
	switch host {
	case "boards.greenhouse.io", "job-boards.greenhouse.io":
		q := u.Query()
		switch {
		case len(parts) >= 3 && parts[1] == "jobs":
			ref = Ref{Greenhouse, parts[0], parts[2]}
		case q.Get("for") != "" && q.Get("token") != "":
			ref = Ref{Greenhouse, q.Get("for"), q.Get("token")}
		default:
			return Ref{}, false
		}
		if !digits.MatchString(ref.JobID) {
			return Ref{}, false
		}
	case "jobs.lever.co":
		if len(parts) < 2 || !uuidRe.MatchString(parts[1]) {
			return Ref{}, false
		}
		ref = Ref{Lever, parts[0], parts[1]}
	case "jobs.ashbyhq.com":
		if len(parts) < 2 || !uuidRe.MatchString(parts[1]) {
			return Ref{}, false
		}
		ref = Ref{Ashby, parts[0], parts[1]}
	case "apply.workable.com":
		if len(parts) < 3 || parts[1] != "j" || !codeRe.MatchString(parts[2]) {
			return Ref{}, false
		}
		ref = Ref{Workable, parts[0], parts[2]}
	default:
		return Ref{}, false
	}
	if !slugRe.MatchString(ref.Slug) {
		return Ref{}, false
	}
	return ref, true
}

// apiURL is built from constants plus the escaped slug and id only.
func apiURL(r Ref) string {
	s, id := url.PathEscape(r.Slug), url.PathEscape(r.JobID)
	switch r.Type {
	case Greenhouse:
		return "https://boards-api.greenhouse.io/v1/boards/" + s + "/jobs/" + id
	case Lever:
		return "https://api.lever.co/v0/postings/" + s + "/" + id
	case Ashby:
		return "https://api.ashbyhq.com/posting-api/job-board/" + s
	case Workable:
		return "https://apply.workable.com/api/v2/accounts/" + s + "/jobs/" + id
	}
	return ""
}

// Client fetches postings. HTTP is used as given except that redirects are
// never followed.
type Client struct {
	HTTP *http.Client
}

func NewClient() *Client { return &Client{HTTP: &http.Client{Timeout: 10 * time.Second}} }

// Fetch reads the posting r names from its ATS's public API.
func (c *Client) Fetch(ctx context.Context, r Ref) (Posting, error) {
	u := apiURL(r)
	if u == "" {
		return Posting{}, fmt.Errorf("capture: unsupported ats %q", r.Type)
	}
	hc := *c.HTTP
	hc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return Posting{}, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := hc.Do(req)
	if err != nil {
		return Posting{}, fmt.Errorf("capture: fetch %s: %w", r.Type, err)
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return Posting{}, ErrNotFound
	case resp.StatusCode != http.StatusOK:
		return Posting{}, fmt.Errorf("capture: %s returned %d", r.Type, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, MaxBody+1))
	if err != nil {
		return Posting{}, fmt.Errorf("capture: read %s: %w", r.Type, err)
	}
	if len(body) > MaxBody {
		return Posting{}, fmt.Errorf("capture: %s response over %d bytes", r.Type, MaxBody)
	}
	p, err := decode(r, body)
	if err != nil {
		return Posting{}, err
	}
	if strings.TrimSpace(p.Title) == "" {
		return Posting{}, ErrNotFound
	}
	if p.Company == "" {
		p.Company = companyFromSlug(r.Slug)
	}
	return p, nil
}

func decode(r Ref, body []byte) (Posting, error) {
	bad := func(err error) (Posting, error) { return Posting{}, fmt.Errorf("capture: decode %s: %w", r.Type, err) }
	switch r.Type {
	case Greenhouse:
		var j struct {
			Title          string                `json:"title"`
			Content        string                `json:"content"`
			AbsoluteURL    string                `json:"absolute_url"`
			CompanyName    string                `json:"company_name"`
			Location       struct{ Name string } `json:"location"`
			FirstPublished string                `json:"first_published"`
		}
		if err := json.Unmarshal(body, &j); err != nil {
			return bad(err)
		}
		// Greenhouse entity-escapes the HTML content once more.
		return Posting{Title: j.Title, Company: j.CompanyName, Location: j.Location.Name,
			Text: Text(html.UnescapeString(j.Content)), URL: j.AbsoluteURL, PublishedAt: rfc(j.FirstPublished)}, nil
	case Lever:
		var j struct {
			Text             string `json:"text"`
			DescriptionPlain string `json:"descriptionPlain"`
			AdditionalPlain  string `json:"additionalPlain"`
			HostedURL        string `json:"hostedUrl"`
			CreatedAt        int64  `json:"createdAt"`
			Categories       struct {
				Location string `json:"location"`
			} `json:"categories"`
			Lists []struct {
				Text    string `json:"text"`
				Content string `json:"content"`
			} `json:"lists"`
		}
		if err := json.Unmarshal(body, &j); err != nil {
			return bad(err)
		}
		var b strings.Builder
		b.WriteString(strings.TrimSpace(j.DescriptionPlain))
		for _, l := range j.Lists {
			b.WriteString("\n\n" + strings.TrimSpace(l.Text) + "\n" + Text(l.Content))
		}
		if a := strings.TrimSpace(j.AdditionalPlain); a != "" {
			b.WriteString("\n\n" + a)
		}
		p := Posting{Title: j.Text, Location: j.Categories.Location, Text: strings.TrimSpace(b.String()), URL: j.HostedURL}
		if j.CreatedAt > 0 {
			p.PublishedAt = time.UnixMilli(j.CreatedAt).UTC()
		}
		return p, nil
	case Ashby:
		var board struct {
			Jobs []struct {
				ID              string `json:"id"`
				Title           string `json:"title"`
				Location        string `json:"location"`
				DescriptionHTML string `json:"descriptionHtml"`
				JobURL          string `json:"jobUrl"`
				PublishedAt     string `json:"publishedAt"`
			} `json:"jobs"`
		}
		if err := json.Unmarshal(body, &board); err != nil {
			return bad(err)
		}
		for _, j := range board.Jobs {
			if strings.EqualFold(j.ID, r.JobID) {
				return Posting{Title: j.Title, Location: j.Location, Text: Text(j.DescriptionHTML),
					URL: j.JobURL, PublishedAt: rfc(j.PublishedAt)}, nil
			}
		}
		return Posting{}, ErrNotFound
	case Workable:
		var j struct {
			Title        string `json:"title"`
			Description  string `json:"description"`
			Requirements string `json:"requirements"`
			Benefits     string `json:"benefits"`
			Published    string `json:"published"`
			Location     struct {
				City    string `json:"city"`
				Country string `json:"country"`
			} `json:"location"`
		}
		if err := json.Unmarshal(body, &j); err != nil {
			return bad(err)
		}
		text := Text(j.Description)
		if t := Text(j.Requirements); t != "" {
			text += "\n\nRequirements\n" + t
		}
		if t := Text(j.Benefits); t != "" {
			text += "\n\nBenefits\n" + t
		}
		loc := strings.Trim(j.Location.City+", "+j.Location.Country, ", ")
		return Posting{Title: j.Title, Location: loc, Text: text,
			URL: "https://apply.workable.com/" + url.PathEscape(r.Slug) + "/j/" + url.PathEscape(r.JobID) + "/", PublishedAt: rfc(j.Published)}, nil
	}
	return Posting{}, fmt.Errorf("capture: unsupported ats %q", r.Type)
}

func rfc(s string) time.Time {
	t, _ := time.Parse(time.RFC3339, s)
	return t.UTC()
}

// companyFromSlug names a company from its board slug when the API gives
// no name: "acme-rail" -> "Acme Rail".
func companyFromSlug(slug string) string {
	words := strings.FieldsFunc(slug, func(r rune) bool { return r == '-' || r == '_' || r == '.' })
	for i, w := range words {
		if w != "" {
			words[i] = strings.ToUpper(w[:1]) + w[1:]
		}
	}
	return strings.Join(words, " ")
}

var (
	blockTag = regexp.MustCompile(`(?i)<\s*/?\s*(p|div|br|h[1-6]|ul|ol|tr|section)\b[^>]*>`)
	liTag    = regexp.MustCompile(`(?i)<\s*li\b[^>]*>`)
	anyTag   = regexp.MustCompile(`<[^>]*>`)
	spaces   = regexp.MustCompile(`[ \t\x{a0}]+`)
)

// Text turns posting HTML into plain lines: block tags end a line and list
// items become "- " lines, which is what jobtext.Sections reads.
func Text(h string) string {
	h = liTag.ReplaceAllString(h, "\n- ")
	h = blockTag.ReplaceAllString(h, "\n")
	h = html.UnescapeString(anyTag.ReplaceAllString(h, ""))
	var out []string
	for _, l := range strings.Split(h, "\n") {
		l = strings.TrimSpace(spaces.ReplaceAllString(l, " "))
		if l != "" && l != "-" {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n")
}
