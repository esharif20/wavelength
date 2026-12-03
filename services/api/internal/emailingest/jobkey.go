package emailingest

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"hash/fnv"
	"math/bits"
	"regexp"
	"strings"
)

// The ids below are ported from services/ingest/internal/jobs (service
// modules never import each other); golden tests in both pin them, so a
// LinkedIn alert and an ATS posting of the same job hash the same way.

var nonWord = regexp.MustCompile(`[^a-z0-9]+`)

// Normalise lowercases and collapses everything but letters and digits.
func Normalise(s string) string {
	return strings.TrimSpace(nonWord.ReplaceAllString(strings.ToLower(s), " "))
}

var legalSuffix = regexp.MustCompile(`( (ltd|limited|plc|llp|llc|inc|incorporated|gmbh|sa|bv|corp|corporation|co|uk|group|holdings))+$`)

// CompanyName normalises a company name and drops legal suffixes.
func CompanyName(s string) string {
	return legalSuffix.ReplaceAllString(Normalise(s), "")
}

// SimHash is the 64-bit SimHash of normalised company|title|city over word
// unigrams and bigrams (ingest's jobs.SimHash).
func SimHash(company, title, city string) uint64 {
	words := strings.Fields(CompanyName(company) + " | " + Normalise(title) + " | " + Normalise(city))
	var feats []string
	for i, w := range words {
		feats = append(feats, w)
		if i > 0 {
			feats = append(feats, words[i-1]+" "+w)
		}
	}
	var v [64]int
	for _, f := range feats {
		h := fnv.New64a()
		h.Write([]byte(f))
		x := h.Sum64()
		for b := 0; b < 64; b++ {
			if x&(1<<b) != 0 {
				v[b]++
			} else {
				v[b]--
			}
		}
	}
	var out uint64
	for b := 0; b < 64; b++ {
		if v[b] > 0 {
			out |= 1 << b
		}
	}
	return out
}

// Near is ingest's same-job test: SimHashes within 3 bits.
func Near(a, b uint64) bool { return bits.OnesCount64(a^b) <= 3 }

// Bands are the 4 tagged 16-bit bands ingest stores as simhash_bands.
func Bands(h uint64) []string {
	out := make([]string, 4)
	for i := range out {
		out[i] = fmt.Sprintf("%d:%04x", i, (h>>(16*i))&0xffff)
	}
	return out
}

// CanonicalKey is the contract's non-ATS key: an alert carries no ATS id.
func CanonicalKey(company, title, city string) string {
	return fmt.Sprintf("simhash:%016x", SimHash(company, title, city))
}

// EventID is the first 16 hex of sha256("job:" + canonical_key).
func EventID(key string) string {
	h := sha256.Sum256([]byte("job:" + key))
	return hex.EncodeToString(h[:])[:16]
}

// Place is a LinkedIn location line read into the Event's fields.
type Place struct {
	Raw     string
	City    string
	Country string // ISO 3166 alpha-2, "" when unknown
	Remote  string // onsite|hybrid|remote|unknown
}

var workMode = regexp.MustCompile(`(?i)\s*\((remote|hybrid|on-site|onsite)\)\s*$`)

var countries = map[string]string{
	"united kingdom": "GB", "uk": "GB", "england": "GB", "scotland": "GB", "wales": "GB",
	"northern ireland": "GB", "ireland": "IE", "united states": "US", "germany": "DE",
	"france": "FR", "netherlands": "NL", "spain": "ES", "canada": "CA",
}

// ReadPlace reads "London, England, United Kingdom (Hybrid)" style lines.
func ReadPlace(raw string) Place {
	p := Place{Raw: raw, Remote: "unknown"}
	s := raw
	if m := workMode.FindStringSubmatch(s); m != nil {
		switch strings.ToLower(m[1]) {
		case "remote":
			p.Remote = "remote"
		case "hybrid":
			p.Remote = "hybrid"
		default:
			p.Remote = "onsite"
		}
		s = s[:len(s)-len(m[0])]
	}
	parts := strings.Split(s, ",")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	if c, ok := countries[strings.ToLower(parts[len(parts)-1])]; ok {
		p.Country = c
	}
	city := parts[0]
	if strings.EqualFold(city, "remote") {
		p.Remote = "remote"
		city = ""
	}
	if _, isCountry := countries[strings.ToLower(city)]; isCountry {
		city = ""
	}
	city = strings.TrimSuffix(strings.TrimPrefix(city, "Greater "), " Area")
	city = strings.TrimSuffix(city, " Metropolitan")
	p.City = city
	return p
}
