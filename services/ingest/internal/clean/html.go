// Package clean turns job-ad HTML into the embed text: blocks by heading,
// requirements and responsibilities kept, boilerplate dropped, and hostile
// content stripped by the posting guard.
package clean

import (
	"html"
	"io"
	"strings"

	xhtml "golang.org/x/net/html"
)

// Block kinds.
const (
	Heading = "h"
	Para    = "p"
	Item    = "li"
)

// Block is one heading, paragraph or list item in document order. Hidden is
// set when an ancestor hides it with inline CSS or the hidden attribute;
// Boiler when an ancestor is a Greenhouse content-intro or
// content-conclusion div (company blurb and EEO text on every board).
type Block struct {
	Kind   string
	Text   string
	Hidden bool
	Boiler bool
}

var blockTags = map[string]string{
	"h1": Heading, "h2": Heading, "h3": Heading, "h4": Heading, "h5": Heading, "h6": Heading,
	"p": Para, "div": Para, "li": Item, "br": "", "tr": Para, "section": Para, "ul": "", "ol": "",
}

// Blocks parses HTML into blocks. A short paragraph that is entirely bold is
// treated as a heading, because many boards style headings as <p><strong>.
// Script, style and noscript content never appears.
func Blocks(s string) []Block {
	z := xhtml.NewTokenizer(strings.NewReader(s))
	var out []Block
	var cur strings.Builder
	curKind := Para
	strongOnly := true
	type open struct{ hidden, boiler bool }
	var stack []open
	flags := func() (h, b bool) {
		for _, o := range stack {
			h = h || o.hidden
			b = b || o.boiler
		}
		return
	}
	skip := 0
	flush := func() {
		t := normSpace(cur.String())
		cur.Reset()
		if t == "" {
			strongOnly = true
			return
		}
		k := curKind
		if k == Para && strongOnly && len(t) <= 80 {
			k = Heading
		}
		h, b := flags()
		out = append(out, Block{Kind: k, Text: t, Hidden: h, Boiler: b})
		curKind = Para
		strongOnly = true
	}
	inStrong := 0
	for {
		tt := z.Next()
		switch tt {
		case xhtml.ErrorToken:
			if z.Err() == io.EOF {
				flush()
				return out
			}
			flush()
			return out
		case xhtml.StartTagToken, xhtml.SelfClosingTagToken:
			name, hasAttr := z.TagName()
			tag := string(name)
			if tag == "script" || tag == "style" || tag == "noscript" || tag == "template" {
				if tt == xhtml.StartTagToken {
					skip++
				}
				continue
			}
			if tag == "strong" || tag == "b" {
				inStrong++
			}
			if k, ok := blockTags[tag]; ok {
				flush()
				if k != "" {
					curKind = k
				}
			}
			if tt == xhtml.StartTagToken && !voidTag(tag) {
				var o open
				for hasAttr {
					var k, v []byte
					k, v, hasAttr = z.TagAttr()
					if isHiding(string(k), string(v)) {
						o.hidden = true
					}
					if string(k) == "class" && (strings.Contains(string(v), "content-intro") || strings.Contains(string(v), "content-conclusion")) {
						o.boiler = true
					}
				}
				stack = append(stack, o)
			}
		case xhtml.EndTagToken:
			name, _ := z.TagName()
			tag := string(name)
			if tag == "script" || tag == "style" || tag == "noscript" || tag == "template" {
				if skip > 0 {
					skip--
				}
				continue
			}
			if tag == "strong" || tag == "b" {
				inStrong--
			}
			if _, ok := blockTags[tag]; ok {
				flush()
			}
			if len(stack) > 0 && !voidTag(tag) {
				stack = stack[:len(stack)-1]
			}
		case xhtml.TextToken:
			if skip > 0 {
				continue
			}
			t := string(z.Text())
			if strings.TrimSpace(t) != "" && inStrong == 0 {
				strongOnly = false
			}
			cur.WriteString(t)
		}
	}
}

func voidTag(t string) bool {
	switch t {
	case "br", "img", "hr", "input", "meta", "link", "wbr", "col", "area", "base", "embed", "source", "track":
		return true
	}
	return false
}

// isHiding reports inline CSS or attributes that hide text from a reader but
// not from a model reading the HTML.
func isHiding(k, v string) bool {
	switch strings.ToLower(k) {
	case "hidden":
		return true
	case "aria-hidden":
		return strings.EqualFold(v, "true")
	case "style":
		return hiddenStyle(v)
	}
	return false
}

// Title is a posting title as one line: entities decoded, runs of
// whitespace (feeds such as Workable indent titles over several lines)
// collapsed to one space.
func Title(s string) string { return normSpace(s) }

func normSpace(s string) string {
	return strings.Join(strings.Fields(strings.ReplaceAll(html.UnescapeString(s), " ", " ")), " ")
}

// ListItems returns the visible text of each <li> in s.
func ListItems(s string) []string {
	var out []string
	for _, b := range Blocks(s) {
		if b.Kind == Item && !b.Hidden {
			out = append(out, b.Text)
		}
	}
	return out
}

// Text is the visible text of s, one block per line.
func Text(s string) string {
	var lines []string
	for _, b := range Blocks(s) {
		if !b.Hidden {
			lines = append(lines, b.Text)
		}
	}
	return strings.Join(lines, "\n")
}
