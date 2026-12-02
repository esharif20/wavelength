// Package skills extracts canonical skill names from job-ad lines with the
// curated taxonomy in radars/skills/tech.json. It is deterministic: the
// market panel counts skills across companies, so the same ad must always
// give the same skills.
package skills

import (
	"encoding/json"
	"io"
	"os"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

type entry struct {
	Name      string   `json:"name"`
	Aliases   []string `json:"aliases"`
	ExactCase bool     `json:"exact_case"`
	Reject    []string `json:"reject"`
}

// Taxonomy is a loaded skills file.
type Taxonomy struct {
	skills []entry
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

// matches finds alias a in line at a word boundary, ignoring occurrences
// covered by one of the skill's reject phrases ("Go-to-market" for Go).
func (s entry) matches(line, lower, a string) bool {
	hay, needle := line, a
	if !s.ExactCase {
		hay, needle = lower, strings.ToLower(a)
	}
	rejects := s.rejectSpans(line, lower)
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

func (s entry) rejectSpans(line, lower string) [][2]int {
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

// A skill name ends where a word ends; '+', '#' and '.' count as part of the
// word after a match so "C" does not match inside "C++" or "C#", and
// "Node.js" is not read as "Node".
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
		// A full stop ends a sentence; ".js" or ".NET" continues the name.
		return i+1 >= len(s) || !isWordByte(s[i+1])
	}
	return !(unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '+' || r == '#' || r == '-' && i+1 < len(s) && isWordByte(s[i+1]))
}

func isWordByte(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9'
}
