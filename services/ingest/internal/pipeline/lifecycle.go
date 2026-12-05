package pipeline

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/esharif20/wavelength/services/ingest/internal/jobs"
)

// Stored is ingest's view of events/{event_id}: enough to tell an edit from
// an unchanged job, find near duplicates across sources and publish a closed
// Event for a job that left its listing.
type Stored struct {
	EventID      string       `firestore:"-"`
	Kind         string       `firestore:"kind"`
	Source       string       `firestore:"source"`
	SourceID     string       `firestore:"source_id"`
	URL          string       `firestore:"url"`
	Title        string       `firestore:"title"`
	PublishedAt  string       `firestore:"published_at"`
	ContentHash  string       `firestore:"content_hash"`
	CanonicalKey string       `firestore:"canonical_key"`
	Lifecycle    string       `firestore:"lifecycle"`
	Scope        string       `firestore:"ingest_scope"`
	SimHash      string       `firestore:"simhash"`
	Bands        []string     `firestore:"simhash_bands"`
	Company      jobs.Company `firestore:"company"`
	Remote       string       `firestore:"remote"`
	Seniority    string       `firestore:"seniority"`
	// Field lets a later poll tell whether the board had an engineering
	// job before (the first-engineering-post signal).
	Field string `firestore:"field"`
	// Location is the posting's location text; LocVersion says this doc
	// was stored by an ingest that keeps it (cardFixed refreshes older
	// docs once, so the archive learns every open job's place).
	Location   string `firestore:"location"`
	LocVersion int    `firestore:"loc_v"`
	// StatedVersion says this doc was stored by an ingest that tags the
	// ad's stated requirements (2026-12-03 ~17Z): cardFixed refreshes an
	// older doc once when its ad states any, so the archive learns them
	// (seniority reads stated years).
	StatedVersion int `firestore:"stated_v"`
	// LevelVersion says this doc was stored by an ingest that infers a level
	// for unstated jobs; cardFixed refreshes an older doc once when it infers one.
	LevelVersion int `firestore:"level_v"`
	// IngestAt is when ingest last published this job (opened, edited or
	// closed); the activity feed orders by it.
	IngestAt time.Time `firestore:"ingest_at"`
	// FirstSeen is when ingest first published this job from a board or
	// feed, set once. A LinkedIn alert or a capture never sets it: those are
	// the baselines Wavelength is measured against (baseline_sightings).
	FirstSeen time.Time `firestore:"first_seen"`
	// Missed counts complete polls in a row that did not list this open
	// job; it closes at CloseAfterMisses, so one bad listing closes nothing.
	Missed int `firestore:"missed"`
}

// baselineSources are Event sources written by the api, not by a sweep.
var baselineSources = map[string]bool{alertSource: true, "capture": true}

// firstSeen keeps an earlier sweep's first_seen. A doc from before
// first_seen existed falls back to its last ingest_at, the earliest time
// still on record; a baseline's doc never counts as ours.
func firstSeen(prev *Stored, now time.Time) time.Time {
	switch {
	case prev == nil:
		return now
	case !prev.FirstSeen.IsZero():
		return prev.FirstSeen
	case !baselineSources[prev.Source] && !prev.IngestAt.IsZero():
		return prev.IngestAt
	}
	return now
}

// Store reads and merges ingest's fields of the events docs.
type Store interface {
	// InScope returns every stored job whose owning listing is scope.
	InScope(ctx context.Context, scope string) ([]Stored, error)
	Get(ctx context.Context, ids []string) (map[string]Stored, error)
	// SharingBand returns stored jobs that share at least one SimHash band.
	SharingBand(ctx context.Context, bands []string) ([]Stored, error)
	// Put merges s into events/{s.EventID}, leaving other fields alone.
	Put(ctx context.Context, s Stored) error
}

func open(s Stored) bool { return s.Lifecycle != "closed" }

// sameJob reports whether two jobs with near SimHashes are one job. Two ids
// from one ATS board are always different openings (a company often posts
// "Software Engineer, London" twice); otherwise near company|title|city is
// the same job seen through two sources.
func sameJob(aKey, bKey string) bool {
	if aKey == bKey {
		return true
	}
	return boardOf(aKey) == "" || boardOf(bKey) == "" || boardOf(aKey) != boardOf(bKey)
}

