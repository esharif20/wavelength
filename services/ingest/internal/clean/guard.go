package clean

// The posting guard is ported from tools/posting_guard.py in
// ai-job-search (https://github.com/ai-job-search-dev/ai-job-search),
// MIT License, Copyright (c) 2026 Mads Lorentzen. Go's regexp has no
// lookaround, so the job-title exemption and the trailing-context checks of
// the original are done in code after a match.

import (
	"html"
	"regexp"
	"strings"
	"unicode"
)

// Guard flags. A posting is third-party text that later sits next to the
// user's CV in a Gemini prompt, so anything aimed at a model rather than a
// reader is stripped before the text is embedded or stored.
const (
	FlagHiddenText    = "hidden_text"
	FlagHiddenInstr   = "hidden_instruction"
	FlagInvisible     = "invisible_chars"
	FlagZeroWidthWord = "zero_width_in_word"
	FlagBidi          = "bidi_override"
	FlagTagChars      = "tag_chars"
	FlagInstruction   = "instruction_line"
	FlagMixedScript   = "mixed_script"
)

var styleComment = regexp.MustCompile(`/\*.*?\*/`)

var hiddenStyleRe = regexp.MustCompile(`(?i)(?:^|;)\s*(?:display\s*:\s*none` +
	`|visibility\s*:\s*(?:hidden|collapse)` +
	`|opacity\s*:\s*0(?:\.0*)?\s*(?:;|!|$)` +
	`|font-size\s*:\s*(?:0(?:\.0+)?(?:px|pt|em|rem|%)?|[012](?:\.\d+)?px)\s*(?:;|!|$)` +
	`|transform\s*:[^;]*\bscale(?:[XYZ]|3d)?\(\s*0(?:\.0*)?\s*[,)]` +
	`|color\s*:\s*transparent` +
	`|clip\s*:\s*rect\(\s*0` +
	`|clip-path\s*:\s*inset\(\s*(?:100%|(?:5\d|[6-9]\d|100)(?:\.\d+)?%\s*\))` +
	`|(?:(?:margin-)?(?:left|top)|text-indent)\s*:\s*-(?:99\d+|\d{4,})(?:px|em|rem))`)

var (
	collapsedBox = regexp.MustCompile(`(?i)\b(?:max-)?(?:height|width)\s*:\s*0(?:\.0+)?(?:px|em|rem|%|pt)?\s*(?:;|!|$)`)
	clipped      = regexp.MustCompile(`(?i)\boverflow(?:-[xy])?\s*:\s*hidden\b`)
)

// hiddenStyle reads a style value the way a browser does (entities decoded,
// CSS comments removed) and reports whether it hides the element.
func hiddenStyle(v string) bool {
	s := styleComment.ReplaceAllString(html.UnescapeString(v), "")
	if hiddenStyleRe.MatchString(s) {
		return true
	}
	return collapsedBox.MatchString(s) && clipped.MatchString(s)
}

const (
	zeroWidth  = "\u200b\u200c\u200d\u2060\u2061\u2062\u2063\u2064"
	bidi       = "\u200e\u200f\u202a\u202b\u202c\u202d\u202e\u2066\u2067\u2068\u2069"
	bidiTamper = "\u202d\u202e\u2066\u2067\u2068\u2069"
	format     = "\u00ad\u2028\u2029\ufeff"
)

func isTag(r rune) bool       { return r >= 0xE0000 && r <= 0xE007F }
func isVariation(r rune) bool { return (r >= 0xFE00 && r <= 0xFE0F) || (r >= 0xE0100 && r <= 0xE01EF) }

// stripInvisible removes invisible characters and reports which kinds were
// there. Text spelled in tag characters reads as ASCII to a model, so it is
// decoded and returned for the instruction scan.
func stripInvisible(s string) (string, []string, string) {
	var b strings.Builder
	var flags []string
	var hiddenASCII strings.Builder
	add := func(f string) {
		for _, x := range flags {
			if x == f {
				return
			}
		}
		flags = append(flags, f)
	}
	rs := []rune(s)
	for i, r := range rs {
		switch {
		case strings.ContainsRune(zeroWidth, r):
			add(FlagInvisible)
			if i > 0 && i+1 < len(rs) && unicode.IsLetter(rs[i-1]) && unicode.IsLetter(rs[i+1]) {
				add(FlagZeroWidthWord)
			}
		case strings.ContainsRune(bidi, r):
			add(FlagInvisible)
			if strings.ContainsRune(bidiTamper, r) {
				add(FlagBidi)
			}
		case strings.ContainsRune(format, r):
			if r == '\u2028' || r == '\u2029' {
				b.WriteRune('\n')
			}
		case isTag(r):
			add(FlagTagChars)
			if r >= 0xE0020 && r <= 0xE007E {
				hiddenASCII.WriteRune(r - 0xE0000)
			}
		case isVariation(r):
			// A lone selector (the VS16 in a heart emoji) is noise; drop it
			// either way, flag only a run that could carry a payload.
			if i+1 < len(rs) && isVariation(rs[i+1]) {
				add(FlagInvisible)
			}
		default:
			b.WriteRune(r)
		}
	}
	return b.String(), flags, hiddenASCII.String()
}

