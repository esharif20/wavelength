package store

import (
	"crypto/sha256"
	"encoding/hex"
	"time"
)

// Bullet is one CV bullet. ID is the first 12 hex of sha1(normalised text),
// computed by tailor /parse.
type Bullet struct {
	ID      string `firestore:"id" json:"id"`
	Section string `firestore:"section" json:"section"`
	Text    string `firestore:"text" json:"text"`
}

// Profile is profiles/{uid}: the Job Radar owner's parsed CV and dials.
type Profile struct {
	UID             string             `firestore:"-" json:"uid"`
	RadarID         string             `firestore:"radar_id" json:"radar_id"`
	Skills          []string           `firestore:"skills" json:"skills"`
	Seniority       string             `firestore:"seniority" json:"seniority"`
	Locations       []string           `firestore:"locations" json:"locations"`
	VisaNeeded      bool               `firestore:"visa_needed" json:"visa_needed"`
	RemoteOK        bool               `firestore:"remote_ok" json:"remote_ok"`
	TargetRole      string             `firestore:"target_role" json:"target_role"`
	TargetVectorURI string             `firestore:"target_vector_uri" json:"-"`
	Stretch         float64            `firestore:"stretch" json:"stretch"`
	Weights         map[string]float64 `firestore:"weights" json:"weights"`
	Threshold       float64            `firestore:"threshold" json:"threshold"`
	// PickK is "how picky": the profile's bar is the score of its k-th best
	// job of the last 30 days (0: core.DefaultProfilePickK). core.ManualBar
	// means Threshold was set by hand and is kept.
	PickK        int       `firestore:"pick_k,omitempty" json:"pick_k"`
	DailyCap     int       `firestore:"daily_cap" json:"daily_cap"`
	SubID        string    `firestore:"sub_id" json:"sub_id"`
	Bullets      []Bullet  `firestore:"bullets" json:"bullets"`
	CVURI        string    `firestore:"cv_uri" json:"-"`
	LastActiveAt time.Time `firestore:"last_active_at" json:"last_active_at"`
	// Status is "pending" from the first write of an upload until it
	// finishes, so expiry and DELETE can always find a half-done upload, and
	// "deleting" once a DELETE has started.
	Status string `firestore:"status" json:"status"`
	// CalendarTokenHash is sha256(hex) of the secret in the owner's calendar
	// URL; the secret itself is never stored, so a leaked doc gives no feed.
	CalendarTokenHash string `firestore:"calendar_token_hash,omitempty" json:"-"`
	// CalendarFetchedAt is when a calendar app last read the feed (to the
	// hour); GET /profile shows it as calendar_last_fetched_at.
	CalendarFetchedAt *time.Time `firestore:"calendar_fetched_at,omitempty" json:"-"`
	// EmailIngestTokenHash is sha256(hex) of the secret the owner's Gmail
	// script sends to POST /jobs/email (JR-34); stored like the calendar's.
	EmailIngestTokenHash string `firestore:"email_ingest_token_hash,omitempty" json:"-"`
	// EmailAccounts are the owner's Gmail accounts (JR-70, at most
	// MaxEmailAccounts), each with its own token. The first one minted after
	// JR-34 absorbs the single legacy token above, which is then cleared.
	EmailAccounts []EmailAccount `firestore:"email_accounts,omitempty" json:"-"`
	// EmailIngestTokenHashes mirrors EmailAccounts[].TokenHash so a token
	// is found with one array-contains query.
	EmailIngestTokenHashes []string `firestore:"email_ingest_token_hashes,omitempty" json:"-"`
	// EmailIngestAddresses mirrors EmailAccounts[].Address (lower case) so
	// a keyless script's verified email finds its profile in one query.
	EmailIngestAddresses []string `firestore:"email_ingest_addresses,omitempty" json:"-"`
	// EmailIngestOn is set while any account holds a token: Firestore cannot
	// query "array is not empty", and AlertOwners needs exactly that.
	EmailIngestOn bool `firestore:"email_ingest_on,omitempty" json:"-"`
	// Rules live on the profile subscription; reads copy them here.
	Rules *Rules `firestore:"-" json:"rules,omitempty"`
	// OwnSpokes live on the profile subscription too; reads copy them here.
	OwnSpokes []Spoke `firestore:"-" json:"own_spokes"`
	// FillStats is what the last inbox fill (JR-41) found: the UI shows the
	// funnel on a first run.
	FillStats *FillStats `firestore:"fill_stats,omitempty" json:"fill_stats,omitempty"`
	// Cover is the owner's cover letter routine (JR-52): private like the
	// CV, read only through GET /profile/cover, never logged.
	Cover *CoverKit `firestore:"cover,omitempty" json:"-"`
	// Facts are what the owner told us about their eligibility (JR-60):
	// asked, never inferred, private like the CV (GET/PUT
	// /profile/facts only), never logged, deleted with the profile.
	Facts *Facts `firestore:"facts,omitempty" json:"-"`
	// Avoid are phrases of jobs the owner does not want (JR-59): a job
	// near one is hidden, tech title or not. Not spokes: never steered,
	// never on the radar. Phrase holds the label's vector.
	Avoid []Spoke `firestore:"avoid,omitempty" json:"avoid"`
	// Learn are skills (skill-list names) the owner wants to learn: a
	// badge on jobs that use them, never a claim that the owner has them.
	Learn []string `firestore:"learn,omitempty" json:"learn"`
}

