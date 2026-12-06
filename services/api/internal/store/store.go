// Package store persists the api's Firestore documents (ARCHITECTURE §5):
// users, subscriptions, events, deliveries and runs.
package store

import (
	"context"
	"errors"
	"time"
)

var (
	ErrNotFound = errors.New("store: not found")
	ErrExists   = errors.New("store: already exists")
)

type User struct {
	Email       string    `firestore:"email" json:"email"`
	Allowlisted bool      `firestore:"allowlisted" json:"allowlisted"`
	CreatedAt   time.Time `firestore:"created_at" json:"created_at"`
}

type Subscription struct {
	ID        string             `firestore:"-" json:"id"`
	OwnerUID  string             `firestore:"owner_uid" json:"owner_uid"`
	Text      string             `firestore:"text" json:"text"`
	Weights   map[string]float64 `firestore:"weights" json:"weights"`
	Threshold float64            `firestore:"threshold" json:"threshold"`
	// PickK calibrates a job subscription's Threshold (core.Calibrate): the
	// bar is the score of its k-th best job of the last 30 days. 0 is the
	// kind's default k, core.ManualBar keeps Threshold as set. BarN is how
	// many jobs it was ranked among and BarAt when (nil: never calibrated).
	PickK         int        `firestore:"pick_k,omitempty" json:"pick_k,omitempty"`
	BarN          int        `firestore:"bar_n,omitempty" json:"bar_n,omitempty"`
	BarAt         *time.Time `firestore:"bar_at,omitempty" json:"bar_at,omitempty"`
	BaseVectorURI string     `firestore:"base_vector_uri" json:"-"`
	IndexVersion  int        `firestore:"index_version" json:"index_version"`
	CreatedAt     time.Time  `firestore:"created_at" json:"created_at"`
	UpdatedAt     time.Time  `firestore:"updated_at" json:"updated_at"`
	// Kind is "profile" for a Job Radar profile subscription; empty means research.
	Kind  string `firestore:"kind,omitempty" json:"kind,omitempty"`
	Rules *Rules `firestore:"rules,omitempty" json:"rules,omitempty"`
	// Stretch is the profile's CV/target mix, kept here so an Explanation
	// can split the base into cv and target without reading the profile.
	Stretch float64 `firestore:"stretch,omitempty" json:"-"`
	// Spokes are the profile's own steering directions (JR-49), steered
	// with like curated Concepts; their weights share Weights.
	Spokes []Spoke `firestore:"spokes,omitempty" json:"-"`
	// Recent marks a search the owner ran, remembered as a lightweight job
	// subscription (JR-66): no notifications, at most a few per owner,
	// gone at ExpiresAt unless used again. LastSeenAt is when the owner
	// last read what arrived for it.
	Recent     bool       `firestore:"recent,omitempty" json:"recent,omitempty"`
	ExpiresAt  *time.Time `firestore:"expires_at,omitempty" json:"expires_at,omitempty"`
	LastSeenAt *time.Time `firestore:"last_seen_at,omitempty" json:"last_seen_at,omitempty"`
}

// Spoke is one own spoke: the owner's phrase, embedded and contrasted
// against their current top results. Dir is the unit direction.
type Spoke struct {
	ID    string `firestore:"id" json:"id"`
	Label string `firestore:"label" json:"label"`
	// Text is what was embedded when it differs from Label (an acronym
	// spelled out, or a wider phrase: aim proposals); empty means Label.
	Text      string    `firestore:"text,omitempty" json:"text,omitempty"`
	CreatedAt time.Time `firestore:"created_at" json:"created_at"`
	Dir       []float64 `firestore:"dir" json:"-"`
	// Phrase is the label's own unit vector, before the contrast: the
	// relevance gate (JR-58) asks whether a job is near the phrase itself.
	// Spokes added before JR-58 have none and do not gate.
	Phrase []float64 `firestore:"phrase,omitempty" json:"-"`
	// DirV is how Dir was made: 2 is steer.OwnDir (orthogonal to the base
	// and the archive mean); older spokes used a contrast that pulled the
	// inbox down (e2e-live P0 #4) and are rewritten (core.MigrateSpokes).
	DirV int `firestore:"dir_v,omitempty" json:"-"`
}

