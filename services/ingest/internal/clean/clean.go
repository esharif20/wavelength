package clean

import (
	"strings"

	"github.com/esharif20/wavelength/libs/go/headings"
	"github.com/esharif20/wavelength/services/ingest/internal/jobs"
)

// Result is a cleaned job ad.
type Result struct {
	Text             string // title + responsibilities + requirements, at most jobs.MaxText runes
	Requirements     []string
	Responsibilities []string
	Flags            []string
	Visible          string // all visible non-hidden text, for the visa and remote regexes
	// Lines is every visible body line with the heading it sits under, in
	// ad order, so the requirement tagger can tell a must-have from a
	// nice-to-have and still read visa lines in the company blurb.
	Lines []Line
}

// Line is one visible body line of an ad and the heading above it ("" when
// none).
type Line struct {
	Heading string
	Text    string
}

// Clean extracts requirements and responsibilities from a job ad, using the
// source's pre-split sections when it has them, drops boilerplate and runs
// the posting guard. Hidden HTML never reaches the output; instruction lines
// are stripped and flagged.
func Clean(title, markup string, pre []jobs.Section) Result {
	var r Result
	flag := func(f string) {
		for _, x := range r.Flags {
			if x == f {
				return
			}
		}
		r.Flags = append(r.Flags, f)
	}
	markup, inv, tagText := stripInvisible(markup)
	for _, f := range inv {
		flag(f)
	}
	if tagText != "" && IsInstruction(tagText) {
		flag(FlagHiddenInstr)
	}
	// keep runs the guard on one line and reports whether it may be used.
	keep := func(line string) bool {
		if IsInstruction(line) {
			flag(FlagInstruction)
			return false
		}
		if mixedScript(line) {
			flag(FlagMixedScript)
		}
		return true
	}

	var visible []string
	var other []string
	cls := headings.Other
	head := ""
	sawHeading := false
	for _, b := range Blocks(markup) {
		if b.Hidden {
			flag(FlagHiddenText)
			if IsInstruction(b.Text) {
				flag(FlagHiddenInstr)
			}
			continue
		}
		if !keep(b.Text) {
			continue
		}
		visible = append(visible, b.Text)
		if b.Kind == Heading && !b.Boiler {
			cls = headings.Classify(b.Text)
			head = b.Text
			sawHeading = true
			continue
		}
		if b.Kind != Heading {
			h := head
			if b.Boiler {
				h = ""
			}
			r.Lines = append(r.Lines, Line{Heading: h, Text: b.Text})
		}
		if b.Boiler {
			continue
		}
		if headings.Boilerplate(b.Text) {
			continue
		}
		switch cls {
		case headings.Resp:
			r.Responsibilities = append(r.Responsibilities, b.Text)
		case headings.Req:
			r.Requirements = append(r.Requirements, b.Text)
		case headings.Other:
			other = append(other, b.Text)
		}
	}
	// Pre-split sections (Lever lists) are the source's own structure and
	// beat the heading guess from the description HTML.
	if len(pre) > 0 {
		var resp, req []string
		for _, s := range pre {
			var items []string
			for _, it := range s.Items {
				it, _, _ = stripInvisible(it)
				if it == "" || !keep(it) {
					continue
				}
				r.Lines = append(r.Lines, Line{Heading: s.Heading, Text: it})
				if !headings.Boilerplate(it) {
					items = append(items, it)
				}
			}
			switch headings.Classify(s.Heading) {
			case headings.Req:
				req = append(req, items...)
			case headings.Resp, headings.Other:
				resp = append(resp, items...)
			}
		}
		if len(resp) > 0 {
			r.Responsibilities = resp
		}
		if len(req) > 0 {
			r.Requirements = req
		}
	}
	r.Visible = strings.Join(visible, "\n")

	lines := []string{title}
	lines = append(lines, r.Responsibilities...)
	lines = append(lines, r.Requirements...)
	if len(r.Responsibilities)+len(r.Requirements) == 0 {
		// No usable headings (HN comments, free-form Ashby ads): fall back to
		// the non-boilerplate body so the embed still carries the role.
		_ = sawHeading
		lines = append(lines, other...)
	}
	r.Text = truncate(strings.Join(lines, "\n"), jobs.MaxText)
	if r.Requirements == nil {
		r.Requirements = []string{}
	}
	if r.Responsibilities == nil {
		r.Responsibilities = []string{}
	}
	return r
}

func truncate(s string, n int) string {
	rs := []rune(s)
	if len(rs) <= n {
		return s
	}
	cut := string(rs[:n])
	// Cut at the last line break so no requirement is half-embedded.
	if i := strings.LastIndexByte(cut, '\n'); i > n/2 {
		return cut[:i]
	}
	return cut
}