// Facts are the owner's answers that a job's stated must-haves are checked
// against. A nil slice or pointer is unanswered, and an unanswered fact
// never blocks a job.
type Facts struct {
	DegreeLevel   string `firestore:"degree_level,omitempty" json:"degree_level,omitempty"` // bachelor|master|phd
	DegreeSubject string `firestore:"degree_subject,omitempty" json:"degree_subject,omitempty"`
	DegreeClass   string `firestore:"degree_class,omitempty" json:"degree_class,omitempty"` // first|2:1|2:2
	GradYear      int    `firestore:"grad_year,omitempty" json:"grad_year,omitempty"`
	// RightToWork lists country codes ("gb") the owner may work in
	// without sponsorship.
	RightToWork      []string `firestore:"right_to_work" json:"right_to_work"`
	NeedsSponsorship *bool    `firestore:"needs_sponsorship,omitempty" json:"needs_sponsorship"`
	Nationalities    []string `firestore:"nationalities" json:"nationalities"` // british|eu|us
	Clearances       []string `firestore:"clearances" json:"clearances"`       // sc|dv|bpss|ctc|ts
	Languages        []string `firestore:"languages" json:"languages"`         // lower case
	YearsExperience  *int     `firestore:"years_experience,omitempty" json:"years_experience"`
}

// FillStats counts one inbox fill: open archived jobs posted within 30 days
// (or undated) with a real title, those passing the hard rules, those at or
// above the bar, and those delivered. TooOld and JunkTitle count what was
// left out before Open; StretchIgnored says a stretch was set with no
// target role, so it had no effect.
type FillStats struct {
	TooOld         int  `firestore:"too_old" json:"too_old"`
	JunkTitle      int  `firestore:"junk_title" json:"junk_title"`
	StretchIgnored bool `firestore:"stretch_ignored" json:"stretch_ignored"`
	Open           int  `firestore:"open" json:"open"`
	PassedRules    int  `firestore:"passed_rules" json:"passed_rules"`
	AboveBar       int  `firestore:"above_bar" json:"above_bar"`
	Picked         int  `firestore:"picked" json:"picked"`
	// Gated passed the hard rules but was near none of the positively
	// weighted own spokes and had no tech title (JR-58).
	Gated int `firestore:"gated" json:"gated"`
	// Avoided passed the rules but was near an avoid phrase (JR-59): the
	// "hidden by your avoid list (N)" fold.
	Avoided int `firestore:"avoided" json:"avoided"`
	// ByRoleType counts open, recent, real-titled jobs per role type before
	// any rule (JR-51), so the owner sees what an allow-list would keep.
	ByRoleType map[string]int `firestore:"by_role_type,omitempty" json:"by_role_type,omitempty"`
	At         time.Time      `firestore:"at" json:"at"`
}

