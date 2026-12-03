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
	"io"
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

// Find returns the first board whose identity matches name. Greenhouse names
// its board, so the name must match; Lever and Ashby do not, so only the
// exact compact slug counts and the board must list at least one job (an
// empty board proves nothing about whose it is).
func (p Prober) Find(ctx context.Context, name string) (Board, bool, error) {
	want := Compact(name)
	if want == "" {
		return Board{}, false, nil
	}
	for _, slug := range Slugs(name) {
		var gh struct {
			Name string `json:"name"`
		}
		ok, err := p.json(ctx, "https://boards-api.greenhouse.io/v1/boards/"+slug, &gh)
		if err != nil {
			return Board{}, false, err
		}
		if ok && gh.Name != "" && Compact(gh.Name) == want {
			return Board{Type: sources.Greenhouse, Slug: slug}, true, nil
		}
	}
	slug := want
	var lever []struct {
		ID string `json:"id"`
	}
	ok, err := p.json(ctx, "https://api.lever.co/v0/postings/"+slug+"?mode=json", &lever)
	if err != nil {
		return Board{}, false, err
	}
	if ok && len(lever) > 0 && lever[0].ID != "" {
		return Board{Type: sources.Lever, Slug: slug}, true, nil
	}
	var ashby struct {
		Jobs []struct {
			ID string `json:"id"`
		} `json:"jobs"`
	}
	ok, err = p.json(ctx, "https://api.ashbyhq.com/posting-api/job-board/"+slug, &ashby)
	if err != nil {
		return Board{}, false, err
	}
	if ok && len(ashby.Jobs) > 0 && ashby.Jobs[0].ID != "" {
		return Board{Type: sources.Ashby, Slug: slug}, true, nil
	}
	return Board{}, false, nil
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
