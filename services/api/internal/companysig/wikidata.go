package companysig

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/blob"
)

// Facts is what Wikidata says about a company name. Checked is when it was
// asked; a name with no match is cached too (QID empty), so it is not asked
// again for FactsTTL.
type Facts struct {
	QID       string    `json:"qid,omitempty"`
	Employees int       `json:"employees,omitempty"`
	Founded   int       `json:"founded,omitempty"`
	Ambiguous bool      `json:"ambiguous,omitempty"`
	Checked   time.Time `json:"checked"`
}

// FactsTTL is how long a Wikidata answer is kept (owner ask: 30 days).
const FactsTTL = 30 * 24 * time.Hour

// BatchSize is the names one SPARQL query asks about: the query service
// limits clients to about one query a minute under load, so one query per
// packer run (every 15 min) fills 1,200 companies in about 3 hours.
const BatchSize = 100

// ErrRateLimited is the query service's 429: the run stops and the next
// one retries.
var ErrRateLimited = errors.New("wikidata: rate limited")

// Wikidata asks the public Wikidata query service (no key). The User-Agent
// is generic: no owner or project details leave in it.
type Wikidata struct {
	HTTP     *http.Client
	Endpoint string // default https://query.wikidata.org/sparql
}

// Lookup answers for every name: a match is an item whose English label or
// alias is exactly the name and which is an instance of a business
// (Q4830453, through subclasses). Two items with different size bands make
// the answer Ambiguous, so it is never shown.
func (w Wikidata) Lookup(ctx context.Context, names []string, now time.Time) (map[string]Facts, error) {
	if len(names) == 0 {
		return map[string]Facts{}, nil
	}
	var vals strings.Builder
	for _, n := range names {
		vals.WriteString(strconv.Quote(n))
		vals.WriteString("@en ")
	}
	q := `SELECT ?name ?item ?emp ?inc WHERE {
  VALUES ?name { ` + vals.String() + ` }
  { ?item rdfs:label ?name } UNION { ?item skos:altLabel ?name }
  ?item wdt:P31/wdt:P279* wd:Q4830453 .
  OPTIONAL { ?item wdt:P1128 ?emp }
  OPTIONAL { ?item wdt:P571 ?inc }
}`
	ep := w.Endpoint
	if ep == "" {
		ep = "https://query.wikidata.org/sparql"
	}
	req, err := http.NewRequestWithContext(ctx, "POST", ep, strings.NewReader(url.Values{"query": {q}}.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/sparql-results+json")
	req.Header.Set("User-Agent", "job-radar-company-signal/1.0")
	hc := w.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 90 * time.Second}
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusTooManyRequests {
		return nil, ErrRateLimited
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("wikidata: %s", resp.Status)
	}
	var r struct {
		Results struct {
			Bindings []map[string]struct {
				Value string `json:"value"`
			} `json:"bindings"`
		} `json:"results"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 32<<20)).Decode(&r); err != nil {
		return nil, err
	}
	type item struct{ emp, inc int }
	found := map[string]map[string]*item{} // name -> qid -> facts
	for _, b := range r.Results.Bindings {
		n, it := b["name"].Value, b["item"].Value
		qid := it[strings.LastIndex(it, "/")+1:]
		if found[n] == nil {
			found[n] = map[string]*item{}
		}
		x := found[n][qid]
		if x == nil {
			x = &item{}
			found[n][qid] = x
		}
		// Several counts over the years: the largest (companies listed
		// here mostly grew; a band, not a figure, is what is shown).
		if v, err := strconv.ParseFloat(b["emp"].Value, 64); err == nil && int(v) > x.emp {
			x.emp = int(v)
		}
		if v := b["inc"].Value; len(v) >= 4 {
			if y, err := strconv.Atoi(v[:4]); err == nil && (x.inc == 0 || y < x.inc) {
				x.inc = y
			}
		}
	}
	out := make(map[string]Facts, len(names))
	for _, n := range names {
		f := Facts{Checked: now}
		qids := make([]string, 0, len(found[n]))
		for q := range found[n] {
			qids = append(qids, q)
		}
		sort.Strings(qids)
		bands := map[string]bool{}
		for _, q := range qids {
			x := found[n][q]
			if x.emp > 0 {
				bands[BandOf(x.emp)] = true
			}
			// The item with a count wins; among equals, the first id.
			if f.QID == "" || (f.Employees == 0 && x.emp > 0) {
				f.QID, f.Employees, f.Founded = q, x.emp, x.inc
			}
		}
		f.Ambiguous = len(bands) > 1
		out[NameKey(n)] = f
	}
	return out, nil
}

// cacheName is the facts cache's object in the jobs bucket.
const cacheName = "companies/wikidata.json.gz"

// Cache keeps Facts by NameKey in one object.
type Cache struct{ Blob blob.Store }

func (c Cache) Load(ctx context.Context) (map[string]Facts, error) {
	b, _, err := c.Blob.Get(ctx, cacheName)
	if errors.Is(err, blob.ErrNotFound) {
		return map[string]Facts{}, nil
	}
	if err != nil {
		return nil, err
	}
	zr, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	out := map[string]Facts{}
	if err := json.NewDecoder(zr).Decode(&out); err != nil {
		return nil, err
	}
	return out, nil
}

func (c Cache) Save(ctx context.Context, f map[string]Facts) error {
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if err := json.NewEncoder(zw).Encode(f); err != nil {
		return err
	}
	if err := zw.Close(); err != nil {
		return err
	}
	return c.Blob.Put(ctx, cacheName, buf.Bytes())
}

// Looker is Wikidata.Lookup (a fake in tests).
type Looker interface {
	Lookup(ctx context.Context, names []string, now time.Time) (map[string]Facts, error)
}

// Refresh asks about up to BatchSize names that are not cached or were
// asked more than FactsTTL ago, companies with the most open roles first,
// and saves the answers. It returns how many it asked; a rate limit asks
// none and is not an error (the next run retries).
func Refresh(ctx context.Context, c Cache, w Looker, now time.Time, sigs map[string]Signal) (int, error) {
	facts, err := c.Load(ctx)
	if err != nil {
		return 0, err
	}
	type due struct {
		name string
		open int
	}
	seen := map[string]bool{}
	var todo []due
	for _, s := range sigs {
		k := NameKey(s.Name)
		if s.Name == "" || seen[k] {
			continue
		}
		seen[k] = true
		if f, ok := facts[k]; ok && now.Sub(f.Checked) < FactsTTL {
			continue
		}
		todo = append(todo, due{s.Name, s.Open})
	}
	sort.Slice(todo, func(i, k int) bool {
		if todo[i].open != todo[k].open {
			return todo[i].open > todo[k].open
		}
		return todo[i].name < todo[k].name
	})
	if len(todo) > BatchSize {
		todo = todo[:BatchSize]
	}
	if len(todo) == 0 {
		return 0, nil
	}
	names := make([]string, len(todo))
	for i, d := range todo {
		names[i] = d.name
	}
	got, err := w.Lookup(ctx, names, now)
	if errors.Is(err, ErrRateLimited) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	for k, f := range got {
		facts[k] = f
	}
	return len(names), c.Save(ctx, facts)
}