const ProfileDeleting = "deleting"

// Application is applications/{uid}__{event_id}.
type Application struct {
	ID            string     `firestore:"-" json:"id"`
	UID           string     `firestore:"uid" json:"uid"`
	EventID       string     `firestore:"event_id" json:"event_id"`
	State         string     `firestore:"state" json:"state"`
	SkipReason    *string    `firestore:"skip_reason" json:"skip_reason"`
	ShortlistedAt *time.Time `firestore:"shortlisted_at" json:"shortlisted_at"`
	AppliedAt     *time.Time `firestore:"applied_at" json:"applied_at"`
	ClosesAt      *time.Time `firestore:"closes_at" json:"closes_at"`
	UpdatedAt     time.Time  `firestore:"updated_at" json:"updated_at"`
	// Event is the job as the owner saw it, copied in when the application
	// is created, so the apply queue needs no second read.
	Event    DeliveryEvent `firestore:"event" json:"event"`
	ClosedAt *time.Time    `firestore:"closed_at,omitempty" json:"closed_at,omitempty"`
	// TailorRequested marks that tailor.requests was published, so a second
	// shortlist does not publish again.
	TailorRequested bool `firestore:"tailor_requested" json:"-"`
	// Outcome is "offer" or "rejected", set only when the owner confirms a
	// proposal from email (JR-70); never automatic.
	Outcome *string `firestore:"outcome,omitempty" json:"outcome"`
	// Mail is what the latest recruiting email said about this application.
	Mail *MailNote `firestore:"mail,omitempty" json:"mail"`
	// FromEmail marks an application created from an email, not a job card.
	FromEmail bool `firestore:"from_email,omitempty" json:"from_email,omitempty"`
	// Calendar holds the events the Gmail script wrote for this
	// application, keyed by kind (assessment|interview).
	Calendar map[string]CalendarEntry `firestore:"calendar,omitempty" json:"-"`
}

// CalendarEntry is one event the calendar-writer account's script made.
type CalendarEntry struct {
	EventID   string    `firestore:"event_id" json:"event_id"`
	Version   string    `firestore:"version" json:"version"`
	WrittenBy string    `firestore:"written_by" json:"written_by"`
	WrittenAt time.Time `firestore:"written_at" json:"written_at"`
	Deleted   bool      `firestore:"deleted,omitempty" json:"deleted,omitempty"`
}

// MailNote is the part of a recruiting email that is kept: extracted
// fields and one quoted sentence, never the text.
type MailNote struct {
	Label    string `firestore:"label" json:"label"`
	Sentence string `firestore:"sentence" json:"sentence"`
	Platform string `firestore:"platform,omitempty" json:"platform,omitempty"`
	// Deadline is resolved against the email's date; DeadlineFound false
	// means the mail named none we could read ("deadline not found").
	Deadline         *time.Time `firestore:"deadline,omitempty" json:"deadline"`
	DeadlineFound    bool       `firestore:"deadline_found" json:"deadline_found"`
	DeadlineSentence string     `firestore:"deadline_sentence,omitempty" json:"deadline_sentence,omitempty"`
	// EventStart is an interview's start time, when the mail gives one.
	EventStart *time.Time `firestore:"event_start,omitempty" json:"event_start"`
	// Link is shown with its host and never fetched.
	Link     string    `firestore:"link,omitempty" json:"link"`
	LinkHost string    `firestore:"link_host,omitempty" json:"link_host,omitempty"`
	At       time.Time `firestore:"at" json:"at"`
}

// UserDocID is {uid}__{event_id}, the id of applications and tailorings.
func UserDocID(uid, eventID string) string { return uid + "__" + eventID }

