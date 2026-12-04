package pipeline

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/esharif20/wavelength/services/ingest/internal/jobs"
)

// Topics of the search index contract (.tsf/plan.md, "Contract: ingest
// events for the search index").
const (
	TopicUpserted = "job.upserted"
	TopicClosed   = "job.closed"
)

// IndexPublisher publishes to a topic with an ordering key, so the
// changes to one job reach the index in order.
type IndexPublisher interface {
	PublishOrdered(ctx context.Context, topic, key string, data []byte) error
}

// Upserted is a job.upserted message. It is sent only when the job's
// content_hash changed (opened or edited), never for a refresh, so the
// index and its consumers do no repeat work.
type Upserted struct {
	JobID        string    `json:"job_id"`
	Source       string    `json:"source"`
	Board        string    `json:"board"`
	ATSID        string    `json:"ats_id"`
	ContentHash  string    `json:"content_hash"`
	Title        string    `json:"title"`
	Company      string    `json:"company"`
	Location     IndexLoc  `json:"location"`
	Level        string    `json:"level"`
	Field        string    `json:"field"`
	PostedAt     string    `json:"posted_at"`
	ValidThrough *string   `json:"valid_through,omitempty"`
	Pay          *IndexPay `json:"pay,omitempty"`
	URL          string    `json:"url"`
	// EventID joins the message to the events.raw Event and its vector.
	EventID string `json:"event_id"`
}

type IndexLoc struct {
	City     *string `json:"city"`
	Country  *string `json:"country"`
	WorkMode string  `json:"work_mode"`
}

type IndexPay struct {
	Layer      string   `json:"layer"`
	AnnualMin  *float64 `json:"annual_min"`
	AnnualMax  *float64 `json:"annual_max"`
	Currency   *string  `json:"currency"`
	Period     *string  `json:"period"`
	Source     string   `json:"source"`
	Confidence string   `json:"confidence"`
}

// Closed is a job.closed message.
type Closed struct {
	JobID    string `json:"job_id"`
	Source   string `json:"source"`
	Reason   string `json:"reason"`
	ClosedAt string `json:"closed_at"`
	EventID  string `json:"event_id"`
}

// JobRef is the job's stable parts: the ATS board and its job id from the
// canonical key ("type:slug:id"; an Oracle slug holds a colon), or for a
// job with no ATS (the Workable feed, HN) the event's own source id. A
// closed Event, rebuilt from the stored doc, has no ATS but the same key,
// so it gets the same job_id.
func JobRef(e jobs.Event) (board, atsID string) {
	k := e.CanonicalKey
	i, j := strings.IndexByte(k, ':'), strings.LastIndexByte(k, ':')
	if strings.HasPrefix(k, "simhash:") || i < 0 || j <= i {
		return "", e.SourceID
	}
	return k[i+1 : j], k[j+1:]
}

// JobID is sha1(source|board|ats_id) in hex, stable across edits.
func JobID(source, board, atsID string) string {
	h := sha1.Sum([]byte(source + "|" + board + "|" + atsID))
	return hex.EncodeToString(h[:])
}

func (pl *Pipeline) index(ctx context.Context, e jobs.Event) error {
	if pl.Index == nil {
		return nil
	}
	board, ref := JobRef(e)
	id := JobID(e.Source, board, ref)
	key := e.Source + "|" + ref
	var topic string
	var msg any
	switch e.Lifecycle {
	case "opened", "edited":
		u := Upserted{JobID: id, Source: e.Source, Board: board, ATSID: ref, ContentHash: e.ContentHash,
			Title: e.Title, Company: e.Company.Name,
			Location: IndexLoc{City: e.Location.City, Country: e.Location.Country, WorkMode: e.Remote},
			Level:    e.Seniority, Field: e.Field, PostedAt: e.PublishedAt, ValidThrough: e.ClosesAt,
			URL: e.URL, EventID: e.EventID}
		if s := e.Salary; s != nil {
			u.Pay = &IndexPay{Layer: s.Layer, AnnualMin: s.AnnualMin, AnnualMax: s.AnnualMax, Currency: s.Currency,
				Period: s.Period, Source: s.Source, Confidence: s.Confidence}
		}
		topic, msg = TopicUpserted, u
	case "closed":
		topic, msg = TopicClosed, Closed{JobID: id, Source: e.Source, Reason: e.CloseReason,
			ClosedAt: pl.Now().UTC().Format("2006-01-02T15:04:05Z"), EventID: e.EventID}
	default:
		return nil
	}
	b, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	if err := pl.Index.PublishOrdered(ctx, topic, key, b); err != nil {
		return fmt.Errorf("%s %s: %w", topic, e.EventID, err)
	}
	return nil
}
