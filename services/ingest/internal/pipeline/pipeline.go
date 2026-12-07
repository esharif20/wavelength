// Package pipeline turns fetched Postings into job Events on events.raw:
// clean and guard each ad, dedupe across sources, and publish only what is
// new, edited or closed compared with the stored events docs.
package pipeline

import (
	"github.com/esharif20/wavelength/libs/go/jobclass"
	"github.com/esharif20/wavelength/libs/go/posting"
	"strconv"
	"strings"

	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/esharif20/wavelength/libs/go/skills"
	"github.com/esharif20/wavelength/services/ingest/internal/clean"
	"github.com/esharif20/wavelength/services/ingest/internal/jobs"
	"github.com/esharif20/wavelength/services/ingest/internal/reqs"
	"github.com/esharif20/wavelength/services/ingest/internal/sources"
)

// Publisher sends one message to events.raw.
type Publisher interface {
	Publish(ctx context.Context, data []byte) error
}

// Build makes the job Event for a Posting. sponsor is the company's sponsor
// register flag (true or nil); the ad's own visa line wins over it. Skills
// come from the requirements, or from the whole text when the ad has no
// requirements section (HN posts).
func Build(p jobs.Posting, sponsor *bool, tx *skills.Taxonomy) jobs.Event {
	p.Title = clean.Title(p.Title)
	key := jobs.CanonicalKey(p)
	c := clean.Clean(p.Title, p.HTML, p.Sections)
	field := jobs.Field(p.Title, p.Category)
	e := jobs.Event{
		EventID: jobs.EventID(key), Kind: "job",
		Source: p.Source, SourceID: p.SourceID, URL: p.URL,
		Title: p.Title, Text: c.Text,
		PublishedAt: p.PublishedAt.UTC().Format(time.RFC3339),
		Company:     p.Company, Location: p.Location,
		Remote:    orUnknown(p.Remote),
		Seniority: jobs.SeniorityIn(p.Seniority, p.Title, field),
		Field:     field,
		Salary:    p.Salary, ApplyURL: jobs.Str(p.ApplyURL), ATS: p.ATS,
		Sponsor:      p.Sponsor,
		CanonicalKey: key, Lifecycle: "opened",
		Requirements: c.Requirements, Responsibilities: c.Responsibilities,
		GuardFlags: c.Flags,
	}
	e.Stated = reqs.Tag(e.Title, c.Lines)
	// The ad's own years ask beats an entry word in the title or tag.
	e.RoleType = jobclass.WithStatedYears(jobs.RoleType(e.Title, e.Seniority), reqs.MinYears(e.Stated))
	if e.RoleType == jobclass.RoleUnstated {
		// No level in the title or tag: read the ad's years or words, and say so.
		my := reqs.MinYears(e.Stated)
		var quotes []string // every essential years ask, the lowest first
		for _, st := range e.Stated {
			if st.Kind == reqs.Years && st.Essential {
				if st.Value == strconv.Itoa(my) {
					quotes = append([]string{st.Quote}, quotes...)
				} else {
					quotes = append(quotes, st.Quote)
				}
			}
		}
		if role, ev := jobclass.InferEntry(c.Visible, my, quotes); role != "" {
			e.RoleType, e.LevelSource, e.LevelEvidence = role, jobclass.LevelInferred, ev
		}
	} else {
		e.LevelSource = jobclass.LevelTitle
	}
	if e.Salary == nil {
		pr := reqs.Pay(c.Lines)
		e.Salary = pr.Salary
		if pr.Undisclosed && pr.Salary == nil {
			e.PayDisclosed = jobs.Bool(false)
		}
	}
	e.FullText = clip(c.Visible, jobs.MaxFullText)
	if p.ClosesAt != nil {
		e.ClosesAt = jobs.Str(p.ClosesAt.UTC().Format(time.RFC3339))
	}
	if e.Sponsor == nil {
		e.Sponsor = jobs.SponsorFromText(c.Visible)
	}
	// Only a register match counts. A register miss is often a brand vs
	// legal name mismatch, so a false here (from an older seed) is ignored;
	// the ad's own "we cannot sponsor" above is the only source of false.
	if e.Sponsor == nil && sponsor != nil && *sponsor {
		e.Sponsor = sponsor
	}
	if e.Remote == "unknown" {
		e.Remote = jobs.Remote(p.Location.Raw + "\n" + c.Visible)
	}
	src := c.Requirements
	if len(src) == 0 {
		src = []string{c.Text}
	}
	e.Skills = tx.Extract(src)
	e.ContentHash = jobs.ContentHash(e.Title, e.Text)
	return e
}

