// Package emailingest turns LinkedIn job alert emails, forwarded by the
// owner's Gmail Apps Script (tools/gmail-linkedin), into job Events (JR-34).
//
// The email is untrusted HTML. It is parsed in memory and never stored, no
// link in it is fetched or followed, and only job ids, titles, companies and
// locations come out of it.
package emailingest

import (
	"errors"
	"io"
	"net/mail"
	"net/url"
	"regexp"
	"strings"
	"unicode"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// MaxBody caps the email HTML. LinkedIn alerts are around 100 KB.
const MaxBody = 1 << 20

// MaxJobs caps the jobs taken from one email; an alert lists at most ~10.
const MaxJobs = 50

// MaxAttempts caps the job ids tried as cards. MaxJobs counts only cards
// that parse, so without this every distinct id in a hostile 1 MB email
// would be tried (14k ids cost 10 s of CPU in review).
const MaxAttempts = 200

// senders are the only addresses whose mail is read, matching the script's
// Gmail search.
var senders = map[string]bool{
	"jobalerts-noreply@linkedin.com": true,
	"jobs-noreply@linkedin.com":      true,
}

// Rejection is a refused email; Code goes back to the script as a 422.
type Rejection struct{ Code, Message string }

func (r *Rejection) Error() string { return r.Code + ": " + r.Message }

var (
	ErrSender = &Rejection{"sender_rejected", "only LinkedIn job alert senders are accepted"}
	ErrFormat = &Rejection{"format_unrecognised", "no LinkedIn job cards found"}
	ErrSize   = &Rejection{"too_large", "email over 1 MB"}
)

// SenderOK reports whether a From header is one of the LinkedIn alert senders.
func SenderOK(from string) bool {
	a, err := mail.ParseAddress(from)
	if err != nil {
		return false
	}
	return senders[strings.ToLower(a.Address)]
}

// Job is one card of an alert email.
type Job struct {
	Title    string
	Company  string
	Location string
	JobID    string // LinkedIn's numeric job id
}

// URL is the canonical job page; tracking parameters from the email are dropped.
func (j Job) URL() string { return "https://www.linkedin.com/jobs/view/" + j.JobID }

var jobPath = regexp.MustCompile(`^/(?:comm/)?jobs/view/(\d{6,15})/?$`)

// jobID returns the LinkedIn job id an href points at, or "" when it is not
// a linkedin.com job page (logos, settings, unsubscribe and so on).
func jobID(href string) string {
	u, err := url.Parse(strings.TrimSpace(href))
	if err != nil || u.Scheme != "https" {
		return ""
	}
	h := strings.ToLower(u.Hostname())
	if h != "linkedin.com" && !strings.HasSuffix(h, ".linkedin.com") {
		return ""
	}
	if m := jobPath.FindStringSubmatch(u.Path); m != nil {
		return m[1]
	}
	return ""
}

// noise is card text that is neither company nor location.
var noise = regexp.MustCompile(`(?i)^(easy apply|apply|apply now|view job|see job|promoted|new|actively recruiting|actively hiring|be an early applicant|early applicant|top applicant|reposted|viewed|saved|\d+\s+(connections?|school alumni|school alum|company alumni|company alum|applicants?|benefits?)\b.*|.*\bago|.*\b(alumni|connections?) work(s)? here.*|.*[£$€]\s?\d.*|.*/\s?(yr|year|hr|hour|month|mo)\b.*|.*\bresponds?\b.*|.*\bverified\b.*)$`)

// Parse reads the job cards from a LinkedIn alert email's HTML. It never
// follows links or loads images; html.Parse builds a tree and nothing more.
func Parse(r io.Reader) ([]Job, error) {
	doc, err := html.Parse(io.LimitReader(r, MaxBody+1))
	if err != nil {
		return nil, ErrFormat
	}
	// Each job id's anchors, in document order.
	var ids []string
	anchors := map[string][]*html.Node{}
	walk(doc, func(n *html.Node) {
		if n.Type != html.ElementNode || n.DataAtom != atom.A {
			return
		}
		for _, a := range n.Attr {
			if a.Key == "href" {
				if id := jobID(a.Val); id != "" {
					if anchors[id] == nil {
						ids = append(ids, id)
					}
					anchors[id] = append(anchors[id], n)
				}
			}
		}
	})
	if len(ids) > MaxAttempts {
		ids = ids[:MaxAttempts]
	}
	idOf := map[*html.Node]string{}
	for id, as := range anchors {
		for _, a := range as {
			idOf[a] = id
		}
	}
	only := subtreeIDs(doc, idOf)
	var out []Job
	for _, id := range ids {
		if len(out) == MaxJobs {
			break
		}
		if j, ok := card(id, anchors[id], only); ok {
			out = append(out, j)
		}
	}
	if len(out) == 0 {
		return nil, ErrFormat
	}
	return out, nil
}

// card reads one job: the title is the first anchor text for the id, and
// company and location are the next text blocks after it inside the card
// (the largest element holding this job's links and no other job's).
func card(id string, as []*html.Node, only map[*html.Node]string) (Job, bool) {
	j := Job{JobID: id}
	var titleAnchor *html.Node
	for _, a := range as {
		if t := clean(text(a)); t != "" && !noise.MatchString(t) {
			j.Title, titleAnchor = t, a
			break
		}
	}
	if titleAnchor == nil {
		return j, false
	}
	root := titleAnchor
	for p := root.Parent; p != nil && p.Type == html.ElementNode && only[p] == id; p = p.Parent {
		root = p
	}
	// Text blocks of the card after the title anchor.
	var rest []string
	after := false
	for _, b := range blocks(root, titleAnchor) {
		if b.anchor {
			after = true
			continue
		}
		if after && b.text != "" && b.text != j.Title && !noise.MatchString(b.text) {
			rest = append(rest, b.text)
		}
	}
	if len(rest) == 0 {
		return j, false
	}
	if c, l, ok := splitDot(rest[0]); ok {
		j.Company, j.Location = c, l
	} else {
		j.Company = rest[0]
		if len(rest) > 1 {
			j.Location = rest[1]
		}
	}
	return j, j.Company != ""
}

// splitDot splits "Company · Location", the one-line card layout.
func splitDot(s string) (string, string, bool) {
	for _, sep := range []string{" · ", " • ", " | "} {
		if c, l, ok := strings.Cut(s, sep); ok {
			return clean(c), clean(l), true
		}
	}
	return "", "", false
}

// manyIDs marks a subtree holding more than one job id.
const manyIDs = "\x00many"

// subtreeIDs maps each node to the one job id its subtree links to, "" for
// none or manyIDs for several, in one pass over the tree: card climbs from
// a title while the parent holds only its own id, and asking per climb step
// made Parse quadratic.
func subtreeIDs(doc *html.Node, idOf map[*html.Node]string) map[*html.Node]string {
	out := map[*html.Node]string{}
	var visit func(*html.Node) string
	visit = func(n *html.Node) string {
		id := idOf[n]
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			switch k := visit(c); {
			case k == "" || k == id:
			case id == "":
				id = k
			default:
				id = manyIDs
			}
		}
		if id != "" {
			out[n] = id
		}
		return id
	}
	visit(doc)
	return out
}

