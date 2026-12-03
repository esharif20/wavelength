// Package posting normalises what identifies a job posting across sources
// and services: ingest's twin check, the api's Rekey and search dedupe use
// these one functions, so they agree on "the same posting". On 2026-12-03
// a parser change trimmed Workable fields that were padded with newlines:
// the same posting then had two keys and two URL texts.
package posting

import (
	"net/url"
	"strings"
)

// URL is the apply URL compared across ids: surrounding whitespace
// trimmed, scheme and host lower-cased, the trailing slash and fragment
// dropped. The path and query keep their case (ids are case-sensitive).
func URL(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" {
		return strings.TrimSuffix(s, "/")
	}
	u.Scheme, u.Host, u.Fragment = strings.ToLower(u.Scheme), strings.ToLower(u.Host), ""
	u.Path = strings.TrimSuffix(u.Path, "/")
	return u.String()
}

// Key is a canonical key with all whitespace removed: a feed that pads its
// ids (Workable's "\n      85A14A8F39\n    ") and one that trims them name
// the same posting.
func Key(k string) string {
	return strings.Join(strings.Fields(k), "")
}
