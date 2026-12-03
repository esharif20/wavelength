// Package signals turns public company news into signal Events and joins
// them per company: when two or more distinct kinds of signal (funding, a
// launch, a first engineering post, a GitHub activity spike) land within
// 30 days, the company is likely to hire soon, and one hiring_soon Event
// goes to the people watching it.
package signals

import (
	"crypto/sha256"
	"encoding/hex"
	"time"

	"github.com/esharif20/wavelength/services/ingest/internal/jobs"
)

// Signal types (schemas/event.json signal.type).
const (
	Funding      = "funding"
	Launch       = "launch"
	FirstEngPost = "first_eng_post"
	GitHubSpike  = "github_spike"
)

// Signal sources (schemas/event.json signal.source).
const (
	SrcCompaniesHouse = "companies_house"
	SrcYC             = "yc"
	SrcSifted         = "sifted"
	SrcUKTN           = "uktn"
	SrcGitHub         = "github"
	SrcIngest         = "ingest"
)

// Signal is one piece of evidence about one company.
type Signal struct {
	Type        string
	Source      string
	EvidenceURL string
	At          time.Time
	// Title says what happened in a line: a headline, "SH01 share
	// allotment", "Launched on YC".
	Title   string
	Company jobs.Company
	// Key identifies the evidence within its source (an RSS guid, a filing
	// transaction id, an org and week), so seeing it again changes nothing.
	Key string
}

// EventID is the first 16 hex of sha256 over the evidence, so a repeat
// sighting is the same Event.
func (s Signal) EventID() string {
	return hash16("signal:" + s.Source + ":" + s.Company.ID + ":" + s.Key)
}

func hash16(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])[:16]
}

// Ref is a signal as schemas/event.json lists it.
type Ref struct {
	Type        string `json:"type"`
	Source      string `json:"source"`
	EvidenceURL string `json:"evidence_url,omitempty"`
	At          string `json:"at"`
}

func (s Signal) Ref() Ref {
	return Ref{Type: s.Type, Source: s.Source, EvidenceURL: s.EvidenceURL, At: s.At.UTC().Format(time.RFC3339)}
}

// Event is a kind signal or kind hiring_soon Event.
type Event struct {
	EventID     string       `json:"event_id"`
	Kind        string       `json:"kind"`
	Source      string       `json:"source"`
	SourceID    string       `json:"source_id"`
	URL         string       `json:"url"`
	Title       string       `json:"title"`
	Text        string       `json:"text"`
	PublishedAt string       `json:"published_at"`
	ContentHash string       `json:"content_hash"`
	Run         *struct{}    `json:"run"`
	Trace       jobs.Trace   `json:"trace"`
	Company     jobs.Company `json:"company"`
	Signal      *Ref         `json:"signal,omitempty"`
	Signals     []Ref        `json:"signals,omitempty"`
}

// topSource is the Event's top-level source: RSS feeds share "rss", and
// what ingest derives itself (and the joiner) is "radar".
func topSource(src string) string {
	switch src {
	case SrcSifted, SrcUKTN:
		return "rss"
	case SrcGitHub, SrcYC, SrcCompaniesHouse:
		return src
	default:
		return "radar"
	}
}

// Event builds the kind signal Event.
func (s Signal) Event(now time.Time) Event {
	r := s.Ref()
	title := s.Company.Name + ": " + s.Title
	return Event{
		EventID: s.EventID(), Kind: "signal", Source: topSource(s.Source), SourceID: s.Source + ":" + s.Key,
		URL: s.EvidenceURL, Title: title, Text: title, PublishedAt: r.At,
		ContentHash: hash64(title + "\n" + s.EvidenceURL), Trace: jobs.Trace{PublishedAt: now.UTC().Format(time.RFC3339Nano)},
		Company: s.Company, Signal: &r,
	}
}

// HiringSoon builds the one hiring_soon Event of a company's window. Its id
// is fixed by the company and the window's first signal, so a retried
// publish is the same Event.
func HiringSoon(company jobs.Company, sigs []Entry, now time.Time) Event {
	refs := make([]Ref, len(sigs))
	text := company.Name + " looks likely to hire soon:"
	first := sigs[0].At
	for i, s := range sigs {
		refs[i] = Ref{Type: s.Type, Source: s.Source, EvidenceURL: s.EvidenceURL, At: s.At.UTC().Format(time.RFC3339)}
		text += "\n- " + s.Title
		if s.At.Before(first) {
			first = s.At
		}
	}
	id := hash16("hiring_soon:" + company.ID + ":" + first.UTC().Format(time.RFC3339))
	title := company.Name + " is likely hiring soon"
	url := sigs[len(sigs)-1].EvidenceURL
	return Event{
		EventID: id, Kind: "hiring_soon", Source: "radar", SourceID: "hiring_soon:" + company.ID,
		URL: url, Title: title, Text: text, PublishedAt: now.UTC().Format(time.RFC3339),
		ContentHash: hash64(text), Trace: jobs.Trace{PublishedAt: now.UTC().Format(time.RFC3339Nano)},
		Company: company, Signals: refs,
	}
}

func hash64(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}
