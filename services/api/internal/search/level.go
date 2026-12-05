package search

import (
	"context"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/esharif20/wavelength/libs/go/jobclass"
	"github.com/esharif20/wavelength/services/api/internal/store"
	"github.com/esharif20/wavelength/services/api/internal/verdict"
)

// Level inference for jobs whose title names no level (role type
// "unstated"). Most AI roles are titled "AI Engineer" with no level, so
// the Graduate and Junior chips hid them all: on the live archive
// (2026-12-05, 30 days) 3,253 of 9,053 jobs were unstated, against 939
// graduate or junior. An unstated job whose ad asks at most entryMaxYears
// years, or says it is for new graduates, is shown under those chips,
// labelled as a guess.

// entryMaxYears is the most essential years of experience an entry-level
// ad asks.
const entryMaxYears = 2

// LabelLikelyEntry is the label on an unstated job shown as entry level
// by the years it asks.
const LabelLikelyEntry = "Likely entry level (asks 0-2 yrs)"

// entryText and experiencedText read an ad's full text when ingest
// extracted no years from it: 3.5% of a 256-ad sample read as entry level
// and 13% as experienced; the rest say neither and stay unstated.
var (
	entryText       = regexp.MustCompile(`(?i)\b[0-2]\s*(?:-|–|to)\s*[1-3]\s*\+?\s*years?\b|\b[12]\+?\s*years?\b|\brecent graduates?\b|\bnew grad(?:uate)?s?\b|\bentry[- ]level\b|\bearly[- ]careers?\b|\bgraduate (?:scheme|programme|program)\b|\bno (?:prior |previous )?experience (?:is )?(?:required|necessary|needed)\b`)
	experiencedText = regexp.MustCompile(`(?i)\b(?:[3-9]|1[0-9])\s*\+?\s*(?:(?:-|–|to)\s*\d+\s*)?\+?\s*years?\b`)
)

// InferredLabel is the label on a job whose role type ingest inferred from
// its ad (attrs level_source "inferred"), or "". Years evidence reads as
// LabelLikelyEntry; a phrase is quoted, as entryFromText does.
func InferredLabel(attrs map[string]string) string {
	if attrs["level_source"] != jobclass.LevelInferred {
		return ""
	}
	ev := strings.Join(strings.Fields(attrs["level_evidence"]), " ")
	if ev == "" || strings.ContainsAny(ev, "0123456789") {
		return LabelLikelyEntry
	}
	return "Likely entry level (ad says \"" + strings.ToLower(ev) + "\")"
}

// entryFromText is the label for an ad whose text reads as entry level,
// or "".
func entryFromText(text string) string {
	m := entryText.FindString(text)
	if m == "" || experiencedText.MatchString(text) {
		return ""
	}
	if strings.ContainsAny(m, "0123456789") {
		return LabelLikelyEntry
	}
	return "Likely entry level (ad says \"" + strings.ToLower(strings.Join(strings.Fields(m), " ")) + "\")"
}

// entryLevel is the label for an unstated job that reads as entry level,
// or "": by the years ingest extracted, else by its full text once
// levelTexts has read it.
func (s *Service) entryLevel(j *Job) string {
	if RetagJob(*j)["role_type"] != jobclass.RoleUnstated {
		return ""
	}
	if y := verdict.MinYears(j.Stated); y >= 0 {
		if y <= entryMaxYears && !verdict.AsksMore(j.Stated) {
			return LabelLikelyEntry
		}
		return ""
	}
	return s.levels.get(j.EventID)
}

// entryAllowed is rules with unstated jobs allowed, when its level chips
// ask for entry-level roles (graduate or junior) and leave unstated out;
// nil otherwise.
func entryAllowed(rules *store.Rules) *store.Rules {
	if rules == nil || slices.Contains(rules.RoleTypes, jobclass.RoleUnstated) ||
		!(slices.Contains(rules.RoleTypes, jobclass.RoleGraduate) || slices.Contains(rules.RoleTypes, jobclass.RoleJunior)) {
		return nil
	}
	r := *rules
	r.RoleTypes = append(slices.Clone(r.RoleTypes), jobclass.RoleUnstated)
	return &r
}

// levelTexts holds what the full text of unstated jobs says about their
// level, by event id ("" for nothing). Reading an ad takes about 85 ms, so
// it is filled off the request, after a search, and searches use what is
// there.
type levelTexts struct {
	mu      sync.Mutex
	m       map[string]string
	running bool
	version uint64 // the archive version last scanned
}

func (l *levelTexts) get(id string) string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.m[id]
}

// levelReaders is how many ads are read at once.
const levelReaders = 8

// warm reads, in the background, the full text of jobs' unstated ads that
// state no years and were not read yet; once per archive version.
func (l *levelTexts) warm(a *Archive, jobs []Job, version uint64) {
	l.mu.Lock()
	if l.running || a == nil || a.Blob == nil || (l.m != nil && l.version == version) {
		l.mu.Unlock()
		return
	}
	if l.m == nil {
		l.m = map[string]string{}
	}
	l.running, l.version = true, version
	l.mu.Unlock()
	go func() {
		defer func() {
			l.mu.Lock()
			l.running = false
			l.mu.Unlock()
		}()
		var ids []string
		l.mu.Lock()
		for i := range jobs {
			j := &jobs[i]
			if _, done := l.m[j.EventID]; done || j.Lifecycle == "closed" || verdict.MinYears(j.Stated) >= 0 {
				continue
			}
			ids = append(ids, j.EventID)
		}
		l.mu.Unlock()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		work := make(chan *Job)
		var wg sync.WaitGroup
		for range levelReaders {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for j := range work {
					if RetagJob(*j)["role_type"] != jobclass.RoleUnstated {
						continue
					}
					text, err := a.FullText(ctx, j.EventID)
					if err != nil && ctx.Err() != nil {
						continue
					}
					label := entryFromText(text)
					l.mu.Lock()
					l.m[j.EventID] = label
					l.mu.Unlock()
				}
			}()
		}
		byID := make(map[string]*Job, len(jobs))
		for i := range jobs {
			byID[jobs[i].EventID] = &jobs[i]
		}
		for _, id := range ids {
			work <- byID[id]
		}
		close(work)
		wg.Wait()
	}()
}
