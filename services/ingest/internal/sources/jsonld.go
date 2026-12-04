package sources

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"io"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	nethtml "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
	"golang.org/x/time/rate"

	"github.com/esharif20/wavelength/services/ingest/internal/fetch"
	"github.com/esharif20/wavelength/services/ingest/internal/jobs"
)

// A jsonld source is a careers site with no JSON API: robots.txt names the
// sitemaps, the sitemaps list job pages, and each page carries a
// schema.org JobPosting, as JSON-LD (Phenom, iCIMS) or as microdata
// (SuccessFactors, whose JSON-LD is only built in the browser).
const (
	// jsonldPagesPerPoll bounds the page fetches of one poll, like Workday's
	// detail cap. Pages not fetched yet leave the poll incomplete, so
	// nothing closes because of the cap.
	jsonldPagesPerPoll = 150
	// jsonldSitemaps bounds the sitemaps one poll reads (index files nest).
	jsonldSitemaps = 20
)

// jsonldRate is one page per 2 s per host with a burst of 2: HTML pages
// cost the site more than an ATS JSON call, so this sits below the
// fetch.Client's 1 s spacing.
var jsonldRate = rate.Every(2 * time.Second)

// jsonldBuckets holds one token bucket per host for the process; the
// ticker polls a host's source from one goroutine at a time, but a
// discovery PollOne may overlap it.
var jsonldBuckets sync.Map

// jsonldSeen keeps each page's last sitemap lastmod, validators and
// Posting, by source and URL, so a later poll fetches only changed pages
// and sends a conditional GET for the rest. A restart refetches them.
var jsonldSeen sync.Map

type jsonldPage struct {
	lastmod string
	v       fetch.Validators
	p       jobs.Posting
	job     bool // false: the page had no JobPosting; skip it until lastmod moves
}

// reJobPath picks job pages out of a sitemap that also lists search,
// category and content pages.
var reJobPath = regexp.MustCompile(`(?i)/jobs?/[^/?#]+`)

func jsonldBucket(host string) *rate.Limiter {
	b, _ := jsonldBuckets.LoadOrStore(host, rate.NewLimiter(jsonldRate, 2))
	return b.(*rate.Limiter)
}

func fetchJSONLD(ctx context.Context, g Getter, s Source) (Result, error) {
	res, err := readJSONLD(ctx, g, s, jsonldPagesPerPoll)
	return res.Result, err
}

// SampleJSONLD reads at most n job pages of a jsonld site, to check that it
// is one (the careers resolver); pages is how many job pages its sitemaps
// list.
func SampleJSONLD(ctx context.Context, g Getter, s Source, n int) (postings, pages int, err error) {
	res, err := readJSONLD(ctx, g, s, n)
	if err != nil {
		return 0, 0, err
	}
	return len(res.Postings), res.listed, nil
}

