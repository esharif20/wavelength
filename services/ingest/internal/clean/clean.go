package clean

import (
	"regexp"
	"strings"

	"github.com/esharif20/wavelength/services/ingest/internal/jobs"
)

// Section classes.
const (
	secOther = iota
	secResp
	secReq
	secBoiler
)

// Heading lexicon from .tsf/research/job-sources.md §3.2. Order matters:
// boilerplate is checked first so "About the benefits" is dropped.
var (
	headBoiler = regexp.MustCompile(`(?i)\b(about (us|the company|the team|[A-Z]\w+$)|who we are|our (mission|story|values|culture)|benefits|perks|what we offer|why join|life at|compensation|salary|equal opportunit|diversity|inclusion|we are an equal|reasonable adjustment|accommodation|privacy|ai disclaimer|good stuff|sustainability|how to apply|interview process|our process|recruitment process|location)\b`)
	headResp   = regexp.MustCompile(`(?i)(what you['’]?ll (do|be doing|work on)|the role|about the role|role overview|responsibilit|your day|day[- ]to[- ]day|what you will do|in this role|your impact|you will|the job|the opportunity|key duties|duties|what the job involves|the work)`)
	headReq    = regexp.MustCompile(`(?i)(who you are|what we['’]?re looking for|looking for|requirements|required|qualifications|skills|you have|you['’]ll have|you will have|about you|experience|must[- ]have|nice to have|bonus|preferred|what we value|what we require|you might be|ideal candidate|you bring|what you bring|what excites us|what we (want|need)|you should have|we['’]d love|we['’]re after)`)
)

// Line-level boilerplate that appears outside any heading.
var lineBoiler = regexp.MustCompile(`(?i)(equal opportunit|base salary|salary ranges? (is|are)|pay range|equal employment|without regard to (race|age|gender)|reasonable adjustment|privacy (notice|policy)|protected characteristic|we are committed to (diversity|creating an inclusive)|e-verify|applicants? (with disabilities|requiring)|recruitment agenc|do not accept unsolicited)`)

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

// Result is a cleaned job ad.
type Result struct {
	Text             string // title + responsibilities + requirements, at most jobs.MaxText runes
	Requirements     []string
	Responsibilities []string
	Flags            []string
	Visible          string // all visible non-hidden text, for the visa and remote regexes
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
	cls := secOther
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
		if b.Boiler {
			continue
		}
		if b.Kind == Heading {
			cls = classify(b.Text)
			sawHeading = true
			continue
		}
		if lineBoiler.MatchString(b.Text) {
			continue
		}
		switch cls {
		case secResp:
			r.Responsibilities = append(r.Responsibilities, b.Text)
		case secReq:
			r.Requirements = append(r.Requirements, b.Text)
		case secOther:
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
				if keep(it) && !lineBoiler.MatchString(it) {
					items = append(items, it)
				}
			}
			switch classify(s.Heading) {
			case secReq:
				req = append(req, items...)
			case secResp, secOther:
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
