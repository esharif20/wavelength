// Package aim reads a sentence about what the owner is open to and proposes
// interest phrases (own spokes) with a tier each, plus role-type changes.
// It is rules only, with no model and no taxonomy: a sentence is split
// into phrases, hedge words set the tier, level words become role types,
// and a few acronyms are spelled out for the embedder while the label
// stays as typed. Nothing here saves: the owner confirms each proposal.
package aim

import (
	"regexp"
	"sort"
	"strings"
)

// Tier is how much the owner wants a phrase. Its weight is the very number
// the Steer dial edits for that spoke (TierOf reads a dial back).
type Tier int

const (
	None Tier = iota
	Maybe
	Open
	Primary
)

var tierWeight = map[Tier]float64{Primary: 0.35, Open: 0.25, Maybe: 0.15}

// Weight is the spoke weight a tier sets.
func (t Tier) Weight() float64 { return tierWeight[t] }

func (t Tier) String() string {
	return map[Tier]string{None: "none", Maybe: "maybe", Open: "open", Primary: "primary"}[t]
}

// TierOf is the tier nearest a dialled weight; None for 0 or below (not an
// interest, or an avoidance).
func TierOf(w float64) Tier {
	if w <= 0 {
		return None
	}
	best, bd := None, 2.0
	for _, t := range []Tier{Primary, Open, Maybe} {
		if d := abs(w - t.Weight()); d < bd {
			best, bd = t, d
		}
	}
	return best
}

func abs(x float64) float64 {
	if x < 0 {
		return -x
	}
	return x
}

// Chip is one proposed phrase: Label as the owner typed it (trimmed to a
// spoke label), Text what is embedded (acronyms spelled out).
type Chip struct {
	Label string `json:"label"`
	Text  string `json:"text"`
	Tier  Tier   `json:"-"`
}

// Parsed is a sentence read into proposals.
type Parsed struct {
	Chips []Chip
	// RoleTypes are role types the level words ask for, in first-mention
	// order; each is proposed as its own toggle, never set silently.
	RoleTypes []string
	// Notes say what a level word could not become.
	Notes []string
}

// MaxLabel is core.SpokeLabel's limit.
const MaxLabel = 40

// Hedges, longest first so "could consider" wins over "consider".
var hedges = map[string]Tier{
	"mainly": Primary, "mostly": Primary, "primarily": Primary, "especially": Primary, "ideally": Primary,
	"above all": Primary, "focus on": Primary, "focused on": Primary, "most interested in": Primary,
	"really want": Primary, "first choice": Primary,
	"open to": Open, "also": Open, "interested in": Open, "happy to do": Open, "happy with": Open,
	"would consider": Open, "fine with": Open,
	"maybe": Maybe, "perhaps": Maybe, "possibly": Maybe, "might": Maybe, "at a push": Maybe,
	"if needed": Maybe, "could consider": Maybe, "a bit of": Maybe,
}

var fillers = []string{
	"i'm looking for", "im looking for", "i am looking for", "looking for", "i want", "i'd like", "id like",
	"i would like", "i like", "roles in", "jobs in", "work in", "working in", "working on", "something in",
	"anything in", "things like", "stuff like", "such as", "e.g.", "eg", "like", "in", "on", "with", "for",
	"some", "a", "an", "the", "to", "do", "doing",
}

var trailing = []string{"roles", "role", "jobs", "job", "positions", "position", "work", "stuff", "opportunities", "type"}

// levels map level words to role types (lib/go jobclass names).
var levels = []struct {
	re    *regexp.Regexp
	types []string
	note  string
}{
	{re: regexp.MustCompile(`(?i)\b(early[- ]careers?|entry[- ]level)\b`), types: []string{"graduate", "junior", "internship"}},
	{re: regexp.MustCompile(`(?i)\b(new grads?|graduates?|grads?)\b`), types: []string{"graduate"}},
	{re: regexp.MustCompile(`(?i)\b(juniors?|jr)\b`), types: []string{"junior"}},
	{re: regexp.MustCompile(`(?i)\b(internships?|interns?)\b`), types: []string{"internship"}},
	{re: regexp.MustCompile(`(?i)\b(placements?|year in industry)\b`), types: []string{"placement"}},
	{re: regexp.MustCompile(`(?i)\b(senior|staff|principal)\b`), note: "senior: there is no role type for it; 'Up to' in your rules sets the highest level"},
}