func readJSONLD(ctx context.Context, g Getter, s Source, limit int) (jsonldResult, error) {
	robotsURL := s.URL
	if robotsURL == "" {
		robotsURL = "https://" + s.Slug + "/robots.txt"
	}
	base, err := url.Parse(robotsURL)
	if err != nil {
		return jsonldResult{}, fmt.Errorf("%s: %w", s.ID, err)
	}
	base.Path, base.RawQuery = "", ""
	bucket := jsonldBucket(base.Host)
	get := func(u string, v fetch.Validators) (*fetch.Response, error) {
		if err := bucket.Wait(ctx); err != nil {
			return nil, err
		}
		return g.Get(ctx, u, v)
	}

	rules := robots{}
	if resp, err := get(robotsURL, fetch.Validators{}); err == nil {
		rules = parseRobots(resp.Body)
		resp.Body.Close()
	} else if errors.Is(err, fetch.ErrRateLimited) {
		return jsonldResult{}, fmt.Errorf("%s: %w", s.ID, err)
	}
	maps := rules.sitemaps
	if len(maps) == 0 {
		maps = []string{base.String() + "/sitemap.xml"}
	}
	// A site with one sitemap per locale lists each job once per locale;
	// English ones go first so the dedupe below keeps them.
	sort.SliceStable(maps, func(i, j int) bool { return english(maps[i]) && !english(maps[j]) })

	type entry struct{ loc, lastmod string }
	var pages []entry
	seenURL := map[string]bool{}
	for i := 0; i < len(maps) && i < jsonldSitemaps; i++ {
		u := maps[i]
		if !sameHost(u, base.Host) || !rules.allowed(pathOf(u)) {
			continue
		}
		resp, err := get(u, fetch.Validators{})
		if err != nil {
			if errors.Is(err, fetch.ErrRateLimited) {
				return jsonldResult{}, fmt.Errorf("%s: %w", s.ID, err)
			}
			continue
		}
		sm, err := parseSitemap(resp.Body)
		resp.Body.Close()
		if err != nil {
			continue
		}
		maps = append(maps, sm.children...)
		for _, e := range sm.urls {
			if seenURL[e.Loc] || !sameHost(e.Loc, base.Host) || !reJobPath.MatchString(pathOf(e.Loc)) || !rules.allowed(pathOf(e.Loc)) {
				continue
			}
			seenURL[e.Loc] = true
			pages = append(pages, entry{e.Loc, e.Lastmod})
		}
	}
	if len(pages) == 0 {
		// An empty or unreadable sitemap is a broken source, not a board
		// whose every job closed.
		return jsonldResult{}, fmt.Errorf("%s: no job pages in sitemaps", s.ID)
	}

	complete := true
	fetched := 0
	var gone []string
	var out []jobs.Posting
	ids := map[string]bool{}
	keep := func(p jobs.Posting) {
		if !ids[p.SourceID] {
			ids[p.SourceID] = true
			out = append(out, p)
		}
	}
	for _, e := range pages {
		key := s.ID + "|" + e.loc
		var prev jsonldPage
		if v, ok := jsonldSeen.Load(key); ok {
			prev = v.(jsonldPage)
			if e.lastmod != "" && prev.lastmod == e.lastmod {
				if prev.job {
					keep(prev.p)
				}
				continue
			}
		}
		if fetched == limit {
			complete = false
			continue
		}
		fetched++
		resp, err := get(e.loc, prev.v)
		if errors.Is(err, fetch.ErrNotModified) {
			prev.lastmod = e.lastmod
			jsonldSeen.Store(key, prev)
			if prev.job {
				keep(prev.p)
			}
			continue
		}
		if fetch.Gone(err) {
			// The sitemap still lists a job whose page is gone: it closes.
			jsonldSeen.Delete(key)
			if prev.job {
				gone = append(gone, prev.p.SourceID)
			}
			continue
		}
		if err != nil {
			if errors.Is(err, fetch.ErrRateLimited) {
				complete = false
				break
			}
			// A page that will not load is left out of this poll, not the board.
			complete = false
			continue
		}
		b, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		resp.Body.Close()
		if err != nil {
			complete = false
			continue
		}
		p, ok := ParseJobPage(b, e.loc, s)
		jsonldSeen.Store(key, jsonldPage{lastmod: e.lastmod, v: resp.Validators, p: p, job: ok})
		if ok {
			keep(p)
		}
	}
	return jsonldResult{Result{Postings: out, Complete: complete, Gone: gone}, len(pages)}, nil
}

type jsonldResult struct {
	Result
	listed int
}