// SpokeDirV is the current Spoke.DirV.
const SpokeDirV = 2

const KindProfile = "profile"

// KindSearch is a Job Radar search the owner chose to watch ("Watch this"):
// it sees job Events, like the profile subscription.
const KindSearch = "search"

// JobRadar reports whether sub sees job Events (and never papers).
func (s Subscription) JobRadar() bool { return s.Kind == KindProfile || s.Kind == KindSearch }

// Rules are the hard filters the matcher applies before scoring a job Event
// (plan "M5 shared contract"). Empty fields never filter.
type Rules struct {
	Country      string `firestore:"country,omitempty" json:"country,omitempty"`
	SeniorityMax string `firestore:"seniority_max,omitempty" json:"seniority_max,omitempty"`
	VisaNeeded   bool   `firestore:"visa_needed" json:"visa_needed"`
	RemoteOK     bool   `firestore:"remote_ok" json:"remote_ok"`
	// Fields is an allow-list of job fields (software|data|ml|security|infra);
	// empty never filters.
	Fields []string `firestore:"fields,omitempty" json:"fields,omitempty"`
	// RoleTypes is an allow-list of role types (jobclass.RoleTypes:
	// internship|placement|graduate|junior|unstated); empty never filters.
	// Unlike the other rules, "unstated" is a value here, so a list without
	// it drops jobs whose title and tags name no level (JR-51).
	RoleTypes []string `firestore:"role_types,omitempty" json:"role_types,omitempty"`
}

// Event is the archived copy of an Event, kept 30 days for replay.
type Event struct {
	ID       string `firestore:"-" json:"event_id"`
	Source   string `firestore:"source" json:"source"`
	SourceID string `firestore:"source_id" json:"source_id"`
	URL      string `firestore:"url" json:"url"`
	Title    string `firestore:"title" json:"title"`
	Summary  string `firestore:"summary" json:"summary"`
	// PublishedAt is stored as archive_published_at: ingest owns
	// published_at on the same document and stores it as a string, so a
	// timestamp there would break ingest's reads.
	PublishedAt time.Time `firestore:"archive_published_at" json:"published_at"`
	ContentHash string    `firestore:"content_hash" json:"content_hash"`
	EmbedModel  string    `firestore:"embed_model" json:"embed_model"`
	VectorURI   string    `firestore:"vector_uri" json:"-"`
	ExpiresAt   time.Time `firestore:"expires_at" json:"-"`
	// Kind is "job" for a job Event (ingest writes it on the same doc),
	// empty for research; replay keeps each subscription to its radar.
	Kind string `firestore:"kind" json:"kind,omitempty"`
	// Hops are the pipeline's stamps for this event as the router's Matches
	// message carried them (published, embedded, routed, matched; delivered
	// stays empty: it is per subscription). Every routed job has them, not
	// only delivered ones, so the Live dock can time each hop all day.
	Hops Hops `firestore:"hops" json:"-"`
}

type DeliveryEvent struct {
	Title       string `firestore:"title" json:"title"`
	URL         string `firestore:"url" json:"url"`
	Source      string `firestore:"source" json:"source"`
	PublishedAt string `firestore:"published_at" json:"published_at"`
	// Job Events only: what an inbox card and the rules re-check need.
	Company   string `firestore:"company,omitempty" json:"company,omitempty"`
	CompanyID string `firestore:"company_id,omitempty" json:"company_id,omitempty"`
	Location  string `firestore:"location,omitempty" json:"location,omitempty"`
	Country   string `firestore:"country,omitempty" json:"country,omitempty"`
	Remote    string `firestore:"remote,omitempty" json:"remote,omitempty"`
	Seniority string `firestore:"seniority,omitempty" json:"seniority,omitempty"`
	Sponsor   *bool  `firestore:"sponsor,omitempty" json:"sponsor,omitempty"`
	// InferredRole is the role type ingest read from the ad when the title
	// stated no level (level_source "inferred"); the rules re-check uses it
	// in place of the title's.
	InferredRole string `firestore:"inferred_role,omitempty" json:"inferred_role,omitempty"`
	ClosesAt     string `firestore:"closes_at,omitempty" json:"closes_at,omitempty"`
	ApplyURL     string `firestore:"apply_url,omitempty" json:"apply_url,omitempty"`
	// LinkedInURL is the alert's link, kept when a board posting later
	// upgrades the same event_id so the card still opens on LinkedIn.
	LinkedInURL string `firestore:"linkedin_url,omitempty" json:"linkedin_url,omitempty"`
}

