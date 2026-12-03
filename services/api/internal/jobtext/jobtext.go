// Package jobtext reads requirements, responsibilities and skills out of a
// job ad the owner pasted (QA C2), so a pasted job feeds Market and Fit as an
// ingested one does.
//
// It mirrors services/ingest/internal/clean (heading lexicon) and
// services/ingest/internal/skills (taxonomy matcher). Go's internal rule
// keeps the api from importing them. Pasted text is plain lines rather than
// HTML, so only the heading and bullet handling is repeated here. If the
// ingest lexicon or matcher changes, change this copy too: the market panel
// counts skills across both.
package jobtext

import (
	"encoding/json"
	"io"
	"os"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Section classes and heading lexicon, as in ingest/internal/clean.
const (
	secOther = iota
	secResp
	secReq
	secBoiler
)

var (
	headBoiler = regexp.MustCompile(`(?i)\b(about (us|the company|the team|[A-Z]\w+$)|who we are|our (mission|story|values|culture)|benefits|perks|what we offer|why join|life at|compensation|salary|equal opportunit|diversity|inclusion|we are an equal|reasonable adjustment|accommodation|privacy|ai disclaimer|good stuff|sustainability|how to apply|interview process|our process|recruitment process|location)\b`)
	headResp   = regexp.MustCompile(`(?i)(what you['’]?ll (do|be doing|work on)|the role|about the role|role overview|responsibilit|your day|day[- ]to[- ]day|what you will do|in this role|your impact|you will|the job|the opportunity|key duties|duties|what the job involves|the work)`)
	headReq    = regexp.MustCompile(`(?i)(who you are|what we['’]?re looking for|looking for|requirements|required|qualifications|skills|you have|you['’]ll have|you will have|about you|experience|must[- ]have|nice to have|bonus|preferred|what we value|what we require|you might be|ideal candidate|you bring|what you bring|what excites us|what we (want|need)|you should have|we['’]d love|we['’]re after)`)
	lineBoiler = regexp.MustCompile(`(?i)(equal opportunit|base salary|salary ranges? (is|are)|pay range|equal employment|without regard to (race|age|gender)|reasonable adjustment|privacy (notice|policy)|protected characteristic|we are committed to (diversity|creating an inclusive)|e-verify|applicants? (with disabilities|requiring)|recruitment agenc|do not accept unsolicited)`)
	bullet     = regexp.MustCompile(`^\s*(?:[-*•·–—▪◦‣]|\d{1,2}[.)])\s+`)
)

// Bounds on what a paste can put into an Event.
const (
	maxItems    = 40
	maxItemRune = 500
	maxHeading  = 80
)

func classify(heading string) int {
	switch {
	case headBoiler.MatchString(heading) && !headReq.MatchString(heading) && !headResp.MatchString(heading):
		return secBoiler
	case headReq.MatchString(heading):
		return secReq
	case headResp.MatchString(heading):
		return secResp
	}
	return secOther
}

// heading reports whether a non-bullet line opens a section: a short line
// ending in ':' or one the lexicon names ("Requirements", "About us").
func heading(line string) (int, bool) {
	if utf8.RuneCountInString(line) > maxHeading || strings.HasSuffix(line, ".") {
		return 0, false
	}
	c := classify(strings.TrimSuffix(line, ":"))
	return c, strings.HasSuffix(line, ":") || c != secOther
}

func clip(s string) string {
	if r := []rune(s); len(r) > maxItemRune {
		return string(r[:maxItemRune])
	}
	return s
}

// Sections splits pasted ad text into requirement and responsibility items,
// dropping boilerplate. Both are non-nil.
func Sections(text string) (reqs, resps []string) {
	reqs, resps = []string{}, []string{}
	cls := secOther
	for _, raw := range strings.Split(text, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		isBullet := bullet.MatchString(line)
		if !isBullet {
			if c, ok := heading(line); ok {
				cls = c
				continue
			}
		}
		item := strings.TrimSpace(bullet.ReplaceAllString(line, ""))
		if item == "" || lineBoiler.MatchString(item) {
			continue
		}
		switch {
		case cls == secReq && len(reqs) < maxItems:
			reqs = append(reqs, clip(item))
		case cls == secResp && len(resps) < maxItems:
			resps = append(resps, clip(item))
		}
	}
	return reqs, resps
}

// Taxonomy is radars/skills/tech.json; the matcher below is
// ingest/internal/skills unchanged.
type Taxonomy struct{ skills []entry }

type entry struct {
	Name      string   `json:"name"`
	Aliases   []string `json:"aliases"`
	ExactCase bool     `json:"exact_case"`
	Reject    []string `json:"reject"`
}

// Load reads a taxonomy file.
func Load(path string) (*Taxonomy, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return Parse(f)
}

// Parse reads a taxonomy from r.
func Parse(r io.Reader) (*Taxonomy, error) {
	var doc struct {
		Skills []entry `json:"skills"`
	}
	if err := json.NewDecoder(r).Decode(&doc); err != nil {
		return nil, err
	}
	return &Taxonomy{skills: doc.Skills}, nil
}

// Extract returns the canonical skills named in lines, sorted, each once.
// A nil Taxonomy extracts nothing.
func (t *Taxonomy) Extract(lines []string) []string {
	out := []string{}
	if t == nil {
		return out
	}
	seen := map[string]bool{}
	for _, line := range lines {
		lower := strings.ToLower(line)
		for _, s := range t.skills {
			if seen[s.Name] {
				continue
			}
			for _, a := range s.Aliases {
				if s.matches(line, lower, a) {
					seen[s.Name] = true
					out = append(out, s.Name)
					break
				}
			}
		}
	}
	sort.Strings(out)
	return out
}

func (s entry) matches(line, lower, a string) bool {
	hay, needle := line, a
	if !s.ExactCase {
		hay, needle = lower, strings.ToLower(a)
	}
	rejects := s.rejectSpans(lower)
	for from := 0; from < len(hay); {
		i := strings.Index(hay[from:], needle)
		if i < 0 {
			return false
		}
		start, end := from+i, from+i+len(needle)
		from = start + 1
		if !boundaryBefore(hay, start) || !boundaryAfter(hay, end) {
			continue
		}
		covered := false
		for _, r := range rejects {
			if r[0] <= start && end <= r[1] {
				covered = true
				break
			}
		}
		if !covered {
			return true
		}
	}
	return false
}

func (s entry) rejectSpans(lower string) [][2]int {
	var spans [][2]int
	for _, r := range s.Reject {
		rl := strings.ToLower(r)
		for from := 0; ; {
			i := strings.Index(lower[from:], rl)
			if i < 0 {
				break
			}
			spans = append(spans, [2]int{from + i, from + i + len(rl)})
			from += i + 1
		}
	}
	return spans
}

func boundaryBefore(s string, i int) bool {
	if i == 0 {
		return true
	}
	r, _ := utf8.DecodeLastRuneInString(s[:i])
	return !(unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '.' && i >= 2 && isWordByte(s[i-2]))
}

func boundaryAfter(s string, i int) bool {
	if i >= len(s) {
		return true
	}
	r, _ := utf8.DecodeRuneInString(s[i:])
	if r == '.' {
		return i+1 >= len(s) || !isWordByte(s[i+1])
	}
	return !(unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '+' || r == '#' || r == '-' && i+1 < len(s) && isWordByte(s[i+1]))
}

func isWordByte(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9'
}