// acronyms are spelled out for the embedder, which reads them loosely.
var acronyms = map[string]string{
	"fde": "forward deployed engineer", "fdes": "forward deployed engineers", "swe": "software engineer",
	"sre": "site reliability engineering", "ml": "machine learning", "mle": "machine learning engineer",
	"nlp": "natural language processing", "hpc": "high performance computing", "llm": "large language model",
	"llms": "large language models", "rl": "reinforcement learning", "infra": "infrastructure",
}

var (
	splitRe   = regexp.MustCompile(`(?i)[,;\n/&]|\b(and|or|plus)\b`)
	leadRe    = alternation(append(keys(hedges), fillers...), `^\s*(`, `)\b\.?\s*`)
	trailRe   = alternation(trailing, `\s*\b(`, `)\s*$`)
	acronymRe = alternation(keys(acronyms), `\b(`, `)\b`)
	letterRe  = regexp.MustCompile(`\pL|\pN`)
)

func keys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

// alternation is a case-insensitive regexp over words, longest first.
func alternation(words []string, pre, post string) *regexp.Regexp {
	ws := append([]string(nil), words...)
	sort.Slice(ws, func(i, j int) bool { return len(ws[i]) > len(ws[j]) })
	for i, w := range ws {
		ws[i] = regexp.QuoteMeta(w)
	}
	return regexp.MustCompile(`(?i)` + pre + strings.Join(ws, "|") + post)
}

// Parse reads text into proposals. A hedge holds for the phrases after it
// until the next one; with none, a phrase is Open (+0.25, what a typed
// interest has always started at).
func Parse(text string) Parsed {
	var out Parsed
	seenType := map[string]bool{}
	seenNote := map[string]bool{}
	seen := map[string]bool{}
	tier := Open
	for _, seg := range splitRe.Split(text, -1) {
		for _, l := range levels {
			if !l.re.MatchString(seg) {
				continue
			}
			seg = l.re.ReplaceAllString(seg, " ")
			for _, t := range l.types {
				if !seenType[t] {
					seenType[t] = true
					out.RoleTypes = append(out.RoleTypes, t)
				}
			}
			if l.note != "" && !seenNote[l.note] {
				seenNote[l.note] = true
				out.Notes = append(out.Notes, l.note)
			}
		}
		seg = strings.Join(strings.Fields(seg), " ")
		for {
			m := leadRe.FindStringSubmatch(seg)
			if m == nil {
				if t := trailRe.ReplaceAllString(seg, ""); t != seg {
					seg = t
					continue
				}
				break
			}
			if t, ok := hedges[strings.ToLower(m[1])]; ok {
				tier = t
			}
			seg = seg[len(m[0]):]
		}
		seg = strings.Trim(seg, " .!?:-\"'()")
		label := clip(seg)
		if len([]rune(label)) < 2 || !letterRe.MatchString(label) || seen[strings.ToLower(label)] {
			continue
		}
		seen[strings.ToLower(label)] = true
		out.Chips = append(out.Chips, Chip{Label: label, Text: spell(label), Tier: tier})
	}
	return out
}

// clip trims s to whole words within MaxLabel runes.
func clip(s string) string {
	if len([]rune(s)) <= MaxLabel {
		return s
	}
	var b []string
	n := 0
	for _, w := range strings.Fields(s) {
		if n+len([]rune(w))+len(b) > MaxLabel {
			break
		}
		b = append(b, w)
		n += len([]rune(w))
	}
	return strings.Join(b, " ")
}

func spell(label string) string {
	return acronymRe.ReplaceAllStringFunc(label, func(w string) string { return acronyms[strings.ToLower(w)] })
}

// expansions widen a phrase that matches few jobs. A short hand list, not
// a taxonomy: the label stays and only the embedded text changes.
var expansions = map[string]string{
	"low-level":           "systems programming, embedded, compilers",
	"low level":           "systems programming, embedded, compilers",
	"systems programming": "systems programming, embedded, compilers, operating systems",
	"data systems":        "data engineering, databases, distributed data systems",
	"infrastructure":      "platform engineering, cloud infrastructure, site reliability",
	"infra":               "platform engineering, cloud infrastructure, site reliability",
	"robotics":            "robotics software, autonomy, perception, control systems",
	"quant":               "quantitative developer, trading systems, low latency",
	"fde":                 "forward deployed engineer, solutions engineer, customer engineering",
}

// Expansion is a wider embedded text for label, if the hand list has one.
func Expansion(label string) (string, bool) {
	x, ok := expansions[strings.ToLower(strings.Join(strings.Fields(label), " "))]
	return x, ok
}