type Call struct {
	Worker    string `firestore:"worker" json:"worker"`
	Shards    []int  `firestore:"shards" json:"shards"`
	Status    string `firestore:"status" json:"status"`
	Role      string `firestore:"role" json:"role"` // primary|hedge|failover|broadcast|partition (schemas/matches.json)
	LatencyUS int64  `firestore:"latency_us" json:"latency_us"`
}

type Route struct {
	Mode     string `firestore:"mode" json:"mode"`
	Shards   []int  `firestore:"shards" json:"shards"`
	Calls    []Call `firestore:"calls" json:"calls"`
	Degraded bool   `firestore:"degraded" json:"degraded"`
}

// Hops are RFC3339Nano timestamps, copied from the Event trace.
type Hops struct {
	Published string `firestore:"published" json:"published"`
	Embedded  string `firestore:"embedded" json:"embedded"`
	Routed    string `firestore:"routed" json:"routed"`
	Matched   string `firestore:"matched" json:"matched"`
	Delivered string `firestore:"delivered" json:"delivered"`
}

type Delivery struct {
	ID            string             `firestore:"-" json:"id"`
	SubID         string             `firestore:"sub_id" json:"sub_id"`
	OwnerUID      string             `firestore:"owner_uid" json:"owner_uid"`
	EventID       string             `firestore:"event_id" json:"event_id"`
	Event         DeliveryEvent      `firestore:"event" json:"event"`
	Score         float64            `firestore:"score" json:"score"`
	Threshold     float64            `firestore:"threshold" json:"threshold"`
	Contributions map[string]float64 `firestore:"contributions" json:"contributions"`
	Route         Route              `firestore:"route" json:"route"`
	Hops          Hops               `firestore:"hops" json:"hops"`
	IndexVersion  int                `firestore:"index_version" json:"index_version"`
	Feedback      *int               `firestore:"feedback" json:"feedback"`
	Kind          string             `firestore:"kind,omitempty" json:"kind,omitempty"`
	// Signals are what a kind hiring_soon Delivery lists (JR-22).
	Signals        []DeliverySignal `firestore:"signals,omitempty" json:"signals,omitempty"`
	RequirementFit []RequirementFit `firestore:"requirement_fit,omitempty" json:"requirement_fit,omitempty"`
	// ClosedAt is set when ingest reports the job closed (lifecycle closed).
	ClosedAt *time.Time `firestore:"closed_at,omitempty" json:"closed_at,omitempty"`
	// BelowBar marks a LinkedIn alert job delivered to the alert owner's
	// profile below their threshold (JR-37): shown in its own inbox group,
	// never pushed, outside the daily cap.
	BelowBar  bool       `firestore:"below_bar,omitempty" json:"below_bar,omitempty"`
	Sandbox   bool       `firestore:"sandbox,omitempty" json:"sandbox,omitempty"`
	ExpiresAt *time.Time `firestore:"expires_at,omitempty" json:"expires_at,omitempty"`
	// Verdict is what the one verdict (JR-59) said when it was delivered.
	// A delivery with Show false is kept for the inbox's counted folds and
	// "show anyway", never pushed or listed.
	Verdict *Verdict `firestore:"verdict,omitempty" json:"verdict,omitempty"`
}

// DeliverySignal is one company signal behind a hiring_soon Delivery.
type DeliverySignal struct {
	Type        string `firestore:"type" json:"type"`
	Source      string `firestore:"source" json:"source"`
	EvidenceURL string `firestore:"evidence_url,omitempty" json:"evidence_url,omitempty"`
	At          string `firestore:"at" json:"at"`
}

