// Package pipeline turns fetched Postings into job Events on events.raw.
package pipeline

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/esharif20/wavelength/services/ingest/internal/clean"
	"github.com/esharif20/wavelength/services/ingest/internal/jobs"
	"github.com/esharif20/wavelength/services/ingest/internal/sources"
)

// Publisher sends one message to events.raw.
type Publisher interface {
	Publish(ctx context.Context, data []byte) error
}

// Build makes the job Event for a Posting. sponsor is the company's sponsor
// register flag; the ad's own visa line wins over it when present.
func Build(p jobs.Posting, sponsor *bool) jobs.Event {
	key := jobs.CanonicalKey(p)
	text := clean.Text(p.HTML)
	if r := []rune(text); len(r) > jobs.MaxText {
		text = string(r[:jobs.MaxText])
	}
	e := jobs.Event{
		EventID: jobs.EventID(key), Kind: "job",
		Source: p.Source, SourceID: p.SourceID, URL: p.URL,
		Title: p.Title, Text: text,
		PublishedAt: p.PublishedAt.UTC().Format(time.RFC3339),
		Company:     p.Company, Location: p.Location,
		Remote:    orUnknown(p.Remote),
		Seniority: jobs.Seniority(p.Seniority, p.Title),
		Salary:    p.Salary, ApplyURL: jobs.Str(p.ApplyURL), ATS: p.ATS,
		Sponsor:      p.Sponsor,
		CanonicalKey: key, Lifecycle: "opened",
		Requirements: []string{}, Responsibilities: []string{},
	}
	if p.ClosesAt != nil {
		e.ClosesAt = jobs.Str(p.ClosesAt.UTC().Format(time.RFC3339))
	}
	if e.Sponsor == nil {
		e.Sponsor = jobs.SponsorFromText(text)
	}
	if e.Sponsor == nil {
		e.Sponsor = sponsor
	}
	if e.Remote == "unknown" {
		e.Remote = jobs.Remote(p.Location.Raw + "\n" + text)
	}
	e.ContentHash = jobs.ContentHash(e.Title, e.Text)
	return e
}

func orUnknown(s string) string {
	if s == "" {
		return "unknown"
	}
	return s
}

// Pipeline publishes every Posting of a listing as a job Event.
type Pipeline struct {
	Pub Publisher
	Now func() time.Time
}

func (pl *Pipeline) Process(ctx context.Context, src sources.Source, res sources.Result, sponsor *bool) (int, error) {
	n := 0
	for _, p := range res.Postings {
		e := Build(p, sponsor)
		if err := pl.publish(ctx, e); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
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
	return nil
}
