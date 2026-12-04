package sources

import (
	"html"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/esharif20/wavelength/services/ingest/internal/jobs"
)

func parseGreenhouse(r io.Reader, s Source) ([]jobs.Posting, error) {
	var body struct {
		Jobs []struct {
			ID             int64                   `json:"id"`
			Title          string                  `json:"title"`
			AbsoluteURL    string                  `json:"absolute_url"`
			CompanyName    string                  `json:"company_name"`
			Location       struct{ Name string }   `json:"location"`
			Content        string                  `json:"content"`
			FirstPublished string                  `json:"first_published"`
			Deadline       *string                 `json:"application_deadline"`
			Departments    []struct{ Name string } `json:"departments"`
			PayRanges      []payInputRange         `json:"pay_input_ranges"`
		} `json:"jobs"`
	}
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	out := make([]jobs.Posting, 0, len(body.Jobs))
	for _, j := range body.Jobs {
		id := strconv.FormatInt(j.ID, 10)
		// Greenhouse entity-escapes the HTML once more on the list endpoint.
		h := html.UnescapeString(j.Content)
		// updated_at is not a fallback: it moves on every edit, so an edited
		// old job would look newly posted. No first_published is unknown.
		pub := parseTime([]string{time.RFC3339}, j.FirstPublished)
		p := jobs.Posting{
			Source: Greenhouse, SourceID: id, Scope: s.ID,
			ATS:     &jobs.ATS{Type: Greenhouse, Slug: s.Slug, JobID: id},
			Company: companyOr(s, j.CompanyName),
			Title:   j.Title, HTML: h,
			Location:    jobs.ParseLocation(j.Location.Name),
			Remote:      jobs.Remote(j.Location.Name),
			PublishedAt: pub,
			URL:         j.AbsoluteURL, ApplyURL: j.AbsoluteURL,
		}
		for _, d := range j.Departments {
			p.Category += d.Name + " "
		}
		p.Salary = greenhousePay(j.PayRanges)
		if j.Deadline != nil {
			if t := parseTime([]string{time.RFC3339, "2006-01-02"}, *j.Deadline); !t.IsZero() {
				p.ClosesAt = &t
			}
		}
		out = append(out, p)
	}
	return out, nil
}

func parseLever(r io.Reader, s Source) ([]jobs.Posting, error) {
	var body []struct {
		ID         string `json:"id"`
		Text       string `json:"text"`
		Categories struct {
			Location     string   `json:"location"`
			AllLocations []string `json:"allLocations"`
			Team         string   `json:"team"`
			Department   string   `json:"department"`
		} `json:"categories"`
		Country         string `json:"country"`
		WorkplaceType   string `json:"workplaceType"`
		Description     string `json:"description"`
		DescriptionBody string `json:"descriptionBody"`
		Additional      string `json:"additional"`
		Lists           []struct {
			Text    string `json:"text"`
			Content string `json:"content"`
		} `json:"lists"`
		SalaryRange *struct {
			Min      float64 `json:"min"`
			Max      float64 `json:"max"`
			Currency string  `json:"currency"`
			Interval string  `json:"interval"`
		} `json:"salaryRange"`
		CreatedAt int64  `json:"createdAt"`
		HostedURL string `json:"hostedUrl"`
		ApplyURL  string `json:"applyUrl"`
	}
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	out := make([]jobs.Posting, 0, len(body))
	for _, j := range body {
		// descriptionBody leaves out the company opening; additional often
		// holds the right-to-work line, so it stays for the visa regexes.
		h := j.DescriptionBody
		if h == "" {
			h = j.Description
		}
		h += "\n" + j.Additional
		var secs []jobs.Section
		for _, l := range j.Lists {
			secs = append(secs, jobs.Section{Heading: l.Text, Items: listItems(l.Content)})
		}
		loc := jobs.ParseLocation(j.Categories.Location)
		// The primary location can be a work mode ("Remote"); the full list then names the offices.
		for _, l := range j.Categories.AllLocations {
			if loc.City != nil {
				break
			}
			if a := jobs.ParseLocation(l); a.City != nil {
				loc.City, loc.Country = a.City, a.Country
			}
		}
		if c := jobs.Country(j.Country); c != "" {
			loc.Country = jobs.Str(c)
		}
		p := jobs.Posting{
			Source: Lever, SourceID: j.ID, Scope: s.ID,
			ATS:     &jobs.ATS{Type: Lever, Slug: s.Slug, JobID: j.ID},
			Company: companyOr(s, s.Slug),
			Title:   j.Text, HTML: h, Sections: secs,
			Location:    loc,
			Remote:      jobs.RemoteFrom(j.WorkplaceType),
			Category:    j.Categories.Department + " " + j.Categories.Team,
			PublishedAt: time.UnixMilli(j.CreatedAt).UTC(),
			URL:         j.HostedURL, ApplyURL: j.ApplyURL,
		}
		if r := j.SalaryRange; r != nil {
			// Lever sends per-hour-wage and per-month-salary too; without the
			// interval an hourly rate would be stored as a yearly salary.
			// An interval it names but we cannot map (one-time) is not salary.
			if per := jobs.PeriodOf(r.Interval); per != "" || r.Interval == "" {
				p.Salary = jobs.NewPay(r.Min, r.Max, r.Currency, per, jobs.PayStructured, "lever.salaryRange")
			}
		}
		out = append(out, p)
	}
	return out, nil
}