// RequirementFit pairs one job requirement with the CV bullet closest to it.
type RequirementFit struct {
	Requirement string  `firestore:"requirement" json:"requirement"`
	BulletID    string  `firestore:"bullet_id" json:"bullet_id"`
	Score       float64 `firestore:"score" json:"score"`
}

// DeliveryID is {sub_id}__{event_id}: one Delivery per (event, subscription)
// however many times Pub/Sub redelivers.
func DeliveryID(subID, eventID string) string { return subID + "__" + eventID }

type Fault struct {
	Kind    string `firestore:"kind" json:"kind"`
	DelayMS int    `firestore:"delay_ms" json:"delay_ms"`
}

type RunConfig struct {
	Mode     string           `firestore:"mode" json:"mode"`
	K        int              `firestore:"k" json:"k"`
	RatePerS float64          `firestore:"rate_per_s" json:"rate_per_s"`
	Count    int              `firestore:"count" json:"count"`
	Faults   map[string]Fault `firestore:"faults" json:"faults,omitempty"`
}

type RunResults struct {
	Events         int                `firestore:"events" json:"events"`
	P50MS          float64            `firestore:"p50_ms" json:"p50_ms"`
	P95MS          float64            `firestore:"p95_ms" json:"p95_ms"`
	P99MS          float64            `firestore:"p99_ms" json:"p99_ms"`
	MsgsPerEvent   float64            `firestore:"msgs_per_event" json:"msgs_per_event"`
	RecallVsExact  *float64           `firestore:"recall_vs_exact" json:"recall_vs_exact"`
	ThroughputPerS float64            `firestore:"throughput_per_s" json:"throughput_per_s"`
	DegradedEvents int                `firestore:"degraded_events" json:"degraded_events"`
	PerHopMS       map[string]HopStat `firestore:"per_hop_ms" json:"per_hop_ms"`
	// Histograms holds the raw latency bucket counts so percentiles are read
	// from merged histograms, never averaged, and so an api restart mid-run
	// resumes instead of starting over.
	Histograms map[string][]int64 `firestore:"histograms" json:"-"`
	MsgsTotal  int64              `firestore:"msgs_total" json:"-"`
	RecallSum  float64            `firestore:"recall_sum" json:"-"`
	RecallN    int                `firestore:"recall_n" json:"-"`
	FirstPub   string             `firestore:"first_published" json:"-"`
	LastDeliv  string             `firestore:"last_delivered" json:"-"`
}

type HopStat struct {
	P50 float64 `firestore:"p50" json:"p50"`
	P95 float64 `firestore:"p95" json:"p95"`
	P99 float64 `firestore:"p99" json:"p99"`
}

type Run struct {
	ID         string     `firestore:"-" json:"id"`
	Config     RunConfig  `firestore:"config" json:"config"`
	Status     string     `firestore:"status" json:"status"`
	StartedAt  time.Time  `firestore:"started_at" json:"started_at"`
	FinishedAt *time.Time `firestore:"finished_at" json:"finished_at"`
	Results    RunResults `firestore:"results" json:"results"`
}

