package search

import (
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/verdict"
)

// JobFromEvent reads an events.embedded payload (schemas/event.json). ok is
// false for research Events, which the archive does not keep. Attrs use
// the router's names and encoding, so Removed sees what the matcher saw.
func JobFromEvent(raw []byte) (j Job, ok bool, err error) {
	var e struct {
		EventID     string    `json:"event_id"`
		Kind        string    `json:"kind"`
		Lifecycle   string    `json:"lifecycle"`
		Title       string    `json:"title"`
		URL         string    `json:"url"`
		PublishedAt string    `json:"published_at"`
		Vector      []float64 `json:"vector"`
		Company     *Company  `json:"company"`
		Location    *struct {
			Country *string `json:"country"`
			City    *string `json:"city"`
			Raw     string  `json:"raw"`
		} `json:"location"`
		Seniority     string           `json:"seniority"`
		Remote        string           `json:"remote"`
		Sponsor       *bool            `json:"sponsor"`
		Field         string           `json:"field"`
		RoleType      string           `json:"role_type"`
		LevelSource   string           `json:"level_source"`
		LevelEvidence string           `json:"level_evidence"`
		Skills        []string         `json:"skills"`
		Stated        []verdict.Stated `json:"stated"`
		Salary        *eventPay        `json:"salary"`
		PayEstimate   *eventPay        `json:"pay_estimate"`
		FullText      string           `json:"full_text"`
		Trace         struct {
			PublishedAt string `json:"published_at"`
			EmbeddedAt  string `json:"embedded_at"`
		} `json:"trace"`
	}
	if err := json.Unmarshal(raw, &e); err != nil {
		return Job{}, false, err
	}
	if e.Kind != "job" || e.EventID == "" {
		return Job{}, false, nil
	}
	j = Job{EventID: e.EventID, Title: e.Title, URL: e.URL, PublishedAt: e.PublishedAt,
		Lifecycle: e.Lifecycle, Skills: e.Skills, Attrs: map[string]string{},
		Stated: e.Stated, FullText: e.FullText}
	j.Pay, j.PayEstimate = e.Salary.pay(), e.PayEstimate.pay()
	if e.Lifecycle != "closed" {
		j.Vector = e.Vector
	}
	j.EmbedMs = hopMs(e.Trace.PublishedAt, e.Trace.EmbeddedAt)
	if e.Company != nil {
		j.Company = *e.Company
	}
	put := func(k, v string) {
		if known(v) {
			j.Attrs[k] = v
		}
	}
	if e.Location != nil && e.Location.Country != nil {
		put("country", *e.Location.Country)
	}
	if l := e.Location; l != nil {
		loc := Location{Raw: strings.Join(strings.Fields(l.Raw), " ")}
		if l.City != nil {
			loc.City = strings.Join(strings.Fields(*l.City), " ")
		}
		if loc.City != "" || loc.Raw != "" {
			j.Location = &loc
		}
	}
	put("seniority", e.Seniority)
	put("remote", e.Remote)
	put("field", e.Field)
	put("role_type", e.RoleType)
	put("level_source", e.LevelSource)
	put("level_evidence", e.LevelEvidence)
	if e.Sponsor != nil {
		put("sponsor", strconv.FormatBool(*e.Sponsor))
	}
	return j, true, nil
}

// hopMs is to minus from in whole milliseconds, nil when either time is
// missing or unreadable or the hop runs backwards (clock skew).
func hopMs(from, to string) *int {
	a, err1 := time.Parse(time.RFC3339Nano, from)
	b, err2 := time.Parse(time.RFC3339Nano, to)
	if err1 != nil || err2 != nil || b.Before(a) {
		return nil
	}
	ms := int(b.Sub(a).Milliseconds())
	return &ms
}

// eventPay is ingest's jobs.Salary as the api reads it.
type eventPay struct {
	Min        *float64 `json:"min"`
	Max        *float64 `json:"max"`
	Currency   *string  `json:"currency"`
	Period     *string  `json:"period"`
	Layer      string   `json:"layer"`
	Source     string   `json:"source"`
	N          int      `json:"n"`
	Confidence string   `json:"confidence"`
	Variable   bool     `json:"variable"`
}

// pay is sa as a Pay, nil when it holds no figure.
func (sa *eventPay) pay() *Pay {
	if sa == nil || (sa.Min == nil && sa.Max == nil) {
		return nil
	}
	p := &Pay{Min: sa.Min, Max: sa.Max, Layer: sa.Layer, Source: sa.Source, N: sa.N, Confidence: sa.Confidence, Variable: sa.Variable}
	if sa.Currency != nil {
		p.Currency = *sa.Currency
	}
	if sa.Period != nil {
		p.Period = *sa.Period
	}
	return p
}
