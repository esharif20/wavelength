// Package jobs holds the job Event (schemas/event.json, kind "job") and the
// Posting every source parses into, plus the ids that make dedupe work:
// canonical_key, event_id and the SimHash of company|title|city.
package jobs

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"hash/fnv"
	"math/bits"
	"regexp"
	"strings"
	"time"
)

// Section is one headed block of a job ad. Sources that pre-split the ad
// (Lever lists, Workable h3 blocks) fill Sections; others leave HTML only.
type Section struct {
	Heading string
	Items   []string
}

// Salary is the pay record: the range the posting states, or (only in
// Event.PayEstimate) an estimate. Min, Max, Currency and Period keep their
// original meaning so older readers still work; the rest is additive.
type Salary struct {
	Min      *float64 `json:"min"`
	Max      *float64 `json:"max"`
	Currency *string  `json:"currency"`
	// Period is year|month|week|day|hour as stated; nil reads as year.
	Period *string `json:"period,omitempty"`
	// Layer is stated_structured (an ATS or JSON-LD field), stated_text (the
	// ad's own words) or estimated. "none" is never stored: no pay is a nil
	// Salary, with Event.PayDisclosed false when the ad says "competitive".
	Layer string `json:"layer,omitempty"`
	// AnnualMin and AnnualMax are Min and Max times the period's yearly
	// factor, so pay in different periods sorts on one scale.
	AnnualMin *float64 `json:"annual_min,omitempty"`
	AnnualMax *float64 `json:"annual_max,omitempty"`
	// Source names the field or method: "lever.salaryRange", "text", "knn".
	Source string `json:"source,omitempty"`
	// Confidence is high|medium|low.
	Confidence string `json:"confidence,omitempty"`
	// Variable marks pay with a bonus, commission or OTE part; Min and Max
	// stay base pay.
	Variable bool `json:"variable,omitempty"`
	// ProRata marks a full-time figure paid pro rata.
	ProRata bool `json:"pro_rata,omitempty"`
	// N is how many stated postings an estimate rests on.
	N int `json:"n,omitempty"`
}

type ATS struct {
	Type  string `json:"type"`
	Slug  string `json:"slug"`
	JobID string `json:"job_id"`
}

type Company struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type Location struct {
	Raw     string  `json:"raw"`
	Country *string `json:"country"`
	City    *string `json:"city"`
}

// Posting is a job as a source returns it, before cleaning. Scope names the
// listing it came from ("greenhouse:monzo"); a job missing from a full fetch
// of its scope is closed.
type Posting struct {
	Source      string
	SourceID    string
	Scope       string
	ATS         *ATS
	Company     Company
	Title       string
	HTML        string // description HTML (or plain text for HN)
	Sections    []Section
	Location    Location
	Remote      string // onsite|hybrid|remote|unknown
	Seniority   string // structured hint from the source, "" if none
	Category    string // source department/category/team, "" if none
	Salary      *Salary
	PublishedAt time.Time
	ClosesAt    *time.Time
	URL         string
	ApplyURL    string
	Sponsor     *bool
}

// Event is the job Event published to events.raw.
type Event struct {
	EventID     string    `json:"event_id"`
	Kind        string    `json:"kind"`
	Source      string    `json:"source"`
	SourceID    string    `json:"source_id"`
	URL         string    `json:"url"`
	Title       string    `json:"title"`
	Text        string    `json:"text"`
	PublishedAt string    `json:"published_at"`
	ContentHash string    `json:"content_hash"`
	Run         *struct{} `json:"run"`
	Trace       Trace     `json:"trace"`
	Company     Company   `json:"company"`
	Location    Location  `json:"location"`
	Remote      string    `json:"remote"`
	Seniority   string    `json:"seniority"`
	Field       string    `json:"field,omitempty"`
	// RoleType is jobclass.RoleType of the title and level (JR-51); the
	// matcher drops it for profiles whose role_types do not list it.
	RoleType string `json:"role_type,omitempty"`
	// LevelSource is "inferred" when RoleType was read from the ad's years
	// or words because the title and tag stated no level, else "title"
	// (absent for unstated). LevelEvidence is the phrase it rests on.
	LevelSource   string  `json:"level_source,omitempty"`
	LevelEvidence string  `json:"level_evidence,omitempty"`
	Salary        *Salary `json:"salary"`
	// PayDisclosed is false when the ad says pay is "competitive" or "DOE"
	// and states no figure; nil when it says nothing either way.
	PayDisclosed *bool `json:"pay_disclosed,omitempty"`
	// PayEstimate is never stated pay; it lives apart from Salary so
	// nothing that sorts or filters on stated pay picks it up by mistake.
	PayEstimate  *Salary `json:"pay_estimate,omitempty"`
	ClosesAt     *string `json:"closes_at"`
	ApplyURL     *string `json:"apply_url"`
	ATS          *ATS    `json:"ats"`
	Sponsor      *bool   `json:"sponsor"`
	CanonicalKey string  `json:"canonical_key"`
	Lifecycle    string  `json:"lifecycle"`
	// CloseReason says why a closed Event closed: absent_2_runs,
	// http_404_410 or valid_through.
	CloseReason      string   `json:"close_reason,omitempty"`
	Requirements     []string `json:"requirements"`
	Responsibilities []string `json:"responsibilities"`
	Skills           []string `json:"skills"`
	// Stated are the must-haves the ad states (JR-60), each with its
	// sentence; reqs.Tag fills them.
	Stated []Stated `json:"stated,omitempty"`
	// FullText is every visible line of the ad, uncut: Text stops at
	// MaxText and loses pay and must-haves at the end. The api keeps it in
	// the per-job archive object, never in the day packs.
	FullText string `json:"full_text,omitempty"`
	// GuardFlags lists what the posting guard stripped; not in the schema's
	// required set, kept so the UI and tailor can warn about the ad.
	GuardFlags []string `json:"guard_flags,omitempty"`
}

