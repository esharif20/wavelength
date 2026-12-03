// Package seed loads tech companies, their ATS slugs and sponsor flags into
// the Firestore companies collection. Parsers read from io.Reader and return
// values, and the writer sits behind a small interface so tests need no network.
package seed

import (
	"context"
	"strings"
)

// ATS identifies the job board that hosts a company's postings.
type ATS struct {
	Type string `json:"type" firestore:"type"`
	Slug string `json:"slug" firestore:"slug"`
}

// Company is the companies/{company_id} document. WatchedBy is never written
// by the seed, so users' watch lists survive a re-run.
type Company struct {
	Name      string   `json:"name" firestore:"name"`
	LegalName string   `json:"legal_name,omitempty" firestore:"-"` // register name when it differs
	Domain    string   `json:"domain" firestore:"domain"`
	ATS       ATS      `json:"ats" firestore:"ats"`
	Stage     string   `json:"stage" firestore:"stage"`
	Sponsor   *bool    `json:"-" firestore:"sponsor"` // true on a register match, else nil; never false
	Tags      []string `json:"tags" firestore:"tags"`
	// Handles for the company signal sources (JR-22), where known.
	GitHubOrg string `json:"github_org,omitempty" firestore:"github_org,omitempty"`
	CHNumber  string `json:"companies_house_number,omitempty" firestore:"companies_house_number,omitempty"`
}

// CompanyID returns the document id for a company name: the normalised name
// as lowercase a-z0-9 words joined by '-'. Ingest uses the same function so
// both sides agree on ids.
func CompanyID(name string) string {
	return strings.Join(normTokens(name), "-")
}

// NormalizeName lowercases, strips punctuation and drops trailing corporate
// suffixes so "Monzo Bank Ltd." and "monzo bank" compare equal.
func NormalizeName(name string) string {
	return strings.Join(normTokens(name), " ")
}

// Suffixes are only stripped from the end, so a name like "UK Power" keeps its
// first word. At least one token always remains.
var suffixes = map[string]bool{
	"ltd": true, "limited": true, "plc": true, "llp": true, "inc": true,
	"uk": true, "group": true, "llc": true,
}

func normTokens(name string) []string {
	name = strings.ReplaceAll(strings.ToLower(name), "&", " and ")
	toks := strings.FieldsFunc(name, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9')
	})
	for len(toks) > 1 && suffixes[toks[len(toks)-1]] {
		toks = toks[:len(toks)-1]
	}
	return toks
}

// Writer persists one company document by id. Implementations must merge so
// fields the seed does not own (watched_by) are left alone.
type Writer interface {
	Put(ctx context.Context, id string, c Company) error
}

// Merge combines company lists by CompanyID. The first entry for an id wins,
// except that a later entry fills a missing ATS, domain, stage or legal name.
// Tags are unioned. Entries with an empty id are dropped.
func Merge(lists ...[]Company) map[string]Company {
	out := map[string]Company{}
	for _, list := range lists {
		for _, c := range list {
			id := CompanyID(c.Name)
			if id == "" {
				continue
			}
			cur, ok := out[id]
			if !ok {
				out[id] = c
				continue
			}
			if cur.ATS.Slug == "" {
				cur.ATS = c.ATS
			}
			if cur.Domain == "" {
				cur.Domain = c.Domain
			}
			if cur.Stage == "" {
				cur.Stage = c.Stage
			}
			if cur.LegalName == "" {
				cur.LegalName = c.LegalName
			}
			cur.Tags = unionTags(cur.Tags, c.Tags)
			out[id] = cur
		}
	}
	return out
}

func unionTags(a, b []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, t := range append(append([]string{}, a...), b...) {
		if !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
	}
	return out
}

// Stats counts what a run did.
type Stats struct{ Companies, Sponsors int }

// Run sets the sponsor flag from reg and writes every company. A name
// matches if either its name or legal name is on the register. No match is
// null, not false: brand and legal names differ ("Wise" vs "Wise Payments
// Ltd"), so a miss does not mean the company cannot sponsor, and the visa
// filter drops only sponsor == false.
func Run(ctx context.Context, w Writer, companies map[string]Company, reg *Register) (Stats, error) {
	var st Stats
	for id, c := range companies {
		c.Sponsor = nil
		if reg.Has(c.Name) || (c.LegalName != "" && reg.Has(c.LegalName)) {
			yes := true
			c.Sponsor = &yes
		}
		if c.Tags == nil {
			c.Tags = []string{"tech"}
		}
		if w != nil {
			if err := w.Put(ctx, id, c); err != nil {
				return st, err
			}
		}
		st.Companies++
		if c.Sponsor != nil {
			st.Sponsors++
		}
	}
	return st, nil
}