func parseAshby(r io.Reader, s Source) ([]jobs.Posting, error) {
	var body struct {
		Jobs []struct {
			ID            string `json:"id"`
			Title         string `json:"title"`
			Department    string `json:"department"`
			Team          string `json:"team"`
			Location      string `json:"location"`
			IsListed      bool   `json:"isListed"`
			IsRemote      bool   `json:"isRemote"`
			WorkplaceType string `json:"workplaceType"`
			Address       *struct {
				PostalAddress struct {
					AddressCountry  string `json:"addressCountry"`
					AddressLocality string `json:"addressLocality"`
				} `json:"postalAddress"`
			} `json:"address"`
			PublishedAt     string `json:"publishedAt"`
			JobURL          string `json:"jobUrl"`
			ApplyURL        string `json:"applyUrl"`
			DescriptionHTML string `json:"descriptionHtml"`
			Compensation    *struct {
				SummaryComponents []ashbyComponent `json:"summaryComponents"`
				Tiers             []struct {
					Title      string           `json:"title"`
					Components []ashbyComponent `json:"components"`
				} `json:"compensationTiers"`
			} `json:"compensation"`
		} `json:"jobs"`
	}
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	out := make([]jobs.Posting, 0, len(body.Jobs))
	for _, j := range body.Jobs {
		if !j.IsListed {
			continue
		}
		loc := jobs.ParseLocation(j.Location)
		if j.Address != nil {
			if c := jobs.Country(j.Address.PostalAddress.AddressCountry); c != "" {
				loc.Country = jobs.Str(c)
			}
			// The structured locality still goes through the gazetteer: it holds "Remote" and regions too.
			if city := jobs.ParseLocation(j.Address.PostalAddress.AddressLocality).City; city != nil {
				loc.City = city
			}
		}
		remote := jobs.RemoteFrom(j.WorkplaceType)
		if remote == "unknown" && j.IsRemote {
			remote = "remote"
		}
		p := jobs.Posting{
			Source: Ashby, SourceID: j.ID, Scope: s.ID,
			ATS:     &jobs.ATS{Type: Ashby, Slug: s.Slug, JobID: j.ID},
			Company: companyOr(s, s.Slug),
			Title:   j.Title, HTML: j.DescriptionHTML,
			Location: loc, Remote: remote, Category: j.Department + " " + j.Team,
			PublishedAt: parseTime([]string{time.RFC3339Nano}, j.PublishedAt),
			URL:         j.JobURL, ApplyURL: j.ApplyURL,
		}
		if c := j.Compensation; c != nil {
			var tiers [][]ashbyComponent
			for _, t := range c.Tiers {
				tiers = append(tiers, t.Components)
			}
			p.Salary = ashbyPay(append(tiers, c.SummaryComponents))
		}
		out = append(out, p)
	}
	return out, nil
}

// parseWorkableBoard reads one company's Workable widget account
// (?details=true): structured city and country, a posted date and the ad.
// The event's ATS is type "workable" with the account slug and the job's
// shortcode, which is what capture needs to refetch the ad; its key differs
// from the shared feed's (raw ref, company slug), and the pipeline's
// company|title|city SimHash drops a job both sources list.
func parseWorkableBoard(r io.Reader, s Source) ([]jobs.Posting, error) {
	var body struct {
		Name string `json:"name"`
		Jobs []struct {
			Title         string `json:"title"`
			Shortcode     string `json:"shortcode"`
			URL           string `json:"url"`
			ApplyURL      string `json:"application_url"`
			PublishedOn   string `json:"published_on"`
			CreatedAt     string `json:"created_at"`
			Telecommuting bool   `json:"telecommuting"`
			Department    string `json:"department"`
			Function      string `json:"function"`
			Experience    string `json:"experience"`
			City          string `json:"city"`
			Country       string `json:"country"`
			Description   string `json:"description"`
			Locations     []struct {
				CountryCode string `json:"countryCode"`
				City        string `json:"city"`
				Hidden      bool   `json:"hidden"`
			} `json:"locations"`
		} `json:"jobs"`
	}
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	out := make([]jobs.Posting, 0, len(body.Jobs))
	for _, j := range body.Jobs {
		if j.Shortcode == "" {
			continue
		}
		city, cc := j.City, jobs.Country(j.Country)
		for _, l := range j.Locations {
			if !l.Hidden && l.City != "" {
				city, cc = l.City, l.CountryCode
				break
			}
		}
		loc := jobs.ParseLocation(strings.Trim(city+", "+j.Country, ", "))
		if cc != "" {
			loc.Country = jobs.Str(strings.ToUpper(cc))
		}
		remote := "unknown"
		if j.Telecommuting {
			remote = "remote"
		}
		pub := parseTime([]string{"2006-01-02", time.RFC3339}, j.PublishedOn)
		if pub.IsZero() {
			pub = parseTime([]string{"2006-01-02", time.RFC3339}, j.CreatedAt)
		}
		out = append(out, jobs.Posting{
			Source: Workable, SourceID: j.Shortcode, Scope: s.ID,
			ATS:     &jobs.ATS{Type: Workable, Slug: s.Slug, JobID: j.Shortcode},
			Company: companyOr(s, body.Name),
			Title:   j.Title, HTML: j.Description,
			Location: loc, Remote: remote, Seniority: j.Experience,
			Category:    strings.TrimSpace(j.Function + " " + j.Department),
			PublishedAt: pub,
			URL:         j.URL, ApplyURL: j.ApplyURL,
		})
	}
	return out, nil
}