type Guard struct {
	OK        bool     `firestore:"ok" json:"ok"`
	NewTokens []string `firestore:"new_tokens" json:"new_tokens"`
	ClaimOK   bool     `firestore:"claim_ok" json:"claim_ok"`
	// Reasons say why a version was refused (the guard's, claim_check,
	// adds_facts, over_budget); a refused version's text is the original.
	Reasons []string `firestore:"reasons" json:"reasons"`
	// Unsupported is what the claim check found new, in its own words (e2e-live #8).
	Unsupported []string `firestore:"unsupported,omitempty" json:"unsupported,omitempty"`
}

type Rung struct {
	Text      string  `firestore:"text" json:"text"`
	Why       string  `firestore:"why" json:"why"`
	AddsFacts bool    `firestore:"adds_facts" json:"adds_facts"`
	Guard     Guard   `firestore:"guard" json:"guard"`
	Fit       float64 `firestore:"fit" json:"fit"`
	// Addresses are indexes into Tailoring.Requirements this version speaks to.
	Addresses []int `firestore:"addresses" json:"addresses"`
	// Alternatives are this rung's candidates that passed every check, best fit
	// first; the rung's own text is the first. Empty on rung 0 and refused rungs.
	Alternatives []Rung `firestore:"alternatives,omitempty" json:"alternatives,omitempty"`
	// DrawsOn is the CV bullet this version is closest to (JR-68b); BulletID
	// is null when none is close enough.
	DrawsOn *DrawsOn `firestore:"draws_on,omitempty" json:"draws_on,omitempty"`
	// Cover is this version's cosine to each requirement (Tailor v2: the match
	// ring and the requirement meters), in Tailoring.Requirements order.
	Cover []float64 `firestore:"cover,omitempty" json:"cover,omitempty"`
}

type DrawsOn struct {
	BulletID *string `firestore:"bullet_id" json:"bullet_id"`
	Score    float64 `firestore:"score" json:"score"`
}

type TailoredBullet struct {
	BulletID    string `firestore:"bullet_id" json:"bullet_id"`
	Original    string `firestore:"original" json:"original"`
	Ladder      []Rung `firestore:"ladder" json:"ladder"`
	LinesBudget int    `firestore:"lines_budget" json:"lines_budget"`
}

// CoverDials are the sliders a cover note is generated with, each in [0,1].
type CoverDials struct {
	Warmth    float64 `firestore:"warmth" json:"warmth"`
	Technical float64 `firestore:"technical" json:"technical"`
	Length    float64 `firestore:"length" json:"length"`
}

// SentenceCheck is the claim check of one sentence of a cover note.
type SentenceCheck struct {
	Text        string   `firestore:"text" json:"text"`
	Supported   bool     `firestore:"supported" json:"supported"`
	Unsupported []string `firestore:"unsupported" json:"unsupported"`
}

// CoverNote is the last cover note generated for a tailoring.
type CoverNote struct {
	Text      string          `firestore:"text" json:"text"`
	Dials     CoverDials      `firestore:"dials" json:"dials"`
	Checks    []SentenceCheck `firestore:"checks" json:"checks"`
	Model     string          `firestore:"model" json:"model"`
	CreatedAt time.Time       `firestore:"created_at" json:"created_at"`
	// Letter is the frame around the body (Cover v2): the header (the owner's
	// name and contact, from their CV source), greeting, sign-off and checks.
	Letter *CoverLetter `firestore:"letter,omitempty" json:"letter,omitempty"`
}

// CoverLetter is the part of a cover letter made without a model.
type CoverLetter struct {
	Header     []string          `firestore:"header" json:"header"`
	Salutation string            `firestore:"salutation" json:"salutation"`
	SignOff    []string          `firestore:"sign_off" json:"sign_off"`
	Words      int               `firestore:"words" json:"words"`
	Lint       []string          `firestore:"lint" json:"lint"`
	Lengths    []CoverParaLength `firestore:"lengths,omitempty" json:"lengths,omitempty"`
	// FastDraft (cover v5): written on Cerebras after the day's letters ran out; the web marks it "Fast draft".
	FastDraft bool `firestore:"fast_draft,omitempty" json:"fast_draft,omitempty"`
}