type block struct {
	text   string
	anchor bool // the title anchor itself, which marks where the card's details start
}

var blockTags = map[atom.Atom]bool{
	atom.P: true, atom.Div: true, atom.Td: true, atom.Th: true, atom.Tr: true, atom.Table: true,
	atom.Br: true, atom.Li: true, atom.Ul: true, atom.H1: true, atom.H2: true, atom.H3: true,
	atom.H4: true, atom.H5: true, atom.H6: true, atom.Section: true, atom.Article: true,
}

// blocks flattens n into its block-level text, with the title anchor as its
// own marker block. Inline text inside one block joins with spaces, so a
// card line "Acme <span>·</span> London" reads as one block.
func blocks(n, title *html.Node) []block {
	var out []block
	var cur strings.Builder
	flush := func() {
		if t := clean(cur.String()); t != "" {
			out = append(out, block{text: t})
		}
		cur.Reset()
	}
	var visit func(*html.Node)
	visit = func(c *html.Node) {
		switch {
		case c == title:
			flush()
			out = append(out, block{anchor: true})
			return
		case c.Type == html.TextNode:
			cur.WriteString(c.Data)
			cur.WriteByte(' ')
			return
		case c.Type == html.ElementNode && (c.DataAtom == atom.Script || c.DataAtom == atom.Style || c.DataAtom == atom.Head || c.DataAtom == atom.Title):
			return
		}
		isBlock := c.Type == html.ElementNode && blockTags[c.DataAtom]
		if isBlock {
			flush()
		}
		for k := c.FirstChild; k != nil; k = k.NextSibling {
			visit(k)
		}
		if isBlock {
			flush()
		}
	}
	visit(n)
	flush()
	return out
}

func text(n *html.Node) string {
	var b strings.Builder
	walk(n, func(c *html.Node) {
		if c.Type == html.TextNode {
			b.WriteString(c.Data)
			b.WriteByte(' ')
		}
	})
	return b.String()
}

func walk(n *html.Node, f func(*html.Node)) {
	f(n)
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		walk(c, f)
	}
}

// clean drops control and invisible format characters, collapses
// whitespace and caps at 200 runes: these strings reach Firestore, the UI,
// push and the ICS feed. Format characters (Cf) include bidi overrides and
// isolates (U+202A-202E, U+2066-2069), which could make a title display
// reversed, plus zero-width ones, U+00AD and U+FEFF, which would also stop
// a title matching the same job from a board.
func clean(s string) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case r == '\u034f' || unicode.Is(unicode.Cf, r):
			return -1
		case unicode.IsSpace(r):
			return ' '
		case unicode.IsControl(r):
			return -1
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > 200 {
		s = string(r[:200])
	}
	return s
}

// IsRejection reports whether err is a refused email (a 422), as opposed to
// a server fault.
func IsRejection(err error) (*Rejection, bool) {
	var r *Rejection
	ok := errors.As(err, &r)
	return r, ok
}
