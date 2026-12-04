package sources

import (
	"context"
	"encoding/xml"
	"fmt"
	"html"
	"io"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/esharif20/wavelength/services/ingest/internal/clean"
	"github.com/esharif20/wavelength/services/ingest/internal/fetch"
	"github.com/esharif20/wavelength/services/ingest/internal/jobs"
)

func listItems(h string) []string { return clean.ListItems(h) }

type workableJob struct {
	Title       string `xml:"title"`
	Date        string `xml:"date"`
	Ref         string `xml:"referencenumber"`
	URL         string `xml:"url"`
	Company     string `xml:"company"`
	City        string `xml:"city"`
	Country     string `xml:"country"`
	Remote      string `xml:"remote"`
	Description string `xml:"description"`
	Experience  string `xml:"experience"`
	Category    string `xml:"category"`
}

// ParseWorkable streams the Workable feed and keeps UK rows. The full feed is
// about 870 MB, so it is decoded one <job> at a time and never held whole.
// The feed has one row per location; rows sharing an apply URL are one job,
// and the first row wins.
func ParseWorkable(r io.Reader, s Source) ([]jobs.Posting, error) {
	d := xml.NewDecoder(r)
	seen := map[string]bool{}
	var out []jobs.Posting
	for {
		tok, err := d.Token()
		if err == io.EOF {
			return out, nil
		}
		if err != nil {
			return out, err
		}
		se, ok := tok.(xml.StartElement)
		if !ok || se.Name.Local != "job" {
			continue
		}
		var j workableJob
		if err := d.DecodeElement(&j, &se); err != nil {
			return out, err
		}
		// The ref and company name are the canonical key's inputs (with the
		// slug): every archived Workable job is keyed by their raw, padded
		// form, and trimming them gave all ~7.9k jobs a new event_id, opened
		// anew with their old ids closed (2026-12-03 15:30). Keys stay raw.
		rawRef, rawCompany := j.Ref, j.Company
		// The live feed pads its CDATA fields with newlines and spaces: left
		// as is, every company name carried them and no date parsed (e2e F9).
		// Display fields only; never a key input.
		for _, f := range []*string{&j.Title, &j.Date, &j.Ref, &j.URL, &j.Company, &j.City, &j.Country, &j.Remote, &j.Experience, &j.Category} {
			*f = strings.Join(strings.Fields(*f), " ")
		}
		if jobs.Country(j.Country) != "GB" || seen[j.URL] {
			continue
		}
		seen[j.URL] = true
		// The feed's city is free text ("Hybrid", "Remote", a postcode): only a gazetteer place becomes a city.
		loc := jobs.ParseLocation(strings.Trim(j.City+", "+j.Country, ", "))
		loc.Country = jobs.Str("GB")
		slug := Slug(rawCompany)
		out = append(out, jobs.Posting{
			Source: Workable, SourceID: rawRef, Scope: s.ID,
			ATS:     &jobs.ATS{Type: Workable, Slug: slug, JobID: rawRef},
			Company: jobs.Company{ID: slug, Name: j.Company},
			Title:   j.Title, HTML: j.Description,
			Location: loc, Remote: jobs.RemoteFrom(j.Remote), Seniority: j.Experience, Category: j.Category,
			PublishedAt: parseTime([]string{time.RFC1123, time.RFC1123Z, time.RFC3339}, j.Date),
			URL:         j.URL, ApplyURL: j.URL,
		})
	}
}

var hnMonth = regexp.MustCompile(`^Ask HN: Who is hiring\? \((\w+ \d{4})\)$`)

// fetchHN finds this month's "Who is hiring?" story and reads its top-level
// comments. Before the month's thread is posted it falls back to the latest.
func fetchHN(ctx context.Context, g Getter, s Source, v fetch.Validators, now time.Time) (Result, error) {
	resp, err := g.Get(ctx, s.URL+"/search_by_date?tags=story,author_whoishiring&hitsPerPage=10", fetch.Validators{})
	if err != nil {
		return Result{}, err
	}
	var stories struct {
		Hits []struct {
			Title    string `json:"title"`
			ObjectID string `json:"objectID"`
		} `json:"hits"`
	}
	err = decode(resp.Body, &stories)
	resp.Body.Close()
	if err != nil {
		return Result{}, err
	}
	want := now.UTC().Format("January 2006")
	var storyID string
	for _, h := range stories.Hits {
		m := hnMonth.FindStringSubmatch(h.Title)
		if m == nil {
			continue
		}
		if storyID == "" || m[1] == want {
			storyID = h.ObjectID
		}
		if m[1] == want {
			break
		}
	}
	if storyID == "" {
		return Result{}, fmt.Errorf("hn: no Who is hiring story")
	}
	resp, err = g.Get(ctx, s.URL+"/search?tags=comment,story_"+url.QueryEscape(storyID)+"&hitsPerPage=1000", v)
	if err != nil {
		return Result{}, err
	}
	defer resp.Body.Close()
	ps, err := ParseHN(resp.Body, storyID, s)
	return Result{Postings: ps, Validators: resp.Validators}, err
}