// ParseJobPage reads the schema.org JobPosting on one page: JSON-LD first,
// then microdata. ok is false when the page has neither.
func ParseJobPage(b []byte, pageURL string, s Source) (jobs.Posting, bool) {
	jp, ok := jsonldPosting(b)
	if !ok {
		jp, ok = microdataPosting(b)
	}
	if !ok || strings.TrimSpace(jp.Title) == "" {
		return jobs.Posting{}, false
	}
	id := jp.ID
	if id == "" {
		h := sha1.Sum([]byte(canonicalPath(pageURL)))
		id = hex.EncodeToString(h[:8])
	}
	desc := jp.Description
	// Phenom entity-escapes the HTML inside the JSON string.
	if strings.Contains(desc, "&lt;") {
		desc = html.UnescapeString(desc)
	}
	loc := jobs.ParseLocation(jp.Place)
	if c := jobs.Country(jp.Country); c != "" {
		loc.Country = jobs.Str(c)
	}
	remote := jobs.Remote(jp.Place)
	if strings.EqualFold(jp.LocationType, "TELECOMMUTE") {
		remote = "remote"
	}
	p := jobs.Posting{
		Source: JSONLD, SourceID: id, Scope: s.ID,
		ATS:     &jobs.ATS{Type: JSONLD, Slug: s.Slug, JobID: id},
		Company: companyOr(s, jp.Org),
		Title:   strings.TrimSpace(jp.Title), HTML: desc,
		Location:    loc,
		Remote:      remote,
		Category:    jp.Category,
		PublishedAt: parseTime([]string{time.RFC3339, "2006-01-02", "02/01/2006"}, jp.Posted),
		URL:         pageURL, ApplyURL: pageURL,
	}
	if t := parseTime([]string{time.RFC3339, "2006-01-02T15:04", "2006-01-02", "02/01/2006"}, jp.ValidThrough); !t.IsZero() {
		p.ClosesAt = &t
	}
	if jp.Salary != nil {
		p.Salary, _ = BaseSalary(jp.Salary)
	}
	return p, true
}

// jobPage is the JobPosting fields a page gives, from either encoding.
type jobPage struct {
	ID, Title, Description, Org    string
	Place, Country, LocationType   string
	Posted, ValidThrough, Category string
	Salary                         json.RawMessage
}

var reLDScript = regexp.MustCompile(`(?is)<script[^>]+type=["']?application/ld\+json["']?[^>]*>(.*?)</script>`)

func jsonldPosting(b []byte) (jobPage, bool) {
	for _, m := range reLDScript.FindAllSubmatch(b, -1) {
		var v any
		if json.Unmarshal(m[1], &v) != nil {
			continue
		}
		if o := findPosting(v); o != nil {
			return fromLD(o), true
		}
	}
	return jobPage{}, false
}

// findPosting walks arrays and @graph for the first JobPosting object.
func findPosting(v any) map[string]any {
	switch x := v.(type) {
	case []any:
		for _, e := range x {
			if o := findPosting(e); o != nil {
				return o
			}
		}
	case map[string]any:
		if hasType(x["@type"], "JobPosting") {
			return x
		}
		if g, ok := x["@graph"]; ok {
			return findPosting(g)
		}
	}
	return nil
}

func hasType(t any, want string) bool {
	switch x := t.(type) {
	case string:
		return x == want
	case []any:
		for _, e := range x {
			if s, _ := e.(string); s == want {
				return true
			}
		}
	}
	return false
}