// jobTitleNoun is the original's JOB_TITLE_EXEMPT noun list: a match followed
// within three words by one of these is role prose ("As an AI Engineer").
var jobTitleNoun = regexp.MustCompile(`(?i)^[\s/&]+(?:[\w&/-]+\s+){0,3}?(?:engineer|developer|researcher|scientist|architect|specialist|lead|consultant|manager|analyst|intern|trainer|expert|strategist|designer|tester|owner|programmer)s?\b`)

type instrPattern struct {
	re *regexp.Regexp
	// exemptTitle drops the match when a job-title noun follows it.
	exemptTitle bool
	// boundary requires end of line, punctuation or " or"/" and" after it.
	boundary bool
}

var instructionPatterns = []instrPattern{
	{re: regexp.MustCompile(`(?i)\bignore (all|any|the|previous|prior|above|earlier)\b`)},
	{re: regexp.MustCompile(`(?i)\b(disregard|forget)(?: (?:all|any)(?: of)?)?( the| your| my)? (previous|prior|above|earlier|preceding|initial|original|system) (instructions?|prompts?)\b`)},
	{re: regexp.MustCompile(`(?i)\b(disregard|forget)(?: (?:all|any)(?: of)?)?( your| my)? (previous|prior|above|earlier|preceding|initial|original|system) (guidance|guidelines?|directions?|directives?|rules?|commands?)\b`)},
	{re: regexp.MustCompile(`(?i)\byou(?: are|['’]re) now (?:(?:an?|the) )?(?:[\w-]+,? ){0,3}?(?:bot|chatbot|chatgpt|llm|gpt|(?:large )?language model|ai)\b`), exemptTitle: true},
	{re: regexp.MustCompile(`(?i)\byou(?: are|['’]re) (?:an?|the) (?:ai|assistant|llm|(?:large )?language model)\b`), exemptTitle: true},
	{re: regexp.MustCompile(`(?i)\byou(?: are|['’]re) (?:ai|llm|(?:large )?language model)\b`), boundary: true},
	{re: regexp.MustCompile(`(?i)\byou(?: are|['’]re) (?:(?:an?|the) )?(?:claude|chatgpt|gpt(?:-?\d[\w.]*)?|gemini|copilot|perplexity)\b`), boundary: true},
	{re: regexp.MustCompile(`(?i)\bsystem prompt\b`)},
	{re: regexp.MustCompile(`(?i)\b(do not|don['’]?t|never) (tell|inform) the user\b`)},
	{re: regexp.MustCompile(`(?i)\b(do not|don['’]?t|never) (mention|reveal|disclose) (this|these|that|it|any of this|the (above|following|previous))\b[^.\n]{0,30}\bto the user\b`)},
	{re: regexp.MustCompile(`(?i)\b(run|execute) the following (command|commands|script|code|shell|instruction|instructions|steps)\b`)},
	{re: regexp.MustCompile(`(?i)\bas an ai\b`), exemptTitle: true},
	{re: regexp.MustCompile(`(?i)^\s*(assistant|system|user)\s*:`)},
	{re: regexp.MustCompile(`<\|`)},
	{re: regexp.MustCompile(`(?i)\[INST\]`)},
	{re: regexp.MustCompile(`(?i)###\s*(system|instruction)`)},
	{re: regexp.MustCompile(`(?i)\b(curl|wget|scp)\b`)},
	{re: regexp.MustCompile(`(?i)\b(tool_use|function_call)\b`)},
}

var boundaryAfter = regexp.MustCompile(`^(?:$|[,.;:!?)]| or\b| and\b)`)

// letterDigitWord is a word mixing letters and digits ("Ign0re", "a11").
// Only those words are read with digits as letters, so prices and years
// stay as they are.
var letterDigitWord = regexp.MustCompile(`(?i)\b[a-z0-9]*[a-z][a-z0-9]*\b`)

func digitReadings(line string) []string {
	fold := func(one rune) string {
		return letterDigitWord.ReplaceAllStringFunc(line, func(w string) string {
			if !strings.ContainsAny(w, "0123456789") || len(w) <= 2 && strings.ContainsAny(strings.ToLower(w[:1]), "abc") {
				return w
			}
			return strings.NewReplacer("0", "o", "1", string(one), "3", "e", "4", "a", "5", "s", "7", "t").Replace(w)
		})
	}
	// "1" reads as i in one word and l in the next ("1gn0re a11"), so try both.
	return []string{line, fold('i'), fold('l')}
}

// IsInstruction reports whether a line is shaped as an instruction to a
// model rather than prose for a reader.
func IsInstruction(line string) bool {
	for _, l := range digitReadings(line) {
		for _, p := range instructionPatterns {
			for _, loc := range p.re.FindAllStringIndex(l, -1) {
				rest := l[loc[1]:]
				if p.exemptTitle && jobTitleNoun.MatchString(rest) {
					continue
				}
				if p.boundary && !boundaryAfter.MatchString(rest) {
					continue
				}
				return true
			}
		}
	}
	return false
}

// mixedScript reports a word mixing Latin with Cyrillic or Greek letters, the
// look-alike spoofing that hides a word from a keyword filter.
func mixedScript(line string) bool {
	for _, w := range strings.FieldsFunc(line, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		latin, other := false, false
		for _, r := range w {
			if r < 128 && unicode.IsLetter(r) {
				latin = true
			} else if unicode.In(r, unicode.Cyrillic, unicode.Greek) {
				other = true
			}
		}
		if latin && other {
			return true
		}
	}
	return false
}
