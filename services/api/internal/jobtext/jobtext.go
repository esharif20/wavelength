// Package jobtext splits a job ad the owner pasted (QA C2) into requirements
// and responsibilities with the heading lexicon ingest uses (libs/go
// headings), so a pasted job feeds Market and Fit as an ingested one does.
// Pasted text is plain lines, not HTML, so this file only finds headings and
// bullets; skills come from libs/go skills.
package jobtext

import (
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/esharif20/wavelength/libs/go/headings"
)

var bullet = regexp.MustCompile(`^\s*(?:[-*•·–—▪◦‣]|\d{1,2}[.)])\s+`)

// Bounds on what a paste can put into an Event.
const (
	maxItems    = 40
	maxItemRune = 500
	maxHeading  = 80
)

// heading reports whether a non-bullet line opens a section: a short line
// ending in ':' or one the lexicon names ("Requirements", "About us").
func heading(line string) (int, bool) {
	if utf8.RuneCountInString(line) > maxHeading || strings.HasSuffix(line, ".") {
		return 0, false
	}
	c := headings.Classify(strings.TrimSuffix(line, ":"))
	return c, strings.HasSuffix(line, ":") || c != headings.Other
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
	cls := headings.Other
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
		if item == "" || headings.Boilerplate(item) {
			continue
		}
		switch {
		case cls == headings.Req && len(reqs) < maxItems:
			reqs = append(reqs, clip(item))
		case cls == headings.Resp && len(resps) < maxItems:
			resps = append(resps, clip(item))
		}
	}
	return reqs, resps
}