// CoverParaLength is one body paragraph's word count against its range.
type CoverParaLength struct {
	Para  int    `firestore:"para" json:"para"`
	Name  string `firestore:"name" json:"name"`
	Words int    `firestore:"words" json:"words"`
	Min   int    `firestore:"min" json:"min"`
	Max   int    `firestore:"max" json:"max"`
	OK    bool   `firestore:"ok" json:"ok"`
}

// Tailoring is tailorings/{uid}__{event_id}, written by the tailor service.
type Tailoring struct {
	ID        string           `firestore:"-" json:"id"`
	UID       string           `firestore:"uid" json:"uid"`
	EventID   string           `firestore:"event_id" json:"event_id"`
	Model     string           `firestore:"model" json:"model"`
	Status    string           `firestore:"status" json:"status"`
	Bullets   []TailoredBullet `firestore:"bullets" json:"bullets"`
	CreatedAt time.Time        `firestore:"created_at" json:"created_at"`
	// Requirements are the job's, in the order Rung.Addresses refers to.
	Requirements []string `firestore:"requirements" json:"requirements"`
	// Reason says why status is failed (budget, job_missing, error).
	Reason string `firestore:"reason,omitempty" json:"reason,omitempty"`
	// JobFlags are what the posting guard stripped from the job text.
	JobFlags []string `firestore:"job_flags,omitempty" json:"job_flags,omitempty"`
	// Cover is written by the api after a cover note stream finishes.
	Cover *CoverNote `firestore:"cover,omitempty" json:"cover,omitempty"`
	// CVHash and JobHash identify the inputs, so a repeat request is skipped.
	CVHash  string `firestore:"cv_hash" json:"-"`
	JobHash string `firestore:"job_hash" json:"-"`
	// CoverageBase is each requirement's best cosine over the whole CV as
	// written (Tailor v2: the match ring's "before").
	CoverageBase []float64 `firestore:"coverage_base,omitempty" json:"coverage_base,omitempty"`
	// Progress is where a pending tailoring is (Tailor v2: honest, live
	// progress instead of a blind wait). Absent once it is ready.
	Progress *TailorProgress `firestore:"progress,omitempty" json:"progress,omitempty"`
	// HealAttemptedAt is when the api asked tailor to rebuild this ready tailoring for having no requirements
	// (ClaimTailoringHeal): once per doc, so an ad that yields none is not re-asked on every open.
	HealAttemptedAt *time.Time `firestore:"heal_attempted_at,omitempty" json:"-"`
}

// TailorProgress is a pending tailoring's stage: writing (Done of Total
// bullets written, Written their ids), checking, measuring.
type TailorProgress struct {
	Stage   string   `firestore:"stage" json:"stage"`
	Done    int      `firestore:"done" json:"done"`
	Total   int      `firestore:"total" json:"total"`
	Written []string `firestore:"written,omitempty" json:"written,omitempty"`
}

// DeviceID is a device doc's id: a hash, so the token is not in the path.
func DeviceID(token string) string {
	h := sha256.Sum256([]byte(token))
	return hex.EncodeToString(h[:16])
}

// CoverKit is the owner's saved cover letter prompt, an example letter and
// the Google Docs template id they copy letters into.
type CoverKit struct {
	Prompt      string `firestore:"prompt" json:"prompt"`
	Example     string `firestore:"example" json:"example"`
	DocTemplate string `firestore:"doc_template" json:"doc_template"`
	// ExampleFile names the uploaded file the example came from (kept at
	// private/{uid}/cover_example.{ext}); empty when it was typed.
	ExampleFile string `firestore:"example_file,omitempty" json:"example_file,omitempty"`
}

// MaxEmailAccounts is how many Gmail accounts one profile may connect.
const MaxEmailAccounts = 3