// Store is implemented by Firestore (production, emulator) and Mem (tests).
// Errors other than ErrNotFound and ErrExists are treated as transient.
type Store interface {
	GetUser(ctx context.Context, uid string) (User, error)
	PutUser(ctx context.Context, uid string, u User) error

	CreateSubscription(ctx context.Context, s Subscription) error
	GetSubscription(ctx context.Context, id string) (Subscription, error)
	ListSubscriptions(ctx context.Context, ownerUID string) ([]Subscription, error)
	// ListSubscriptionsByKind lists every subscription of kind (migrations).
	ListSubscriptionsByKind(ctx context.Context, kind string) ([]Subscription, error)
	UpdateSubscription(ctx context.Context, s Subscription) error
	DeleteSubscription(ctx context.Context, id string) error

	// CreateDelivery returns ErrExists if the document is already there.
	CreateDelivery(ctx context.Context, d Delivery) error
	GetDelivery(ctx context.Context, id string) (Delivery, error)
	// RefreshDelivery overwrites an existing Delivery's score, threshold,
	// contributions, below_bar, index_version, route, hops and event;
	// ErrNotFound if it is not there.
	RefreshDelivery(ctx context.Context, d Delivery) error
	// AlertOwners are the profiles holding an email-ingest token: the
	// owners whose LinkedIn alerts reach Wavelength.
	AlertOwners(ctx context.Context) ([]Profile, error)
	// CreateSighting writes a baseline_sightings doc once (ErrExists after).
	CreateSighting(ctx context.Context, s Sighting) error
	// EventFirstSeen is when a sweep first had events/{id} (zero if never).
	EventFirstSeen(ctx context.Context, eventID string) (EventSeen, error)
	// OpenTwinByURL reports an events/{id} doc other than exceptID, not
	// closed, whose url is url: the same posting under another event_id.
	OpenTwinByURL(ctx context.Context, url, exceptID string) (bool, error)
	// DeleteSightings removes uid's baseline_sightings (DELETE /profile).
	DeleteSightings(ctx context.Context, uid string) error
	// ListSightings returns uid's baseline_sightings (inbox item sightings).
	ListSightings(ctx context.Context, uid string) ([]Sighting, error)
	// PutLabel writes the owner's label for a job (one per job, replaced);
	// ListLabels and DeleteLabels read and remove all of uid's (DELETE
	// /profile).
	PutLabel(ctx context.Context, l Label) error
	ListLabels(ctx context.Context, uid string) ([]Label, error)
	DeleteLabels(ctx context.Context, uid string) error
	ListDeliveries(ctx context.Context, subID string, limit int) ([]Delivery, error)
	SetFeedback(ctx context.Context, id string, value int) error
	// SetRequirementFit stores a delivery's requirement fit, computed when
	// the inbox first shows it (fill deliveries skip it, JR-41).
	SetRequirementFit(ctx context.Context, id string, fit []RequirementFit) error
	// DeleteDeliveries removes a subscription's deliveries; a non-empty owner
	// limits it to deliveries with that owner_uid.
	DeleteDeliveries(ctx context.Context, subID, owner string) (int, error)
	// ListDeliveriesSince returns a subscription's deliveries whose
	// hops.delivered (RFC3339Nano, UTC) is at or after since.
	ListDeliveriesSince(ctx context.Context, subID, since string) ([]Delivery, error)
	// CloseEvent sets closed_at on every delivery and application for the
	// event that does not have one yet.
	CloseEvent(ctx context.Context, eventID string, at time.Time) error
	// ReopenEvent clears closed_at on the deliveries and applications of
	// eventID: a close is reversible (an 'opened' for a closed id).
	ReopenEvent(ctx context.Context, eventID string) error
	// RefreshEvent sets the posted date and company on every delivery of
	// eventID (a "refreshed" job: same ad, card fixed).
	RefreshEvent(ctx context.Context, eventID, publishedAt, company string) error

	PutEvent(ctx context.Context, e Event) error
	ListEvents(ctx context.Context, since time.Time) ([]Event, error)
	// EventHops returns the pipeline stamps of the events in ids that have
	// any (a missing doc or one archived before hops were kept is left out).
	EventHops(ctx context.Context, ids []string) (map[string]Hops, error)

	GetProfile(ctx context.Context, uid string) (Profile, error)
	// ProfileByCalendarToken finds the profile whose calendar_token_hash is hash.
	ProfileByCalendarToken(ctx context.Context, hash string) (Profile, error)
	// ProfileByEmailIngestToken finds the profile whose email_ingest_token_hash is hash.
	ProfileByEmailIngestToken(ctx context.Context, hash string) (Profile, error)
	// ProfilesByEmailAddress lists up to two profiles with a keyless Gmail
	// account at address (lower case): more than one is refused by callers.
	ProfilesByEmailAddress(ctx context.Context, address string) ([]Profile, error)
	// ClaimEmailAddress makes uid the one owner of address
	// (email_addresses/{address}) as of at, in a transaction: ErrExists when
	// another uid holds it; a no-op when uid already does.
	ClaimEmailAddress(ctx context.Context, address, uid string, at time.Time) error
	// EmailAddressClaim is address's claim; ErrNotFound when none.
	EmailAddressClaim(ctx context.Context, address string) (EmailClaim, error)
	// ProfilesWithEmailAccounts lists profiles with any Gmail account (the
	// start-up claim backfill).
	ProfilesWithEmailAccounts(ctx context.Context) ([]Profile, error)
	// ReleaseEmailAddress drops uid's claim on address; another uid's claim
	// is left alone.
	ReleaseEmailAddress(ctx context.Context, address, uid string) error
	// EmailAddressOwner is the uid holding address; ErrNotFound when none.
	EmailAddressOwner(ctx context.Context, address string) (string, error)
	// WatchCompany adds (on) or removes uid in companies/{id}.watched_by.
	// With a name, a watch creates a company ingest never seeded (name,
	// watched_by, watched_at); an existing company keeps its own fields.
	// Without one, ErrNotFound if the company is unknown. Unwatching a
	// missing company is a no-op.
	WatchCompany(ctx context.Context, companyID, name, uid string, on bool) error
	// RegisterBoard records a company's ATS board (from a captured
	// posting) so ingest sweeps it; a company that already has a board, or
	// a name, keeps it.
	RegisterBoard(ctx context.Context, companyID, name, atsType, slug string) error
	// CompanyOnOwnersJob returns the company name on one of uid's
	// applications, or a delivery on subID, whose company id is companyID;
	// ErrNotFound if none.
	CompanyOnOwnersJob(ctx context.Context, uid, subID, companyID string) (string, error)
	// PutDevice stores an FCM token at profiles/{uid}/devices/{DeviceID};
	// ListDevices returns the tokens; DeleteDevice and DeleteDevices remove.
	PutDevice(ctx context.Context, uid, token string, at time.Time) error
	ListDevices(ctx context.Context, uid string) ([]string, error)
	DeleteDevice(ctx context.Context, uid, token string) error
	DeleteDevices(ctx context.Context, uid string) error
	// CreatePushMarker records push_sent/{uid}__{key}; ErrExists if it was
	// already sent. DeletePushMarkers removes a user's markers.
	CreatePushMarker(ctx context.Context, uid, key string, at time.Time) error
	DeletePushMarkers(ctx context.Context, uid string) error
	// ListApplicationsInState lists applications of every user in state.
	ListApplicationsInState(ctx context.Context, state string) ([]Application, error)
	// WatchedCompanies lists the ids of companies whose watched_by has uid.
	WatchedCompanies(ctx context.Context, uid string) ([]string, error)
	// UnwatchAll removes uid from every company it watches.
	UnwatchAll(ctx context.Context, uid string) error
	PutProfile(ctx context.Context, p Profile) error
	DeleteProfile(ctx context.Context, uid string) error
	// TouchProfile sets last_active_at only, and returns ErrNotFound (never
	// creating the document) if the profile is gone.
	TouchProfile(ctx context.Context, uid string, at time.Time) error
	// ListInactiveProfiles returns uids whose last_active_at is before t.
	ListInactiveProfiles(ctx context.Context, before time.Time) ([]string, error)

	GetApplication(ctx context.Context, id string) (Application, error)
	PutApplication(ctx context.Context, a Application) error
	ListApplications(ctx context.Context, uid string) ([]Application, error)
	DeleteApplications(ctx context.Context, uid string) error

	// CreateTailoring returns ErrExists if the document is already there.
	CreateTailoring(ctx context.Context, t Tailoring) error
	GetTailoring(ctx context.Context, id string) (Tailoring, error)
	// ClaimTailoringHeal marks the tailoring's heal as asked for, in a transaction: true for the first caller only,
	// false when it was already marked or the doc is gone.
	ClaimTailoringHeal(ctx context.Context, id string, at time.Time) (bool, error)
	DeleteTailorings(ctx context.Context, uid string) error
	// SetCover writes only uid, event_id and cover, creating the document if
	// absent, so the tailor service's fields are never overwritten.
	SetCover(ctx context.Context, uid, eventID string, note CoverNote) error

	CreateRun(ctx context.Context, r Run) error
	GetRun(ctx context.Context, id string) (Run, error)
	ListRuns(ctx context.Context, limit int) ([]Run, error)
	PutRun(ctx context.Context, r Run) error
}
