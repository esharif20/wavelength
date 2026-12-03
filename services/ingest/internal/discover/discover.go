// Package discover learns coverage from the baselines (JR-39): for a company
// LinkedIn showed the owner and Wavelength missed, or one the owner captured
// by hand, it probes the public ATS APIs for a board under a name-derived
// slug, and follows a board whose identity checks out so the next sweep
// polls it.
package discover

import (
	"context"
	"encoding/json"
	"errors"
	"html"
	"io"
	"regexp"
	"strings"
	"unicode"

	"github.com/esharif20/wavelength/services/ingest/internal/fetch"
	"github.com/esharif20/wavelength/services/ingest/internal/sources"
)

// Board is a public ATS board found for a company.
type Board struct {
	Type string `json:"type" firestore:"type"`
	Slug string `json:"slug" firestore:"slug"`
}

// maxBody caps a probe response; a board list is read only to check it.
const maxBody = 4 << 20

// suffixes are legal-form words dropped before deriving slugs.
var suffixes = map[string]bool{"ltd": true, "limited": true, "inc": true, "plc": true, "llc": true, "gmbh": true, "corp": true, "co": true}

// words lowercases name, drops punctuation and legal-form suffixes.
func words(name string) []string {
	f := strings.FieldsFunc(strings.ToLower(name), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	for len(f) > 1 && suffixes[f[len(f)-1]] {
		f = f[:len(f)-1]
	}
	return f
}

// Compact is a name as one slug: "Acme Robotics Ltd" -> "acmerobotics".
func Compact(name string) string { return strings.Join(words(name), "") }

// Slugs are the candidate board slugs for a company name, most likely first.
func Slugs(name string) []string {
	w := words(name)
	if len(w) == 0 {
		return nil
	}
	out := []string{strings.Join(w, "")}
	if len(w) > 1 {
		out = append(out, strings.Join(w, "-"))
	}
	return out
}

// Prober asks the public ATS APIs only, through the same Getter the sweep
// uses (per-host spacing, timeout).
type Prober struct{ Get sources.Getter }

// Found is a board whose identity checked out.
type Found struct {
	Board
	// Name is the company's name as the board states it ("Runna" from
	// "Runna Jobs"), so a followed company is named the way it names itself.
	Name string `json:"name"`
	// Roles is how many jobs the probe saw listed (0 when the API that
	// identified the board doesn't list them, as Greenhouse's doesn't).
	Roles int `json:"roles"`
}

// Find returns the first board whose identity matches name (the baselines'
// learner); Probe has the board's own name too.
func (p Prober) Find(ctx context.Context, name string) (Board, bool, error) {
	f, ok, err := p.Probe(ctx, name)
	return f.Board, ok, err
}

// Probe looks for name's public board on Greenhouse, Lever, Ashby and
// Workable, in that order, and checks that the board names the same
// company: Greenhouse and Workable state it in their APIs; Lever and Ashby
// do not, so their hosted board page's title is read instead, and the
// board must list at least one job (an empty board proves nothing). A name
// matches when the board's name is its words plus only generic ones
// ("Palantir" is "Palantir Technologies"; "Runna" is "Runna Jobs"; "Acme"
// is not "Acme Bank").
func (p Prober) Probe(ctx context.Context, name string) (Found, bool, error) {
	want := Compact(name)
	if want == "" {
		return Found{}, false, nil
	}
	for _, slug := range Slugs(name) {
		var gh struct {
			Name string `json:"name"`
		}
		ok, err := p.json(ctx, "https://boards-api.greenhouse.io/v1/boards/"+slug, &gh)
		if err != nil {
			return Found{}, false, err
		}
		if ok && sameCompany(name, gh.Name) {
			return Found{Board: Board{Type: sources.Greenhouse, Slug: slug}, Name: gh.Name}, true, nil
		}
	}
	slug := want
	var lever []struct {
		ID string `json:"id"`
	}
	ok, err := p.json(ctx, "https://api.lever.co/v0/postings/"+slug+"?mode=json", &lever)
	if err != nil {
		return Found{}, false, err
	}
	if ok && len(lever) > 0 && lever[0].ID != "" {
		if n, err := p.title(ctx, "https://jobs.lever.co/"+slug); err != nil {
			return Found{}, false, err
		} else if sameCompany(name, n) {
			n = boardName(n)
			return Found{Board: Board{Type: sources.Lever, Slug: slug}, Name: n, Roles: len(lever)}, true, nil
		}
	}
	var ashby struct {
		Jobs []struct {
			ID string `json:"id"`
		} `json:"jobs"`
	}
	ok, err = p.json(ctx, "https://api.ashbyhq.com/posting-api/job-board/"+slug, &ashby)
	if err != nil {
		return Found{}, false, err
	}
	if ok && len(ashby.Jobs) > 0 && ashby.Jobs[0].ID != "" {
		if n, err := p.title(ctx, "https://jobs.ashbyhq.com/"+slug); err != nil {
			return Found{}, false, err
		} else if sameCompany(name, n) {
			n = boardName(n)
			return Found{Board: Board{Type: sources.Ashby, Slug: slug}, Name: n, Roles: len(ashby.Jobs)}, true, nil
		}
	}
	var wk struct {
		Name string `json:"name"`
		Jobs []struct {
			Shortcode string `json:"shortcode"`
		} `json:"jobs"`
	}
	ok, err = p.json(ctx, "https://apply.workable.com/api/v1/widget/accounts/"+slug, &wk)
	if err != nil {
		return Found{}, false, err
	}
	if ok && len(wk.Jobs) > 0 && sameCompany(name, wk.Name) {
		return Found{Board: Board{Type: sources.Workable, Slug: slug}, Name: wk.Name, Roles: len(wk.Jobs)}, true, nil
	}
	return Found{}, false, nil
}

// boardWords are trailing words a hosted board's title adds to the name.
var boardWords = map[string]bool{"jobs": true, "careers": true, "job": true, "board": true}

// genericWords may follow a company's name on its own board without making
// it another company.
var genericWords = map[string]bool{"technologies": true, "technology": true, "tech": true, "labs": true, "lab": true,
	"group": true, "holdings": true, "hq": true, "app": true, "io": true, "ai": true, "software": true, "systems": true, "company": true, "uk": true}

// sameCompany reports a board's stated name as the company asked for: the
// same words, or the same words followed only by genericWords, after a
// trailing "Jobs" or "Careers" on the board's name is dropped.
func sameCompany(asked, board string) bool {
	a, b := words(asked), words(board)
	for len(b) > 0 && boardWords[b[len(b)-1]] {
		b = b[:len(b)-1]
	}
	if len(a) == 0 || len(b) == 0 {
		return false
	}
	if strings.Join(a, "") == strings.Join(b, "") {
		return true
	}
	if len(b) < len(a) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	for _, w := range b[len(a):] {
		if !genericWords[w] {
			return false
		}
	}
	return true
}

// boardName is a hosted page's title without a trailing "Jobs" or "Careers".
func boardName(t string) string {
	f := strings.Fields(t)
	for len(f) > 1 && boardWords[strings.ToLower(f[len(f)-1])] {
		f = f[:len(f)-1]
	}
	return strings.Join(f, " ")
}

var titleRE = regexp.MustCompile(`(?is)<title[^>]*>([^<]*)</title>`)

// title reads a hosted board page's <title> with any " Jobs" suffix left
// for sameCompany; "" when the page is missing or has none.
func (p Prober) title(ctx context.Context, u string) (string, error) {
	r, err := p.Get.Get(ctx, u, fetch.Validators{})
	if err != nil {
		if ctx.Err() != nil || errors.Is(err, context.Canceled) {
			return "", ctx.Err()
		}
		return "", nil
	}
	defer r.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(r.Body, 512<<10))
	m := titleRE.FindSubmatch(b)
	if m == nil {
		return "", nil
	}
	return strings.TrimSpace(html.UnescapeString(string(m[1]))), nil
}

// json GETs u into v. A non-200 or a body that is not the expected JSON is
// "no board here" (false, nil); only a cancelled context is an error.
func (p Prober) json(ctx context.Context, u string, v any) (bool, error) {
	r, err := p.Get.Get(ctx, u, fetch.Validators{})
	if err != nil {
		if ctx.Err() != nil || errors.Is(err, context.Canceled) {
			return false, ctx.Err()
		}
		return false, nil
	}
	defer r.Body.Close()
	if err := json.NewDecoder(io.LimitReader(r.Body, maxBody)).Decode(v); err != nil {
		return false, nil
	}
	return true, nil
}