// boardOf is "type:slug" of an ATS canonical key, "" for a SimHash key.
func boardOf(key string) string {
	if strings.HasPrefix(key, "simhash:") {
		return ""
	}
	if i := strings.LastIndexByte(key, ':'); i > 0 {
		return key[:i]
	}
	return ""
}

func storedFrom(e jobs.Event, scope string, h uint64) Stored {
	return Stored{
		EventID: e.EventID, Kind: "job", Source: e.Source, SourceID: e.SourceID, URL: e.URL, Title: e.Title,
		PublishedAt: e.PublishedAt, ContentHash: e.ContentHash, CanonicalKey: e.CanonicalKey,
		Lifecycle: e.Lifecycle, Scope: scope, SimHash: hex64(h), Bands: jobs.Bands(h),
		Company: e.Company, Remote: e.Remote, Seniority: e.Seniority, Field: e.Field,
		Location: e.Location.Raw, LocVersion: locVersion, StatedVersion: statedVersion, LevelVersion: levelVersion,
	}
}

// locVersion is the Stored.LocVersion this ingest writes.
// Version 2: locations re-derived through the gazetteer (libs/go/geo); jobs stored at 1 refresh once when next seen.
const locVersion = 2

// statedVersion is the Stored.StatedVersion this ingest writes.
const statedVersion = 1

// levelVersion is the Stored.LevelVersion this ingest writes.
const levelVersion = 1

// LevelVersion is levelVersion for the tick: a source whose stored level_v is below it is polled once without
// validators, so every open job is read again and the doc's own level_v catches up (cardFixed).
const LevelVersion = levelVersion

// closedEvent is the Event for a job gone from its listing. The text is the
// title only: the ad body is gone, and a closed Event exists to retire the
// job's deliveries, not to be matched afresh.
func closedEvent(s Stored, reason string) jobs.Event {
	return jobs.Event{CloseReason: reason,
		EventID: s.EventID, Kind: "job", Source: s.Source, SourceID: s.SourceID, URL: s.URL,
		Title: s.Title, Text: s.Title, PublishedAt: s.PublishedAt,
		ContentHash: jobs.ContentHash(s.Title, s.Title),
		Company:     s.Company, Remote: orUnknown(s.Remote), Seniority: orUnknown(s.Seniority),
		CanonicalKey: s.CanonicalKey, Lifecycle: "closed",
		Requirements: []string{}, Responsibilities: []string{}, Skills: []string{},
	}
}

func hex64(h uint64) string { return fmt.Sprintf("%016x", h) }

func parseHex64(s string) (uint64, bool) {
	h, err := strconv.ParseUint(s, 16, 64)
	return h, err == nil && len(s) == 16
}

// alertSource is the api's LinkedIn alert ingest (JR-34): its Events carry
// a title and no ad, so a board posting of the same job replaces it.
const alertSource = "linkedin_alert"

// takesOver reports whether e should be published under other's event_id:
// other is an alert e upgrades, or e's own job already stored under one.
func takesOver(other Stored, e jobs.Event) bool {
	return other.CanonicalKey == e.CanonicalKey || other.Source == alertSource ||
		// The company's own ATS board beats a copy of the same job read from
		// its careers site, a shared feed or a forum post: it carries the
		// structured fields and the apply link.
		secondHand[other.Source] && isBoard(e.Source)
}

// secondHand are sources that list jobs whose ATS board may also be polled.
var secondHand = map[string]bool{"jsonld": true, "workable": true, "hn_hiring": true}

// dedupe finds an open stored job from another listing that this posting
// duplicates. ok is false when the posting is a job of its own.
func dedupe(ctx context.Context, st Store, e jobs.Event, scope string, h uint64) (Stored, bool, error) {
	cands, err := st.SharingBand(ctx, jobs.Bands(h))
	if err != nil {
		return Stored{}, false, err
	}
	for _, c := range cands {
		ch, ok := parseHex64(c.SimHash)
		if !ok || c.EventID == e.EventID {
			continue
		}
		// This board's job stored under an alert's event_id (takesOver), in
		// any state: it is this posting, seen again.
		if c.CanonicalKey == e.CanonicalKey {
			return c, true, nil
		}
		if !open(c) || c.Scope == scope {
			continue
		}
		if jobs.Near(h, ch) && sameJob(e.CanonicalKey, c.CanonicalKey) {
			return c, true, nil
		}
	}
	return Stored{}, false, nil
}