var hnRole = regexp.MustCompile(`(?i)\b(engineers?|developers?|scientists?|designers?|managers?|analysts?|researchers?|architects?|sre|devops|interns?|roles|positions|lead|founding|cto|head of)\b`)

// ParseHN reads top-level comments that follow the thread's
// "Company | Role | Location | ..." first-line convention. Replies and
// comments without at least two pipes are not job posts.
func ParseHN(r io.Reader, storyID string, s Source) ([]jobs.Posting, error) {
	var body struct {
		Hits []struct {
			ObjectID    string `json:"objectID"`
			CommentText string `json:"comment_text"`
			CreatedAt   string `json:"created_at"`
			ParentID    int64  `json:"parent_id"`
		} `json:"hits"`
	}
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	var out []jobs.Posting
	for _, h := range body.Hits {
		if fmt.Sprint(h.ParentID) != storyID {
			continue
		}
		first := h.CommentText
		if i := strings.Index(first, "<p>"); i >= 0 {
			first = first[:i]
		}
		first = html.UnescapeString(stripTags(first))
		parts := strings.Split(first, "|")
		if len(parts) < 3 {
			continue
		}
		for i := range parts {
			parts[i] = strings.TrimSpace(parts[i])
		}
		// Some posters lead with the role ("Full Stack Engineer | Ajax |
		// London"): a first field that reads as a role, then one that does
		// not and is no place, is role then company (e2e-live #17).
		if hnRole.MatchString(parts[0]) && (hnCompanyLike(parts[1]) || (!hnRole.MatchString(parts[1]) && hnPlaceAfter(parts[2:]))) {
			parts[0], parts[1] = parts[1], parts[0]
		}
		company := parts[0]
		title := ""
		var loc jobs.Location
		for _, p := range parts[1:] {
			if title == "" && hnRole.MatchString(p) {
				title = p
				continue
			}
			if loc.Country == nil {
				if l := jobs.ParseLocation(p); l.Country != nil {
					loc = l
				}
			}
		}
		if title == "" {
			title = parts[1]
			if hnRole.MatchString(parts[0]) && !hnCompanyLike(parts[1]) {
				// "Backend Engineer | Remote | Full-time": no employer
				// named, and the role is the first field, not the work mode.
				title = parts[0]
			}
		}
		if loc.Raw == "" {
			loc.Raw = strings.Join(parts[2:], " | ")
		}
		full := html.UnescapeString(h.CommentText)
		out = append(out, jobs.Posting{
			Source: HNHiring, SourceID: h.ObjectID, Scope: s.ID,
			Company: jobs.Company{ID: Slug(company), Name: company},
			Title:   title, HTML: h.CommentText,
			Location: loc, Remote: jobs.Remote(first),
			Sponsor:     jobs.SponsorFromText(first + "\n" + stripTags(full)),
			PublishedAt: parseTime([]string{time.RFC3339}, h.CreatedAt),
			URL:         "https://news.ycombinator.com/item?id=" + h.ObjectID,
		})
	}
	return out, nil
}

// hnEmployment is a field naming the terms, not the employer.
var hnEmployment = regexp.MustCompile(`(?i)\b(full[- ]?time|part[- ]?time|contract|permanent|freelance|visa|salary|equity)\b|[$£€]|\d+k\b`)

// hnCompanyLike reports a first-line field that could be the employer: not
// a role, a place, a work mode or employment terms.
func hnCompanyLike(p string) bool {
	return p != "" && !hnRole.MatchString(p) && jobs.ParseLocation(p).Country == nil &&
		jobs.Remote(p) == "unknown" && !hnEmployment.MatchString(p)
}

// hnPlaceAfter reports a later field that is a place: then an earlier field
// that also reads as a place ("Ajax", a city in Ontario) is the employer.
func hnPlaceAfter(rest []string) bool {
	for _, p := range rest {
		if jobs.ParseLocation(p).Country != nil {
			return true
		}
	}
	return false
}

var tagRe = regexp.MustCompile(`<[^>]*>`)

func stripTags(s string) string { return tagRe.ReplaceAllString(s, " ") }