func fromLD(o map[string]any) jobPage {
	jp := jobPage{
		Title: str(o["title"]), Description: str(o["description"]),
		Posted: str(o["datePosted"]), ValidThrough: str(o["validThrough"]),
		LocationType: str(o["jobLocationType"]), Category: str(o["occupationalCategory"]),
	}
	if id, ok := o["identifier"].(map[string]any); ok {
		jp.ID = str(id["value"])
	} else {
		jp.ID = str(o["identifier"])
	}
	if org, ok := o["hiringOrganization"].(map[string]any); ok {
		jp.Org = str(org["name"])
	} else {
		jp.Org = str(o["hiringOrganization"])
	}
	// jobLocation may be one Place or a list; the first named one is used.
	locs, _ := o["jobLocation"].([]any)
	if l, ok := o["jobLocation"].(map[string]any); ok {
		locs = []any{l}
	}
	for _, l := range locs {
		lm, _ := l.(map[string]any)
		addr, _ := lm["address"].(map[string]any)
		if addr == nil {
			continue
		}
		country := str(addr["addressCountry"])
		if c, ok := addr["addressCountry"].(map[string]any); ok {
			country = str(c["name"])
		}
		parts := []string{}
		for _, k := range []string{"addressLocality", "addressRegion"} {
			if v := strings.TrimSpace(str(addr[k])); v != "" {
				parts = append(parts, v)
			}
		}
		if country != "" {
			parts = append(parts, country)
		}
		jp.Place, jp.Country = strings.Join(parts, ", "), country
		break
	}
	if jp.Place == "" {
		// A remote job may name only where applicants must live.
		if r, ok := o["applicantLocationRequirements"].(map[string]any); ok {
			jp.Place, jp.Country = str(r["name"]), str(r["name"])
		}
	}
	if raw, err := json.Marshal(o["baseSalary"]); err == nil && o["baseSalary"] != nil {
		jp.Salary = raw
	}
	return jp
}

func str(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case float64:
		return fmt.Sprint(x)
	}
	return ""
}