func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

func orUnknown(s string) string {
	if s == "" {
		return "unknown"
	}
	return s
}

// Pipeline publishes the changes in one listing.
type Pipeline struct {
	Pub    Publisher
	Store  Store
	Skills *skills.Taxonomy
	Now    func() time.Time
	// FirstEng is told of a board's first engineering job: one opened on
	// a board that has been polled before and had no engineering job in
	// the events kept. Nil turns the signal off.
	FirstEng func(ctx context.Context, e jobs.Event) error
	// Index receives job.upserted and job.closed (the search index
	// contract); nil turns them off.
	Index IndexPublisher
}

// engFields are the fields counted as engineering for FirstEng.
var engFields = map[string]bool{jobs.FieldSoftware: true, jobs.FieldData: true, jobs.FieldML: true,
	jobs.FieldSecurity: true, jobs.FieldInfra: true}

func isBoard(kind string) bool {
	return kind == sources.Greenhouse || kind == sources.Lever || kind == sources.Ashby || kind == sources.WorkableBoard ||
		kind == sources.Workday || kind == sources.Oracle || kind == sources.Amazon
}

type built struct {
	e jobs.Event
	h uint64
}

// Process publishes opened and edited jobs from res, and closed Events for
// jobs of a complete listing that are no longer in it. Unchanged jobs and
// duplicates of a job owned by another listing publish nothing. The stored
// doc is written after each publish, so a crash republishes (deliveries
// dedupe by event_id) rather than losing an Event.
func (pl *Pipeline) Process(ctx context.Context, src sources.Source, res sources.Result, sponsor *bool) (int, error) {
	// In-listing dedupe: one row per canonical key, and near-identical ATS-less
	// posts (an HN company posting twice) collapse to the first.
	var batch []built
	seen := map[string]bool{}
	for _, p := range res.Postings {
		// The title feeds the dedupe hash too, so it is tidied first.
		p.Title = clean.Title(p.Title)
		e := Build(p, sponsor, pl.Skills)
		h := jobs.SimHash(p.Company.Name, p.Title, deref(p.Location.City))
		dup := seen[e.EventID]
		for _, b := range batch {
			if !dup && jobs.Near(h, b.h) && boardOf(e.CanonicalKey) == "" && boardOf(b.e.CanonicalKey) == "" {
				dup = true
			}
		}
		if dup {
			continue
		}
		seen[e.EventID] = true
		batch = append(batch, built{e, h})
	}

	inScope, err := pl.Store.InScope(ctx, src.ID)
	if err != nil {
		return 0, err
	}
	stored := make(map[string]Stored, len(inScope))
	// A first-engineering-post signal needs a board seen before with no
	// engineering job on record.
	engChecked := pl.FirstEng == nil || res.FirstPoll || !isBoard(src.Kind)
	for _, s := range inScope {
		stored[s.EventID] = s
		if engFields[s.Field] {
			engChecked = true
		}
	}
	var missing []string
	for _, b := range batch {
		if _, ok := stored[b.e.EventID]; !ok {
			missing = append(missing, b.e.EventID)
		}
	}
	if len(missing) > 0 {
		// A job can be stored under another scope when it moved listings or
		// was reopened; read those so it is not reported as new.
		more, err := pl.Store.Get(ctx, missing)
		if err != nil {
			return 0, err
		}
		for id, s := range more {
			stored[id] = s
		}
	}

	resolveTwins(inScope, stored, batch)
	if err := breaker(res, inScope, batch); err != nil {
		return 0, err
	}

	n := 0
	present := map[string]bool{}
	for _, b := range batch {
		e := b.e
		present[e.EventID] = true
		prev, ok := stored[e.EventID]
		var before *Stored
		if ok {
			before = &prev
		}
		if ok && open(prev) && prev.Scope != src.ID && secondHand[e.Source] && isBoard(prev.Source) {
			// An ATS board took this job over (takesOver); its second-hand
			// copy must not edit it back.
			continue
		}
		if expired(e, pl.Now()) {
			// Still listed but past its own closing date: closed, not new.
			if ok && open(prev) {
				if err := pl.close(ctx, prev, CloseValidThrough, res.Report); err != nil {
					return n, err
				}
				n++
			}
			continue
		}
		switch {
		case !ok:
			other, dup, err := dedupe(ctx, pl.Store, e, src.ID, b.h)
			if err != nil {
				return n, err
			}
			if dup && takesOver(other, e) {
				// The job was first seen in a LinkedIn alert (title only), or
				// this board already took one over: keep the alert's event_id
				// so it stays one card, publish the full ad as an edit, and
				// store it under this listing so the board's edits and closing
				// follow it.
				e.EventID = other.EventID
				before = &other
				present[e.EventID] = true
				if other.CanonicalKey == e.CanonicalKey && open(other) && other.ContentHash == e.ContentHash {
					continue
				}
				e.Lifecycle = "opened"
				if open(other) {
					e.Lifecycle = "edited"
				}
				break
			}
			if dup {
				// The first listing to see a job owns it; a second source of
				// the same job adds nothing new for the user.
				present[other.EventID] = true
				continue
			}
			e.Lifecycle = "opened"
		case !open(prev):
			e.Lifecycle = "opened"
		case prev.ContentHash == e.ContentHash && !cardFixed(prev, e):
			if prev.Missed > 0 {
				prev.Missed = 0
				if err := pl.Store.Put(ctx, prev); err != nil {
					return n, err
				}
			}
			continue
		case prev.ContentHash == e.ContentHash:
			// Same ad, but its card was wrong (e2e F9: Workable jobs with no
			// date and a padded company). "refreshed" fixes what the owner
			// already has; the api never treats it as a new job.
			e.Lifecycle = "refreshed"
		default:
			e.Lifecycle = "edited"
		}
		if err := pl.publish(ctx, e); err != nil {
			return n, err
		}
		n++
		res.Report.Count(e.Lifecycle)
		res.Report.Gate(e.Lifecycle, deref(e.Location.Country), e.Remote, e.Field)
		if !engChecked && !ok && engFields[e.Field] {
			engChecked = true
			if err := pl.FirstEng(ctx, e); err != nil {
				return n, err
			}
		}
		st := storedFrom(e, src.ID, b.h)
		st.IngestAt = pl.Now().UTC()
		st.FirstSeen = firstSeen(before, st.IngestAt)
		if err := pl.Store.Put(ctx, st); err != nil {
			return n, err
		}
	}

	unread := unreadSet(res)
	gone := make(map[string]bool, len(res.Gone))
	for _, id := range res.Gone {
		gone[id] = true
	}
	for _, s := range inScope {
		if present[s.EventID] || !open(s) {
			continue
		}
		if unread[s.SourceID] {
			// Listed but its ad was not read: still open, and not a miss, so misses stay consecutive.
			if s.Missed > 0 {
				s.Missed = 0
				if err := pl.Store.Put(ctx, s); err != nil {
					return n, err
				}
			}
			continue
		}
		var reason string
		switch {
		case gone[s.SourceID]:
			reason = CloseGone
		case !res.Complete:
			continue
		case s.Missed+1 < CloseAfterMisses:
			// One complete listing without the job is not proof it closed
			// (a board's cache, a page cut short): count it and wait.
			s.Missed++
			if err := pl.Store.Put(ctx, s); err != nil {
				return n, err
			}
			continue
		default:
			reason = CloseAbsent
		}
		if err := pl.close(ctx, s, reason, res.Report); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

// Close reasons (contract: job.closed reason).
const (
	CloseAbsent       = "absent_2_runs"
	CloseGone         = "http_404_410"
	CloseValidThrough = "valid_through"
)

// CloseAfterMisses is how many complete polls in a row must miss an open
// job before it closes.
const CloseAfterMisses = 2

func (pl *Pipeline) close(ctx context.Context, s Stored, reason string, rep *PollReport) error {
	e := closedEvent(s, reason)
	if err := pl.publish(ctx, e); err != nil {
		return err
	}
	rep.Count(e.Lifecycle)
	s.Lifecycle, s.Missed = "closed", 0
	s.IngestAt = pl.Now().UTC()
	return pl.Store.Put(ctx, s)
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func (pl *Pipeline) publish(ctx context.Context, e jobs.Event) error {
	e.Trace = jobs.Trace{PublishedAt: pl.Now().UTC().Format(time.RFC3339Nano)}
	data, err := json.Marshal(e)
	if err != nil {
		return err
	}
	if err := pl.Pub.Publish(ctx, data); err != nil {
		return fmt.Errorf("publish %s: %w", e.EventID, err)
	}
	return pl.index(ctx, e)
}

// expired reports a job whose own closing date (validThrough, Greenhouse
// application_deadline) has passed.
func expired(e jobs.Event, now time.Time) bool {
	if e.ClosesAt == nil {
		return false
	}
	t, err := time.Parse(time.RFC3339, *e.ClosesAt)
	return err == nil && t.Before(now)
}

// cardFixed reports a job whose ad is unchanged but whose card is better
// now: it gained a posted date, or its company name changed. A date that
// merely moved is not enough (some boards bump it on every repost, and
// each refresh is embedded again).
func cardFixed(prev Stored, e jobs.Event) bool {
	return noDate(prev.PublishedAt) && !noDate(e.PublishedAt) || prev.Company.Name != e.Company.Name ||
		// Stored before the archive kept locations: one refresh carries it.
		prev.LocVersion < locVersion && e.Location.Raw != "" ||
		// Stored before the archive kept stated requirements: likewise.
		prev.StatedVersion < statedVersion && len(e.Stated) > 0 ||
		// Stored before ingest inferred levels: an unstated job that reads as entry level refreshes once.
		prev.LevelVersion < levelVersion && e.LevelSource == jobclass.LevelInferred
}

// noDate is a posted date that says nothing: empty, or Go's zero time as
// Build formats an unparsed one ("0001-01-01T00:00:00Z"). Workable docs
// stored before F9 carry the latter (5,967 open jobs on 2026-12-03), so an
// empty-only check would never refresh their dates.
func noDate(s string) bool { return s == "" || strings.HasPrefix(s, "0001-01-01") }

// MinHeldCloses is the fewest closes the breaker holds: a small board
// closing most of a handful of jobs is normal.
const MinHeldCloses = 20

// PollReport is sources.PollReport.
type PollReport = sources.PollReport

// HeldError is a poll the breaker held: it would close Closes of the
// source's Open jobs, a larger share than Limit. Nothing was published
// and no state written; the next poll fetches again.
type HeldError struct {
	Closes, Open int
	Limit        float64
}

func (e *HeldError) Error() string {
	return fmt.Sprintf("held: would close %d of %d open jobs (limit %.0f%%)", e.Closes, e.Open, e.Limit*100)
}

// breaker predicts the closes of a complete poll (open stored jobs it no
// longer lists) before anything is published. On 2026-12-03 a parser
// change re-keyed every Workable job: one poll closed all ~7.9k and
// reopened them under new ids. Keyed on closes, never opens: a new
// board's first sweep is all opens.
func breaker(res sources.Result, inScope []Stored, batch []built) error {
	if !res.Complete {
		return nil
	}
	listed := make(map[string]bool, len(batch))
	for _, b := range batch {
		listed[b.e.EventID] = true
	}
	unread := unreadSet(res)
	nOpen, closes := 0, 0
	for _, s := range inScope {
		if !open(s) {
			continue
		}
		nOpen++
		if !listed[s.EventID] && !unread[s.SourceID] {
			closes++
		}
	}
	if res.Report != nil {
		*res.Report = PollReport{Open: nOpen, Closes: closes}
	}
	if res.CloseLimit > 0 && closes >= MinHeldCloses && float64(closes) > res.CloseLimit*float64(nOpen) {
		if res.Report != nil {
			res.Report.Held = closes
		}
		return &HeldError{Closes: closes, Open: nOpen, Limit: res.CloseLimit}
	}
	return nil
}

// unreadSet is Result.Unread as a set of source ids.
func unreadSet(res sources.Result) map[string]bool {
	m := make(map[string]bool, len(res.Unread))
	for _, id := range res.Unread {
		m[id] = true
	}
	return m
}

// resolveTwins gives a posting the id of the open stored job it already
// is: same canonical key once whitespace is removed, or same apply URL at
// the same company (posting.Key, posting.URL). On 2026-12-03 trimming the
// Workable ref moved every key: the same ~7.9k postings came as new ids
// and their old ids closed. Resolved here, where both docs are in view,
// they are the old ids' edits, refreshes or nothing; never opens and
// closes. Runs before the breaker, so a re-key never counts as closes.
func resolveTwins(inScope []Stored, stored map[string]Stored, batch []built) {
	byKey, byURL := map[string]Stored{}, map[string]Stored{}
	for _, s := range inScope {
		if !open(s) {
			continue
		}
		byKey[posting.Key(s.CanonicalKey)] = s
		if u := posting.URL(s.URL); u != "" {
			byURL[u] = s
		}
	}
	claimed := map[string]bool{}
	for i := range batch {
		claimed[batch[i].e.EventID] = true
	}
	for i := range batch {
		e := &batch[i].e
		if _, ok := stored[e.EventID]; ok {
			continue
		}
		tw, ok := byKey[posting.Key(e.CanonicalKey)]
		if !ok {
			if t, found := byURL[posting.URL(e.URL)]; found && posting.URL(e.URL) != "" && t.Company.ID == e.Company.ID {
				tw, ok = t, true
			}
		}
		if !ok || claimed[tw.EventID] {
			continue
		}
		claimed[tw.EventID] = true
		e.EventID = tw.EventID
	}
}