// EmailAccount is one connected Gmail account. The label is the owner's own
// name for it ("uni", "personal"); we never learn the address.
type EmailAccount struct {
	ID        string `firestore:"id" json:"id"`
	Label     string `firestore:"label" json:"label"`
	TokenHash string `firestore:"token_hash" json:"-"`
	// Address is the Gmail address of a keyless account: the script's Google
	// ID token must carry it, verified. Empty for a token account.
	Address        string     `firestore:"address,omitempty" json:"address,omitempty"`
	CreatedAt      time.Time  `firestore:"created_at" json:"created_at"`
	LastReceivedAt *time.Time `firestore:"last_received_at,omitempty" json:"last_received_at"`
	// Calendar marks the one account whose script creates calendar events.
	Calendar bool `firestore:"calendar" json:"calendar"`
	// LastWrittenAt is when that script last wrote a calendar event.
	LastWrittenAt *time.Time `firestore:"last_written_at,omitempty" json:"last_written_at"`
	// DryRun counts what the rules made of mail posted with the dry-run
	// header: nothing else is kept from those posts.
	DryRun *MailCounts `firestore:"dry_run,omitempty" json:"dry_run,omitempty"`
	// Live: the owner pressed "Start reading", so this account's dry-run
	// posts are read like live ones. Copies set up in counting mode then
	// go live without anyone editing their Script Properties.
	Live bool `firestore:"live,omitempty" json:"live,omitempty"`
	// BoundAud is the OAuth client (the ID token's aud) of the one script
	// copy the owner approved for a keyless account; empty until paired.
	// Never sent to the page.
	BoundAud string `firestore:"bound_aud,omitempty" json:"-"`
	// PairedAt is when the owner approved that script.
	PairedAt *time.Time `firestore:"paired_at,omitempty" json:"paired_at,omitempty"`
	// RepairUntil: a paired account takes a new pair ask only before this,
	// a window the owner opens with Re-pair.
	RepairUntil *time.Time `firestore:"repair_until,omitempty" json:"repair_until,omitempty"`
	// Pairing is a script waiting for the owner to enter its code.
	Pairing *Pairing `firestore:"pairing,omitempty" json:"pairing,omitempty"`
	// PairAsks counts pair requests since PairWindow (at most 5 per 15 min).
	PairAsks   int       `firestore:"pair_asks,omitempty" json:"-"`
	PairWindow time.Time `firestore:"pair_window,omitempty" json:"-"`
}

// EmailClaim is email_addresses/{address}: the one profile that may use the
// address, since At.
type EmailClaim struct {
	UID string    `firestore:"uid"`
	At  time.Time `firestore:"at"`
}

// Pairing is a pending script: its aud and a hash of the code it logged.
// The page sees only when it expires.
type Pairing struct {
	Aud       string    `firestore:"aud" json:"-"`
	CodeHash  string    `firestore:"code_hash" json:"-"`
	ExpiresAt time.Time `firestore:"expires_at" json:"expires_at"`
	// Fingerprint names the asking script (googleid.Fingerprint of its
	// aud); its setup log shows the same, so the owner can tell it is theirs.
	Fingerprint string `firestore:"fingerprint" json:"fingerprint"`
	Tries       int    `firestore:"tries" json:"-"`
}

// MailCounts tallies recruiting mail by how it was (or would be) settled.
type MailCounts struct {
	Received int `firestore:"received" json:"received"`
	// ByRules is the mail the rules settled without a model.
	ByRules int `firestore:"by_rules" json:"by_rules"`
	// NeedsModel is the mail only the model could settle.
	NeedsModel int `firestore:"needs_model" json:"needs_model"`
	// ByLabel counts rule outcomes per label ("applied", "assessment", ...).
	ByLabel  map[string]int `firestore:"by_label" json:"by_label"`
	Since    time.Time      `firestore:"since" json:"since"`
	LatestAt time.Time      `firestore:"latest_at" json:"latest_at"`
}
