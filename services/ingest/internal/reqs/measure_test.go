//go:build measure

package reqs

// Measurement for JR-60, run by hand against live public boards:
//
//	REQS_JOBS=jobs.json REQS_OUT=report.json go test -tags measure -run TestMeasure ./internal/reqs/
//
// jobs.json is [{id,title,seniority,url,company,country}] from an archive
// pack. Only public job ads are read; nothing about the owner.

import (
	"context"
	"encoding/json"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/esharif20/wavelength/libs/go/jobclass"
	"github.com/esharif20/wavelength/services/ingest/internal/clean"
	"github.com/esharif20/wavelength/services/ingest/internal/fetch"
	"github.com/esharif20/wavelength/services/ingest/internal/jobs"
	"github.com/esharif20/wavelength/services/ingest/internal/sources"
)

var reBoardURL = regexp.MustCompile(`^https://(?:job-boards|boards)\.greenhouse\.io/([^/]+)/jobs/|^https://jobs\.lever\.co/([^/]+)/|^https://jobs\.ashbyhq\.com/([^/]+)/`)

func TestMeasure(t *testing.T) {
	path := os.Getenv("REQS_JOBS")
	if path == "" {
		t.Skip("REQS_JOBS not set")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var in []struct{ ID, Title, Seniority, URL, Company, Country string }
	if err := json.Unmarshal(b, &in); err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"graduate": true, "junior": true, "unstated": true, "internship": true, "placement": true}
	type target struct{ id, rt string }
	boards := map[[2]string]map[string]target{} // (kind,slug) -> url -> target
	total := map[string]int{}
	for _, j := range in {
		rt := jobclass.RoleType(j.Title, j.Seniority)
		if !want[rt] || (j.Country != "" && j.Country != "GB") {
			continue
		}
		total[rt]++
		m := reBoardURL.FindStringSubmatch(j.URL)
		if m == nil && strings.HasPrefix(j.URL, "https://apply.workable.com/") {
			k := [2]string{sources.Workable, ""}
			if boards[k] == nil {
				boards[k] = map[string]target{}
			}
			boards[k][j.URL] = target{j.ID, rt}
			continue
		}
		if m == nil {
			continue
		}
		k := [2]string{sources.Greenhouse, m[1]}
		if m[2] != "" {
			k = [2]string{sources.Lever, m[2]}
		} else if m[3] != "" {
			k = [2]string{sources.Ashby, m[3]}
		}
		if boards[k] == nil {
			boards[k] = map[string]target{}
		}
		boards[k][j.URL] = target{j.ID, rt}
	}
	t.Logf("GB target jobs by role type: %v; boards to fetch: %d", total, len(boards))

	g := fetch.New("wavelength-measure/1.0")
	type row struct {
		ID, RoleType, Title string
		TextRunes, CutRunes int
		Beyond              int // tags whose sentence is not in the 2000-rune text
		PaySource, PayText  bool
		Reqs                []Requirement
	}
	var mu sync.Mutex
	var tagged []labelled
	var rows []row
	sem := make(chan struct{}, 8)
	var wg sync.WaitGroup
	for k, urls := range boards {
		wg.Add(1)
		go func(k [2]string, urls map[string]target) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			ctx, cancel := context.WithTimeout(context.Background(), 300*time.Second)
			defer cancel()
			src := sources.Board(k[0], k[1], jobs.Company{ID: k[1], Name: k[1]})
			if k[0] == sources.Workable {
				src = sources.WorkableFeed()
			}
			res, err := sources.Fetch(ctx, g, src, fetch.Validators{}, time.Now())
			if err != nil {
				t.Logf("%s:%s: %v", k[0], k[1], err)
				return
			}
			for _, p := range res.Postings {
				tg, ok := urls[strings.TrimSpace(p.URL)]
				if !ok {
					continue
				}
				title := clean.Title(p.Title)
				c := clean.Clean(title, p.HTML, p.Sections)
				rs := Tag(title, c.Lines)
				for _, l := range c.Lines {
					if lt := Tag("", []clean.Line{l}); len(lt) > 0 {
						mu.Lock()
						tagged = append(tagged, labelled{Title: title, Heading: l.Heading, Text: l.Text, Got: lt})
						mu.Unlock()
					}
				}
				beyond := 0
				for _, q := range rs {
					if !strings.Contains(c.Text, strings.TrimSuffix(q.Quote, "…")) {
						beyond++
					}
				}
				mu.Lock()
				rows = append(rows, row{ID: tg.id, RoleType: tg.rt, Title: title, Beyond: beyond,
					PaySource: p.Salary != nil && (p.Salary.Min != nil || p.Salary.Max != nil), PayText: Pay(c.Lines) != nil,
					TextRunes: len([]rune(c.Visible)), CutRunes: len([]rune(c.Text)), Reqs: rs})
				mu.Unlock()
			}
		}(k, urls)
	}
	wg.Wait()
	sort.Slice(rows, func(i, j int) bool { return rows[i].ID < rows[j].ID })

	// Counts.
	anyTag, over2k := 0, 0
	byKind := map[string][2]int{} // essential, nice
	years := map[string]int{}
	chance := map[string]int{} // role type -> asks <= 1 year (essential)
	samples := map[string][]string{}
	taggedBy, read := map[string]int{}, map[string]int{}
	beyondTags, beyondJobs := 0, 0
	paySource, payText := map[string]int{}, map[string]int{}
	for _, r := range rows {
		if len(r.Reqs) > 0 {
			anyTag++
		}
		if r.TextRunes > 2000 {
			over2k++
		}
		if len(r.Reqs) > 0 {
			taggedBy[r.RoleType]++
		}
		read[r.RoleType]++
		if r.PaySource {
			paySource[r.RoleType]++
		} else if r.PayText {
			payText[r.RoleType]++
		}
		beyondTags += r.Beyond
		if r.Beyond > 0 {
			beyondJobs++
		}
		minY := -1
		for _, q := range r.Reqs {
			c := byKind[q.Kind]
			if q.Essential {
				c[0]++
			} else {
				c[1]++
			}
			byKind[q.Kind] = c
			if len(samples[q.Kind]) < 25 {
				samples[q.Kind] = append(samples[q.Kind], q.Value+" "+q.Subject+" | ess="+strconv.FormatBool(q.Essential)+" | "+q.Quote)
			}
			if q.Kind == Years && q.Essential {
				n, _ := strconv.Atoi(q.Value)
				if minY < 0 || n < minY {
					minY = n
				}
			}
		}
		if minY >= 0 {
			years[strconv.Itoa(minY)]++
			if minY <= 1 {
				chance[r.RoleType]++
			}
		}
	}
	rep := map[string]any{"jobs_read": len(rows), "with_any_tag": anyTag, "text_over_2000": over2k,
		"by_kind_essential_nice": byKind, "min_essential_years": years, "asks_le_1_year_by_role_type": chance,
		"samples": samples, "read_by_role_type": read, "pay_structured": paySource, "pay_from_text_only": payText, "tags_beyond_2000_cut": beyondTags, "jobs_with_tag_beyond_cut": beyondJobs, "tagged_by_role_type": taggedBy, "target_by_role_type": total, "boards": len(boards)}
	out, _ := json.MarshalIndent(rep, "", " ")
	t.Logf("%s", out)
	if p := os.Getenv("REQS_OUT"); p != "" {
		all, _ := json.MarshalIndent(rows, "", " ")
		_ = os.WriteFile(p, all, 0o644)
		_ = os.WriteFile(p+".summary.json", out, 0o644)
		lines, _ := json.Marshal(tagged)
		_ = os.WriteFile(p+".lines.json", lines, 0o644)
	}
}
