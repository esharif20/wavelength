package seed

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/url"
	"strings"
)

// ParseSlugs reads a curated company list: either {"companies":[...]} or a
// bare array. Entries without a name are skipped, and every company gets the
// "tech" tag when it has none.
func ParseSlugs(r io.Reader) ([]Company, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	var list []Company
	if t := bytes.TrimSpace(data); len(t) > 0 && t[0] == '[' {
		err = json.Unmarshal(t, &list)
	} else {
		var wrap struct {
			Companies []Company `json:"companies"`
		}
		err = json.Unmarshal(t, &wrap)
		list = wrap.Companies
	}
	if err != nil {
		return nil, fmt.Errorf("slug list: %w", err)
	}
	out := list[:0]
	for _, c := range list {
		if strings.TrimSpace(c.Name) == "" {
			continue
		}
		if len(c.Tags) == 0 {
			c.Tags = []string{"tech"}
		}
		out = append(out, c)
	}
	return out, nil
}

// ParseWorkable streams the Workable XML feed (<job><company>, <url>,
// <country>) and returns one Company per distinct company name whose job is in
// country (empty country keeps all). It decodes job by job so the multi-hundred
// MB feed never sits in memory. The slug comes from an apply.workable.com/{slug}/...
// URL when present; the global feed often uses apply.workable.com/j/{shortcode},
// which carries no slug, so Slug stays empty for those.
func ParseWorkable(r io.Reader, country string) ([]Company, error) {
	type job struct {
		Company string `xml:"company"`
		URL     string `xml:"url"`
		Country string `xml:"country"`
		Website string `xml:"website"`
	}
	dec := xml.NewDecoder(r)
	seen := map[string]int{}
	var out []Company
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			return out, nil
		}
		if err != nil {
			return nil, fmt.Errorf("workable feed: %w", err)
		}
		se, ok := tok.(xml.StartElement)
		if !ok || se.Name.Local != "job" {
			continue
		}
		var j job
		if err := dec.DecodeElement(&j, &se); err != nil {
			return nil, fmt.Errorf("workable feed: %w", err)
		}
		name := strings.TrimSpace(j.Company)
		if name == "" || (country != "" && !strings.EqualFold(strings.TrimSpace(j.Country), country)) {
			continue
		}
		slug := workableSlug(j.URL)
		if i, dup := seen[name]; dup {
			if out[i].ATS.Slug == "" {
				out[i].ATS.Slug = slug
			}
			continue
		}
		seen[name] = len(out)
		out = append(out, Company{
			Name:   name,
			Domain: hostOf(j.Website),
			ATS:    ATS{Type: "workable", Slug: slug},
			Tags:   []string{"tech"},
		})
	}
}

func workableSlug(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return ""
	}
	if u.Host == "apply.workable.com" {
		p := strings.Split(strings.Trim(u.Path, "/"), "/")
		if len(p) > 0 && p[0] != "" && p[0] != "j" {
			return p[0]
		}
		return ""
	}
	if sub, ok := strings.CutSuffix(u.Host, ".workable.com"); ok && sub != "www" && sub != "apply" && !strings.Contains(sub, ".") {
		return sub
	}
	return ""
}

func hostOf(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
}
