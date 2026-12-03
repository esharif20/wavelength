package route

import (
	"encoding/json"
	"strconv"
)

// Modes. Sharded is production; the rest exist for the Experiment Lab.
const (
	ModeSharded   = "sharded"
	ModeExact     = "exact"
	ModeBroadcast = "broadcast"
	ModeNearestK  = "nearest-k"
	ModeBounded   = "bounded"
)

// Call statuses (schemas/matches.json route.calls[].status). A successful
// hedge or failover call is reported as "hedged" or "failover"; a call that
// was still in flight when every shard had its answer is "cancelled".
const (
	StatusOK          = "ok"
	StatusTimeout     = "timeout"
	StatusUnavailable = "unavailable"
	StatusHedged      = "hedged"
	StatusFailover    = "failover"
	StatusCancelled   = "cancelled"
)

// Call roles: why the router sent the call.
const (
	RolePrimary   = "primary"
	RoleHedge     = "hedge"
	RoleFailover  = "failover"
	RoleBroadcast = "broadcast"
	// RolePartition is an in-process scan of one semantic partition
	// (nearest-k and bounded). The worker is "local".
	RolePartition = "partition"
)

// Run is the Lab run tag ingest puts on Lab events.
type Run struct {
	RunID string `json:"run_id"`
	Mode  string `json:"mode"`
	K     int    `json:"k"`
}

// Event is the events.embedded payload (schemas/event.json).
type Event struct {
	EventID     string            `json:"event_id"`
	Source      string            `json:"source"`
	SourceID    string            `json:"source_id"`
	URL         string            `json:"url"`
	Title       string            `json:"title"`
	Text        string            `json:"text"`
	PublishedAt string            `json:"published_at"`
	ContentHash string            `json:"content_hash"`
	EmbedModel  string            `json:"embed_model"`
	Vector      []float32         `json:"vector"`
	Run         json.RawMessage   `json:"run,omitempty"`
	Trace       map[string]string `json:"trace"`

	// Job fields (schemas/event.json). Research events leave them empty.
	JobFields
}

// JobFields are the job parts of an Event, copied unchanged into the
// Matches payload so the api can write a job Delivery without a lookup.
// Objects the router does not read stay raw so no field is lost.
type JobFields struct {
	Kind         string          `json:"kind,omitempty"`
	Lifecycle    string          `json:"lifecycle,omitempty"`
	Company      json.RawMessage `json:"company,omitempty"`
	Location     *Location       `json:"location,omitempty"`
	Remote       string          `json:"remote,omitempty"`
	Seniority    string          `json:"seniority,omitempty"`
	Salary       json.RawMessage `json:"salary,omitempty"`
	ClosesAt     *string         `json:"closes_at,omitempty"`
	ApplyURL     *string         `json:"apply_url,omitempty"`
	Sponsor      *bool           `json:"sponsor,omitempty"`
	Requirements []string        `json:"requirements,omitempty"`
	Field        string          `json:"field,omitempty"`
	RoleType     string          `json:"role_type,omitempty"`
	Skills       []string        `json:"skills,omitempty"`
	// Stated is the ad's stated requirements (JR-60), passed through
	// untouched for the api's eligibility verdict on the push path.
	Stated json.RawMessage `json:"stated,omitempty"`
}

type Location struct {
	Raw     string  `json:"raw"`
	Country *string `json:"country"`
	City    *string `json:"city"`
}

// Closed reports a job Event that says the job has gone. It is routed with
// no scan: it exists to retire deliveries, not to make new ones.
func (e *Event) Closed() bool { return e.Kind == "job" && e.Lifecycle == "closed" }

// Attrs is the filter attributes sent in MatchRequest.attrs. Empty and
// unknown values are omitted so the matcher treats them as "does not say".
func (e *Event) Attrs() map[string]string {
	attrs := map[string]string{}
	put := func(k, v string) {
		if v != "" && v != "unknown" {
			attrs[k] = v
		}
	}
	// The matcher scores an Event only against subscriptions of its radar.
	put("kind", e.Kind)
	if e.Location != nil && e.Location.Country != nil {
		put("country", *e.Location.Country)
	}
	put("seniority", e.Seniority)
	put("remote", e.Remote)
	put("field", e.Field)
	put("role_type", e.RoleType)
	if e.Sponsor != nil {
		put("sponsor", strconv.FormatBool(*e.Sponsor))
	}
	if len(attrs) == 0 {
		return nil
	}
	return attrs
}

// EventInfo is the part of the Event the api copies into a Delivery.
type EventInfo struct {
	Source      string `json:"source"`
	SourceID    string `json:"source_id"`
	URL         string `json:"url"`
	Title       string `json:"title"`
	Text        string `json:"text"`
	PublishedAt string `json:"published_at"`
	JobFields
}

// Call is one Match RPC (or one in-process partition scan).
type Call struct {
	Worker    string  `json:"worker"`
	Shards    []int32 `json:"shards"`
	Status    string  `json:"status"`
	Role      string  `json:"role"`
	LatencyUs int64   `json:"latency_us"`
}

// Route records how an Event was matched.
type Route struct {
	Mode   string  `json:"mode"`
	Shards []int32 `json:"shards"`
	Calls  []Call  `json:"calls"`
	// Degraded is true only if every replica of some shard failed, so the
	// match set may be missing subscriptions.
	Degraded bool `json:"degraded"`
}

// Match is one subscription at or above its threshold.
type Match struct {
	SubID     string  `json:"sub_id"`
	Score     float32 `json:"score"`
	Threshold float32 `json:"threshold"`
}

// Matches is the payload published to the matches topic (schemas/matches.json).
type Matches struct {
	EventID       string            `json:"event_id"`
	Event         EventInfo         `json:"event"`
	Vector        []float32         `json:"vector"`
	Run           json.RawMessage   `json:"run"`
	IndexVersion  int64             `json:"index_version"`
	Route         Route             `json:"route"`
	Matches       []Match           `json:"matches"`
	ExactCount    *int              `json:"exact_count"`
	RecallVsExact *float64          `json:"recall_vs_exact"`
	Trace         map[string]string `json:"trace"`
}