// microdataPosting reads an itemtype=".../JobPosting" block: itemprop
// title and description, and the labelled "Job Location" and "Posting
// Start/End Date" tokens SuccessFactors pages print beside them.
func microdataPosting(b []byte) (jobPage, bool) {
	doc, err := nethtml.Parse(strings.NewReader(string(b)))
	if err != nil {
		return jobPage{}, false
	}
	var scope *nethtml.Node
	var walk func(n *nethtml.Node)
	walk = func(n *nethtml.Node) {
		if scope != nil {
			return
		}
		if n.Type == nethtml.ElementNode && strings.HasSuffix(attr(n, "itemtype"), "schema.org/JobPosting") {
			scope = n
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	if scope == nil {
		return jobPage{}, false
	}
	var jp jobPage
	var descs []string
	var label string
	var each func(n *nethtml.Node)
	each = func(n *nethtml.Node) {
		if n.Type == nethtml.ElementNode {
			switch attr(n, "itemprop") {
			case "title":
				jp.Title = textOf(n)
				return
			case "description":
				descs = append(descs, innerHTML(n))
				return
			case "datePosted":
				jp.Posted = attr(n, "content")
			case "validThrough":
				jp.ValidThrough = attr(n, "content")
			}
			if strings.Contains(attr(n, "class"), "joblayouttoken-label") {
				label = strings.ToLower(strings.TrimSpace(strings.TrimRight(strings.TrimSpace(textOf(n)), ": ")))
				return
			}
			if label != "" && n.DataAtom == atom.Span {
				v := strings.TrimSpace(textOf(n))
				switch {
				case strings.Contains(label, "location") && jp.Place == "":
					jp.Place = v
				case strings.Contains(label, "start date") && jp.Posted == "":
					jp.Posted = v
				case strings.Contains(label, "end date") && jp.ValidThrough == "":
					jp.ValidThrough = v
				}
				label = ""
				return
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			each(c)
		}
	}
	each(scope)
	jp.Description = strings.Join(descs, "\n")
	return jp, true
}

func attr(n *nethtml.Node, k string) string {
	for _, a := range n.Attr {
		if a.Key == k {
			return a.Val
		}
	}
	return ""
}

func textOf(n *nethtml.Node) string {
	var sb strings.Builder
	var f func(*nethtml.Node)
	f = func(n *nethtml.Node) {
		if n.Type == nethtml.TextNode {
			sb.WriteString(n.Data)
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			f(c)
		}
	}
	f(n)
	return strings.Join(strings.Fields(sb.String()), " ")
}

func innerHTML(n *nethtml.Node) string {
	var sb strings.Builder
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		_ = nethtml.Render(&sb, c)
	}
	return sb.String()
}

type sitemap struct {
	urls     []sitemapURL
	children []string
}

type sitemapURL struct {
	Loc     string `xml:"loc"`
	Lastmod string `xml:"lastmod"`
}

func parseSitemap(r io.Reader) (sitemap, error) {
	var doc struct {
		XMLName  xml.Name
		URLs     []sitemapURL `xml:"url"`
		Sitemaps []sitemapURL `xml:"sitemap"`
	}
	if err := xml.NewDecoder(r).Decode(&doc); err != nil {
		return sitemap{}, err
	}
	var sm sitemap
	for _, u := range doc.URLs {
		u.Loc = strings.TrimSpace(u.Loc)
		sm.urls = append(sm.urls, u)
	}
	for _, c := range doc.Sitemaps {
		sm.children = append(sm.children, strings.TrimSpace(c.Loc))
	}
	return sm, nil
}

// robots is the "User-agent: *" group of a robots.txt and its sitemaps.
// Our user agent names no product token a site would list on its own, so
// only the * group applies.
type robots struct {
	allow, disallow []string
	sitemaps        []string
}

func parseRobots(r io.Reader) robots {
	b, _ := io.ReadAll(io.LimitReader(r, 512<<10))
	var rb robots
	inStar, lastWasAgent := false, false
	for _, line := range strings.Split(string(b), "\n") {
		if i := strings.Index(line, "#"); i >= 0 {
			line = line[:i]
		}
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		k, v = strings.ToLower(strings.TrimSpace(k)), strings.TrimSpace(v)
		switch k {
		case "user-agent":
			// Consecutive agent lines share one group.
			if !lastWasAgent {
				inStar = false
			}
			if v == "*" {
				inStar = true
			}
			lastWasAgent = true
			continue
		case "sitemap":
			rb.sitemaps = append(rb.sitemaps, v)
		case "allow":
			if inStar && v != "" {
				rb.allow = append(rb.allow, v)
			}
		case "disallow":
			if inStar && v != "" {
				rb.disallow = append(rb.disallow, v)
			}
		}
		lastWasAgent = false
	}
	return rb
}

// allowed applies RFC 9309: the longest matching rule wins, Allow on a tie.
func (rb robots) allowed(path string) bool {
	best, allow := -1, true
	for _, r := range rb.disallow {
		if robotsMatch(r, path) && len(r) > best {
			best, allow = len(r), false
		}
	}
	for _, r := range rb.allow {
		if robotsMatch(r, path) && len(r) >= best {
			best, allow = len(r), true
		}
	}
	return allow
}

func robotsMatch(rule, path string) bool {
	anchored := strings.HasSuffix(rule, "$")
	rule = strings.TrimSuffix(rule, "$")
	parts := strings.Split(rule, "*")
	if !strings.HasPrefix(path, parts[0]) {
		return false
	}
	pos := len(parts[0])
	for _, p := range parts[1:] {
		i := strings.Index(path[pos:], p)
		if i < 0 {
			return false
		}
		pos += i + len(p)
	}
	if anchored {
		return pos == len(path) || (len(parts) > 1 && strings.HasSuffix(path, parts[len(parts)-1]))
	}
	return true
}

func pathOf(u string) string {
	p, err := url.Parse(u)
	if err != nil {
		return u
	}
	if p.RawQuery != "" {
		return p.EscapedPath() + "?" + p.RawQuery
	}
	if p.Path == "" {
		return "/"
	}
	return p.EscapedPath()
}

func sameHost(u, host string) bool {
	p, err := url.Parse(u)
	return err == nil && strings.EqualFold(p.Host, host)
}

func canonicalPath(u string) string {
	p, err := url.Parse(u)
	if err != nil {
		return u
	}
	return strings.ToLower(p.Host) + strings.TrimSuffix(p.Path, "/")
}

var reEnglish = regexp.MustCompile(`(?i)/en([/_-]|$)|[/_-]en(_gb|-gb)?/`)

func english(u string) bool { return reEnglish.MatchString(u) }