// Stated is one requirement an ad states (services/ingest/internal/reqs).
type Stated struct {
	Kind      string `json:"kind"`
	Value     string `json:"value"`
	Subject   string `json:"subject,omitempty"`
	Essential bool   `json:"essential"`
	Quote     string `json:"quote"`
}

// MaxFullText bounds FullText so one runaway page cannot bloat a Pub/Sub
// message; measured ads run to about 12k runes.
const MaxFullText = 40000

type Trace struct {
	PublishedAt string `json:"published_at,omitempty"`
}

// MaxText is schemas/event.json text maxLength.
const MaxText = 2000

// EventID is the first 16 hex of sha256("job:" + canonical_key), so an
// edited job keeps its id and its deliveries.
func EventID(canonicalKey string) string {
	h := sha256.Sum256([]byte("job:" + canonicalKey))
	return hex.EncodeToString(h[:])[:16]
}

// ContentHash is sha256 hex of title + "\n" + text, as for every Event.
func ContentHash(title, text string) string {
	h := sha256.Sum256([]byte(title + "\n" + text))
	return hex.EncodeToString(h[:])
}

var nonWord = regexp.MustCompile(`[^a-z0-9]+`)

// Normalise lowercases and collapses everything but letters and digits to
// single spaces, so "Monzo Ltd." and "monzo ltd" compare equal.
func Normalise(s string) string {
	return strings.TrimSpace(nonWord.ReplaceAllString(strings.ToLower(s), " "))
}

var legalSuffix = regexp.MustCompile(`( (ltd|limited|plc|llp|llc|inc|incorporated|gmbh|sa|bv|corp|corporation|co|uk|group|holdings))+$`)

// CompanyName normalises a company name and drops legal suffixes, so the same
// employer named "Monzo" by one source and "Monzo Ltd" by another dedupes.
func CompanyName(s string) string {
	return legalSuffix.ReplaceAllString(Normalise(s), "")
}

// SimHash is the 64-bit SimHash of normalised company|title|city over word
// unigrams and bigrams, so reordered or lightly reworded titles stay within
// a few bits of each other.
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

// SimHashBits is the Hamming distance at or under which two jobs are the same.
const SimHashBits = 3

// Near reports whether two SimHashes are within SimHashBits.
func Near(a, b uint64) bool { return bits.OnesCount64(a^b) <= SimHashBits }

// Bands splits a SimHash into 4 tagged 16-bit bands. Two hashes within 3 bits
// share at least one band (pigeonhole), so an array-contains-any query on
// bands finds every near duplicate.
func Bands(h uint64) []string {
	out := make([]string, 4)
	for i := range out {
		out[i] = fmt.Sprintf("%d:%04x", i, (h>>(16*i))&0xffff)
	}
	return out
}

// CanonicalKey is "{ats.type}:{ats.slug}:{ats.job_id}" when the ATS is known,
// else "simhash:" + 16 hex of SimHash(company, title, city).
func CanonicalKey(p Posting) string {
	if p.ATS != nil && p.ATS.Type != "" && p.ATS.Slug != "" && p.ATS.JobID != "" {
		return p.ATS.Type + ":" + p.ATS.Slug + ":" + p.ATS.JobID
	}
	return fmt.Sprintf("simhash:%016x", SimHash(p.Company.Name, p.Title, deref(p.Location.City)))
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// Str returns a pointer to s, or nil for "".
func Str(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
