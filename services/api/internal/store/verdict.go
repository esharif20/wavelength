package store

// Stated is one requirement an ad states, as ingest tags it
// (services/ingest/internal/reqs).
type Stated struct {
	Kind      string `firestore:"kind" json:"kind"`
	Value     string `firestore:"value" json:"value"`
	Subject   string `firestore:"subject,omitempty" json:"subject,omitempty"`
	Essential bool   `firestore:"essential" json:"essential"`
	Quote     string `firestore:"quote" json:"quote"`
}

// Check is one stated requirement held against the owner's facts: status
// met|unmet|unknown.
type Check struct {
	Stated
	Status string `firestore:"status" json:"status"`
}

// Eligibility is a job's band (eligible|have_a_chance|blocked|not_checked),
// every check behind it, and the check that blocks it (nil unless the band
// is blocked).
type Eligibility struct {
	Band    string  `firestore:"band" json:"band"`
	Checks  []Check `firestore:"checks,omitempty" json:"checks,omitempty"`
	Blocker *Check  `firestore:"blocker,omitempty" json:"blocker,omitempty"`
}

// Verdict is the one verdict (JR-59, services/api/internal/verdict) a job
// got for a profile.
type Verdict struct {
	Show bool `firestore:"show" json:"show"`
	// Reason names what hid it: a rule, "interest", "avoid" or
	// "eligibility"; "" when shown.
	Reason string `firestore:"reason,omitempty" json:"reason,omitempty"`
	// Avoided is the avoid phrase that hid it.
	Avoided     string      `firestore:"avoided,omitempty" json:"avoided,omitempty"`
	Eligibility Eligibility `firestore:"eligibility" json:"eligibility"`
	// Learn lists the job's skills the owner wants to learn ("uses Rust,
	// which you want to learn"). It never changes Show.
	Learn     []string `firestore:"learn,omitempty" json:"learn,omitempty"`
	PayStated bool     `firestore:"pay_stated" json:"pay_stated"`
}
