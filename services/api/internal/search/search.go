package search

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/esharif20/wavelength/libs/go/skills"
	"log/slog"
	"maps"
	"math"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/esharif20/wavelength/libs/go/jobclass"
	"github.com/esharif20/wavelength/services/api/internal/blob"
	"github.com/esharif20/wavelength/services/api/internal/core"
	"github.com/esharif20/wavelength/services/api/internal/steer"
	"github.com/esharif20/wavelength/services/api/internal/store"
	"github.com/esharif20/wavelength/services/api/internal/vec"
	"github.com/esharif20/wavelength/services/api/internal/verdict"
)

// View is the owner's profile as the matcher sees it: the steered profile
// subscription vector, its bar and rules, plus the CV bullets and their
// vectors for skill coverage.
type View struct {
	Profile    store.Profile
	Sub        store.Subscription
	Vector     []float64
	BulletVecs [][]float64
	// Base is the unsteered profile vector and Set the curated Concepts
	// plus the profile's own spokes (JR-49): the dots are taken against them.
	Base []float64
	Set  *steer.Set

	skills *skills.Taxonomy
}

// EvidenceBullets are the vectors and ids of the profile's bullets that
// count as evidence (core.Evidence): those naming a tech skill, in any
// section. Measured on a fictional profile (JR-67): with every bullet, the
// degree line matched almost every posting and pulled community and
// design-consultant roles up; leaving out the Education section instead
// let the barista and presentation bullets pull in bar and support roles.
// A bullet that names a skill is evidence wherever it sits. Nil when the
// vectors do not line up with the bullets.
func (v View) EvidenceBullets() ([][]float64, []string) {
	if len(v.BulletVecs) == 0 || len(v.BulletVecs) != len(v.Profile.Bullets) {
		return nil, nil
	}
	var vs [][]float64
	var ids []string
	for i, b := range v.Profile.Bullets {
		if v.skills != nil && len(v.skills.Extract([]string{b.Text})) == 0 {
			continue
		}
		vs, ids = append(vs, v.BulletVecs[i]), append(ids, b.ID)
	}
	return vs, ids
}

// Profiles loads Views. Keys mirror core's: subs/{id}/base.f32 and
// private/{uid}/bullets.f32 (one row per bullet, in profile order).
type Profiles struct {
	Store    store.Store
	Blob     blob.Store
	Concepts *steer.Set
	// Skills picks the CV bullets that count as evidence (EvidenceBullets);
	// nil counts every bullet.
	Skills *skills.Taxonomy

	// bases caches each subscription's base vector by id and index
	// version: every write of the base (putProfileSub) moves the version,
	// so a stale vector is never read, and a search skips a blob read.
	mu    sync.Mutex
	bases map[string]cachedBase
}

type cachedBase struct {
	version int
	vec     []float64
}

// base is sub's base vector, from the cache when sub's version matches.
func (p *Profiles) base(ctx context.Context, sub store.Subscription) ([]float64, error) {
	p.mu.Lock()
	c, ok := p.bases[sub.ID]
	p.mu.Unlock()
	if ok && c.version == sub.IndexVersion {
		return c.vec, nil
	}
	rows, err := p.vectors(ctx, "subs/"+sub.ID+"/base.f32")
	if err != nil {
		return nil, err
	}
	if len(rows) != 1 {
		return nil, fmt.Errorf("profile base vector: %d rows", len(rows))
	}
	p.mu.Lock()
	if p.bases == nil {
		p.bases = map[string]cachedBase{}
	}
	p.bases[sub.ID] = cachedBase{version: sub.IndexVersion, vec: rows[0]}
	p.mu.Unlock()
	return rows[0], nil
}

func notFound(msg string) error { return &core.Error{Code: "not_found", Message: msg} }

// viewCache holds the views one request loaded (WithViewCache).
type viewCache struct {
	mu sync.Mutex
	m  map[string]View
}

type viewCacheKey struct{}

// WithViewCache makes Load answer a uid it already loaded in ctx from
// memory. One GET /inbox loaded the view three times (verdicts, live
// scores, dots), 2 Firestore and 2 GCS reads each, 200-600 ms per load
// (lag.md R1). Scope it to one request: a save must be seen by the next.
func WithViewCache(ctx context.Context) context.Context {
	return context.WithValue(ctx, viewCacheKey{}, &viewCache{m: map[string]View{}})
}

func (p *Profiles) Load(ctx context.Context, uid string) (View, error) {
	c, _ := ctx.Value(viewCacheKey{}).(*viewCache)
	if c == nil {
		return p.load(ctx, uid)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if v, ok := c.m[uid]; ok {
		return v, nil
	}
	v, err := p.load(ctx, uid)
	if err == nil {
		c.m[uid] = v
	}
	return v, err
}

func (p *Profiles) load(ctx context.Context, uid string) (View, error) {
	// The bullet vectors depend on nothing read below: fetched alongside.
	type bullets struct {
		vs  [][]float64
		err error
	}
	bc := make(chan bullets, 1)
	go func() {
		vs, err := p.vectors(ctx, "private/"+uid+"/bullets.f32")
		bc <- bullets{vs, err}
	}()
	prof, err := p.Store.GetProfile(ctx, uid)
	if errors.Is(err, store.ErrNotFound) {
		return View{}, core.ErrNoProfile
	}
	if err != nil {
		return View{}, err
	}
	sub, err := p.Store.GetSubscription(ctx, prof.SubID)
	if errors.Is(err, store.ErrNotFound) {
		return View{}, notFound("profile has no subscription: upload the CV again")
	}
	if err != nil {
		return View{}, err
	}
	base, err := p.base(ctx, sub)
	if err != nil {
		return View{}, err
	}
	set := core.ConceptSet(p.Concepts, sub)
	v := View{Profile: prof, Sub: sub, Base: base, Set: set, Vector: base, skills: p.Skills}
	if set != nil {
		v.Vector, _ = set.Steer(base, sub.Weights)
	}
	b := <-bc
	if v.BulletVecs, err = b.vs, b.err; err != nil {
		return View{}, err
	}
	if len(v.BulletVecs) != len(prof.Bullets) {
		// Bullets changed without new vectors: coverage would pair the wrong
		// text and vector, so report none rather than wrong ones.
		v.BulletVecs = nil
	}
	return v, nil
}

func (p *Profiles) vectors(ctx context.Context, key string) ([][]float64, error) {
	b, _, err := p.Blob.Get(ctx, key)
	if errors.Is(err, blob.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return vec.DecodeF32(b, vec.Dim)
}

// Outcomes of a job for the owner.
const (
	OutcomeAbove   = "above_bar" // would be delivered
	OutcomeBelow   = "below_bar"
	OutcomeRemoved = "removed"
	OutcomeClosed  = "closed"
)

// Result is one job scored against a vector, with why it would or would
// not reach the owner.
type Result struct {
	EventID     string   `json:"event_id"`
	Title       string   `json:"title"`
	Company     Company  `json:"company"`
	URL         string   `json:"url"`
	PublishedAt string   `json:"published_at"`
	Skills      []string `json:"skills,omitempty"`
	Score       float64  `json:"score"`
	Bar         float64  `json:"bar"`
	// Gap is score minus bar: negative below the bar.
	Gap     float64 `json:"gap"`
	Outcome string  `json:"outcome"`
	Rule    string  `json:"rule,omitempty"`
	// Dots let the client re-rank on a drag without a request (JR-49).
	Dots *steer.EventDots `json:"dots,omitempty"`
	// Posted is recent, old or unknown against the search window, by the
	// posting's own date.
	Posted string `json:"posted,omitempty"`
	// MatchedSpoke is the own spoke adding most to the score (Why:
	// "matches your interest"), or empty.
	MatchedSpoke string `json:"matched_spoke,omitempty"`
	// Evidence is the CV bullets that match the job best (Why: "your
	// strongest evidence") and EvidenceScore their mean similarity, which
	// orders the top core.ReorderTop (JR-67).
	Evidence      []core.EvidenceBullet `json:"evidence,omitempty"`
	EvidenceScore float64               `json:"evidence_score,omitempty"`
	// Eligibility is the ad's stated must-haves against the owner's facts
	// (JR-60): a band, each check and its quoted sentence.
	Eligibility *verdict.Eligibility `json:"eligibility,omitempty"`
	// Verdict is the one verdict (JR-59) the job got: why it is hidden,
	// skills it uses that the owner wants to learn, whether pay is stated.
	Verdict *verdict.Verdict `json:"verdict,omitempty"`
	// Pay is the ad's stated pay, absent when it states none.
	Pay *Pay `json:"pay,omitempty"`
	// Matched is the query's role words found in the title. Results follow
	// the query (title words, then the vector), not Score, which is the
	// query steered by the dials, so this is why a lower score can lead.
	Matched []string `json:"matched,omitempty"`
	// OtherRole marks a job whose title names none of the query's role
	// (Plan.Role): listed after the role's jobs, never among them.
	OtherRole bool `json:"other_role,omitempty"`
	// TitleNear marks a job that is the role by its title's meaning, with
	// no word of the role in it (titlevec.go): listed after the role's
	// word matches.
	TitleNear bool `json:"title_near,omitempty"`
	// Level labels an unstated job shown under the Graduate or Junior chip
	// because its ad reads as entry level (level.go).
	Level string `json:"level,omitempty"`
}

// Judge scores one job against q with the owner's bar and rules. Rules
// are checked first, as in the matcher, so a removed job's score is shown
// but it is never "above".
func Judge(j Job, q []float64, bar float64, rules *store.Rules) Result {
	return judge(j, q, bar, verdict.WithGate(rules, nil))
}

// GateRules is rules as a gated profile applies them: the relevance gate
// replaces the field rule (JR-58), so an AI role at a consultancy, tagged
// non_tech or undecided, can still pass on its phrase.
func GateRules(rules *store.Rules, g *core.Gate) *store.Rules {
	if g == nil || rules == nil || len(rules.Fields) == 0 {
		return rules
	}
	r := *rules
	r.Fields = nil
	return &r
}

func judge(j Job, q []float64, bar float64, vj *verdict.Judge) Result {
	return judgeWith(j, q, bar, vj.Judge(j.VerdictJob()))
}

// judgeWith is judge with the job's verdict already made.
func judgeWith(j Job, q []float64, bar float64, v verdict.Verdict) Result {
	score := 0.0
	if len(j.Vector) == len(q) && len(q) > 0 {
		score = round(vec.Dot(j.Vector, q))
	}
	return judgeScored(&j, score, bar, v)
}

// judgeScored is judgeWith with the job's score already taken (scoreAll's,
// against the same query): the second dot product over every result was
// about 10 ms of each search (profile, 2026-12-05).
func judgeScored(j *Job, score, bar float64, v verdict.Verdict) Result {
	r := Result{EventID: j.EventID, Title: j.Title, Company: j.Company, URL: j.URL,
		PublishedAt: j.PublishedAt, Skills: j.Skills, Bar: bar, Score: score}
	r.Gap = round(r.Score - bar)
	r.Pay = j.Pay
	if r.Pay == nil && j.PayEstimate != nil {
		e := *j.PayEstimate
		e.Layer = "estimated" // whatever ingest wrote, it is not stated
		r.Pay = &e
	}
	r.Verdict, r.Eligibility = &v, &v.Eligibility
	switch {
	case j.Lifecycle == "closed":
		r.Outcome = OutcomeClosed
	case !v.Show:
		r.Outcome, r.Rule = OutcomeRemoved, v.Reason
	case r.Score >= bar:
		r.Outcome = OutcomeAbove
	default:
		r.Outcome = OutcomeBelow
	}
	return r
}

// VerdictJob is what verdict.Judge reads of an archived job.
func (j Job) VerdictJob() verdict.Job {
	return verdict.Job{Title: j.Title, Attrs: j.Attrs, Vector: j.Vector, Skills: j.Skills,
		Stated: j.Stated, PayStated: j.Pay != nil}
}

func round(x float64) float64 { return math.Round(x*1e4) / 1e4 }

// Embedder embeds query text (the embedder service).
type Embedder interface {
	Embed(ctx context.Context, texts []string) ([][]float64, error)
}

// Service answers POST /search.
type Service struct {
	// Hide is the eligibility kinds that hide (VERDICT_HIDE_KINDS).
	Hide     verdict.HideKinds
	Profiles *Profiles
	Archive  *Archive
	Embed    Embedder
	Concepts *steer.Set

	// JR-66: answers keyed by everything they depend on, and query vectors
	// by normalised text, so a repeated search neither rescans nor
	// re-embeds. Made on first use.
	cacheOnce sync.Once
	results   *lru[Response]
	vectors   *lru[[]float64]
	verdicts  *lru[*verdictMemo]

	// lex is the archive's lexicon at lexVersion (hybrid.go), rebuilt when
	// the archive moves.
	lexMu      sync.Mutex
	lex        *Lexicon
	lexVersion uint64

	// levels is what unstated ads' full text says about their level
	// (level.go); titles are the embedded job titles (titlevec.go).
	levels   levelTexts
	titles   titleVectors
	families roleFamilies

	// Remember, when set, keeps the search as a recent-search subscription
	// (core.RememberSearch). It runs after the answer, off the request.
	Remember func(ctx context.Context, uid, text string, w map[string]float64, base []float64) (string, error)
}

// Query is the POST /search body. Days is the posted-date window; All
// shows the jobs the profile's hard rules and junk-title rule remove.
type Query struct {
	Text    string             `json:"text"`
	Weights map[string]float64 `json:"weights"`
	Days    int                `json:"days"`
	All     bool               `json:"all"`
	// RoleTypes, when set, replaces the profile's role_types for this
	// query only (the search chips); an empty list allows every type.
	RoleTypes *[]string `json:"role_types"`
	// Sort is "" (best match first) or "pay": jobs stating pay first,
	// highest yearly amount first; the rest keep their match order after
	// them, labelled "pay not stated". Estimates are not sorted on unless
	// IncludeEstimates is set; then an estimate sorts by its upper bound
	// beside stated pay and keeps its "estimated" label.
	Sort             string `json:"sort,omitempty"`
	IncludeEstimates bool   `json:"include_estimates,omitempty"`
	// Drop and Confirm are chip kinds (Chip.Kind) the owner removed or
	// confirmed on the page: a dropped reading is ignored, a confirmed
	// guess filters hard.
	Drop    []string `json:"drop,omitempty"`
	Confirm []string `json:"confirm,omitempty"`
}

// MaxDays bounds how far back the market and pack routes read (one object
// list per day). Search reads RecentDays of arrivals instead.
const MaxDays = 14

// Response is the POST /search answer: every job posted within Days ranked
// by score, and open jobs posted earlier folded into Older. With All, it
// includes those that never reached the owner and why; without, Hidden
// counts what the rules removed.
type Response struct {
	Bar     float64  `json:"bar"`
	Days    int      `json:"days"`
	All     bool     `json:"all"`
	Results []Result `json:"results"`
	Older   []Result `json:"older"`
	Hidden  int      `json:"hidden"`
	// HiddenRole is how many of Hidden are of the query's role: the
	// matching jobs the rules hide, which "show" brings back.
	HiddenRole int `json:"hidden_role"`
	// SpokeIDs (curated then own) is the order of Dots.BD and every
	// result's dots.ed; Dots are the query's, before steering.
	SpokeIDs []string       `json:"spoke_ids"`
	Dots     *steer.SubDots `json:"dots,omitempty"`
	// IndexVersion is the archive version the answer was computed from;
	// Cached says it came from the results cache; TookMs is the server time.
	IndexVersion uint64 `json:"index_version"`
	Cached       bool   `json:"cached"`
	TookMs       int64  `json:"took_ms"`
	// SearchID names this search's recent-search subscription: GET
	// /search/{id}/new lists jobs that arrived for it since last looked.
	SearchID string `json:"search_id,omitempty"`
	// Blocked counts shown jobs whose ad states a must-have the owner's
	// facts contradict (JR-60); they stay listed until that kind's hiding
	// is switched on.
	Blocked int `json:"blocked"`
	// HiddenBy counts jobs hidden by the avoid list ("avoid") and by
	// switched-on eligibility kinds ("eligibility"), for the folds.
	HiddenBy map[string]int `json:"hidden_by,omitempty"`
	// Unrelated counts jobs in the window that passed the query's company
	// and place but not its role (Lexicon.Related). While the role chip is
	// a guess they are listed after the role's jobs (other_role) and this
	// counts those listed; once the owner confirms the chip they are left
	// out, even with All, and this counts them all.
	Unrelated int `json:"unrelated,omitempty"`
	// Stages is where the time went, for the Server-Timing header.
	Stages []Stage `json:"-"`
	// Read is how the query was read (hybrid.go): the corrected words the
	// page shows as "Searching for: ...", and the company and place it named.
	Read *Read `json:"read,omitempty"`
}

// Read is Plan as the page sees it.
type Read struct {
	// Shown is set only when a word was corrected, or the last one completed.
	Shown   string `json:"shown,omitempty"`
	Text    string `json:"text"`
	Company string `json:"company,omitempty"`
	City    string `json:"city,omitempty"`
	Country string `json:"country,omitempty"`
	Remote  bool   `json:"remote,omitempty"`
	// Mode is the work mode the query named: remote, hybrid or onsite.
	Mode string `json:"mode,omitempty"`
	// RoleType is the level the query named: it is allowed for this
	// search even when its chip is off, and the page lights the chip.
	RoleType string `json:"role_type,omitempty"`
	// RoleAlso are the synonym runs the role chip covers ("ml engineer"
	// for "ai engineer"), shown beside it.
	RoleAlso []string `json:"role_also,omitempty"`
	// RoleFamily is the learned role family the role phrase falls in
	// (families.go) and its commonest titles, when it is close to one.
	RoleFamily *FamilyRead `json:"role_family,omitempty"`
	// Emerging are role families new this week or growing fast, for the
	// page to offer under the box.
	Emerging []FamilyRead `json:"emerging,omitempty"`
	// Chips are every reading, applied or not; Note says when a guessed
	// filter was dropped because it left (almost) nothing.
	Chips []Chip `json:"chips,omitempty"`
	Note  string `json:"note,omitempty"`
}

// Stage is one step of a search and how long it took.
type Stage struct {
	Name string
	Ms   float64
}

// stageClock records the time since its last mark under each name.
type stageClock struct {
	last time.Time
	out  []Stage
}

func (c *stageClock) mark(name string) {
	now := time.Now()
	c.out = append(c.out, Stage{Name: name, Ms: float64(now.Sub(c.last).Microseconds()) / 1000})
	c.last = now
}

// FamilyRead is a role family as the page shows it: its name, commonest
// titles and open jobs.
type FamilyRead struct {
	Name string   `json:"name"`
	Top  []string `json:"top,omitempty"`
	Jobs int      `json:"jobs"`
}

// familyMatch is how close, as a cosine, the role phrase must be to a
// family's centroid to be read as that family. Live (2026-12-05): ai
// engineer .967, product manager .966, quant researcher .929, data
// analyst .919; llm engineer fell in an engineering-services family at
// .839.
const familyMatch = 0.9

// emergingShown is how many emerging families a read lists.
const emergingShown = 5

// familyRead adds the role's family and the emerging families to r.
func (s *Service) familyRead(r *Read, role []float64) {
	if f, cos, ok := s.families.nearest(role); ok && cos >= familyMatch {
		r.RoleFamily = &FamilyRead{Name: f.Name, Top: f.Top, Jobs: f.Size()}
	}
	for _, f := range s.families.emerging() {
		if len(r.Emerging) == emergingShown {
			break
		}
		r.Emerging = append(r.Emerging, FamilyRead{Name: f.Name, Top: f.Top, Jobs: f.Size()})
	}
}

// readOf is the page's view of plan p.
func readOf(p Plan) *Read {
	return &Read{Shown: p.Shown, Text: p.Text, Company: p.Company, City: p.CityName, Country: p.Country, Remote: p.Mode == "remote", Mode: p.Mode,
		RoleType: p.RoleType, RoleAlso: p.Also(), Chips: p.Chips()}
}

// Search embeds the text, steers it with the weights and scores every job
// that arrived in the last Days days with the owner's bar and rules.
func (s *Service) Search(ctx context.Context, uid string, q Query) (Response, error) {
	t0 := time.Now()
	s.cacheOnce.Do(func() {
		s.results = newLRU[Response](resultsCacheSize, resultsTTL)
		s.vectors = newLRU[[]float64](embedCacheSize, 0)
		s.verdicts = newLRU[*verdictMemo](verdictMemos, 0)
	})
	q.Text = strings.TrimSpace(q.Text)
	q.Weights = roundWeights(q.Weights)
	if q.Days == 0 {
		q.Days = RecentDays
	}
	clock := &stageClock{last: t0}
	v, err := s.Profiles.Load(ctx, uid)
	if err != nil {
		return Response{}, err
	}
	clock.mark("profile")
	version := s.Archive.Version()
	key := resultsKey(uid, v.Sub.IndexVersion, version, q) + factsKey(v.Profile.Facts)
	if res, ok := s.results.get(key, t0); ok {
		clock.mark("cache")
		res.Cached, res.TookMs, res.Stages = true, time.Since(t0).Milliseconds(), clock.out
		return res, nil
	}
	res, err := s.search(ctx, v, q, clock)
	if err != nil {
		return res, err
	}
	res.IndexVersion = version
	if s.Remember != nil {
		res.SearchID = core.RecentSearchID(uid, q.Text)
		text := q.Text
		if res.Read != nil {
			text = res.Read.Text // what was embedded
		}
		if base, ok := s.vectors.get(normText(text), t0); ok {
			go func(ctx context.Context) {
				if _, err := s.Remember(ctx, uid, q.Text, q.Weights, base); err != nil {
					slog.WarnContext(ctx, "search: remember failed", "err", err)
				}
			}(context.WithoutCancel(ctx))
		}
	}
	res.Stages = nil
	s.results.put(key, res, t0)
	res.Stages = clock.out
	res.TookMs = time.Since(t0).Milliseconds()
	return res, nil
}

// embedQuery embeds text once per normalised text.
func (s *Service) embedQuery(ctx context.Context, text string) ([]float64, error) {
	key := normText(text)
	if v, ok := s.vectors.get(key, time.Time{}); ok {
		return v, nil
	}
	vs, err := s.Embed.Embed(ctx, []string{text})
	if err != nil {
		return nil, err
	}
	if len(vs) != 1 {
		return nil, fmt.Errorf("embed: %d vectors", len(vs))
	}
	s.vectors.put(key, vs[0], time.Time{})
	return vs[0], nil
}

func (s *Service) search(ctx context.Context, v View, q Query, clock *stageClock) (Response, error) {
	if q.Text == "" {
		return Response{}, &core.Error{Code: "invalid", Message: "text is required"}
	}
	if q.Days < 1 || q.Days > RecentDays {
		return Response{}, &core.Error{Code: "invalid", Message: fmt.Sprintf("days must be 1..%d", RecentDays)}
	}
	if q.Sort != "" && q.Sort != SortPay {
		return Response{}, &core.Error{Code: "invalid", Message: "sort is empty or pay"}
	}
	// Own spokes are valid weights for this owner's searches too.
	set := core.ConceptSet(s.Concepts, v.Sub)
	if set != nil {
		var dropped []string
		if q.Weights, dropped = set.Known(q.Weights); len(dropped) > 0 {
			slog.WarnContext(ctx, "search: dropping unknown weights", "ids", dropped)
		}
		if err := set.Validate(q.Weights); err != nil {
			return Response{}, &core.Error{Code: "invalid", Message: err.Error()}
		}
	}
	// A job arrives after it is posted, so RecentDays of arrivals hold every
	// posting in any window plus the older open ones to fold.
	version := s.Archive.Version()
	jobs, err := s.Archive.Recent(ctx, RecentDays)
	if err != nil {
		return Response{}, err
	}
	// Recent returns a copy, so estimates are set on this search's jobs
	// only (estimates.go).
	withEstimates(jobs, s.Archive.estimatesFor(ctx))
	clock.mark("archive")
	// The query is read against the archive first (hybrid.go): misspellings
	// fixed and places out before it is embedded.
	lx := s.lexicon(jobs, version)
	plan := lx.Read(q.Text).Adjust(q.Drop, q.Confirm)
	clock.mark("lexicon")
	// The role phrase is embedded beside the query, for the title gate and
	// the role family, once either is loaded; in parallel, so it adds no
	// wait.
	s.titles.refresh(s.Archive, time.Now())
	s.families.refresh(s.Archive, time.Now())
	var roleVec []float64
	roleDone := make(chan struct{})
	go func() {
		defer close(roleDone)
		if plan.Role == "" || !(s.titles.ready() || s.families.ready()) {
			return
		}
		if v, err := s.embedQuery(ctx, plan.Role); err == nil {
			roleVec, _ = vec.Normalize(v)
		}
	}()
	qvec, err := s.embedQuery(ctx, plan.Text)
	<-roleDone
	if err != nil {
		return Response{}, err
	}
	clock.mark("embed")
	// The role's title cosines need only its vector, so they are taken on
	// the api's second CPU while every job is judged: they were 13-15 ms
	// of collect (profile, 2026-12-05).
	var roleCos []float64
	cosDone := make(chan struct{})
	if plan.Role != "" && roleVec != nil {
		go func() { defer close(cosDone); roleCos = s.titles.cosines(lx, roleVec) }()
	} else {
		close(cosDone)
	}
	base, qv := qvec, qvec
	if set != nil {
		qv, _ = set.Steer(base, q.Weights)
	}
	now := time.Now()
	if s.Archive.Now != nil {
		now = s.Archive.Now()
	}
	rules := v.Sub.Rules
	if q.RoleTypes != nil {
		for _, t := range *q.RoleTypes {
			if !slices.Contains(jobclass.RoleTypes, t) {
				return Response{}, &core.Error{Code: "invalid", Message: "role_types must be from " + strings.Join(jobclass.RoleTypes, "|")}
			}
		}
		r := store.Rules{}
		if rules != nil {
			r = *rules
		}
		r.RoleTypes = *q.RoleTypes
		rules = &r
	}
	// A level typed in the query is asked for: "ai engineer intern" with
	// Internship unticked found none.
	if plan.RoleType != "" && rules != nil && len(rules.RoleTypes) > 0 && !slices.Contains(rules.RoleTypes, plan.RoleType) {
		r := *rules
		r.RoleTypes = append(slices.Clone(r.RoleTypes), plan.RoleType)
		rules = &r
	}
	evVecs, bulletIDs := v.EvidenceBullets()
	res := Response{Bar: v.Sub.Threshold, Days: q.Days, All: q.All, SpokeIDs: []string{}, Read: readOf(plan)}
	s.familyRead(res.Read, roleVec)
	vecs := map[string][]float64{}
	if set != nil {
		res.SpokeIDs = set.IDs()
		d := set.SubDots(base)
		res.Dots = &d
	}
	byID := make(map[string]int, len(jobs))
	for i, j := range jobs {
		vecs[j.EventID] = j.Vector
		byID[j.EventID] = i
	}
	spokeFields := core.SpokeFields(v.Sub.Spokes)
	mean, err := s.Archive.Mean(ctx, RecentDays)
	if err != nil {
		return Response{}, err
	}
	clock.mark("setup")
	// The gate follows the query's weights: a spoke dragged to zero or
	// below stops letting jobs in.
	vj := JudgeFor(v, mean, q.Weights, rules, s.Hide)
	ranked := scoreAll(jobs, qv, vj, s.verdictMemo(v, q, rules, lx), now, lx)
	// Graduate or Junior asked for: an unstated job that reads as entry
	// level passes the level rule (every other rule still applies) and is
	// labelled as the guess it is.
	entry := map[string]string{}
	if open := entryAllowed(rules); open != nil {
		var vo *verdict.Judge
		for k := range ranked {
			sj := &ranked[k]
			if sj.v.Show || sj.v.Reason != RuleRoleType {
				continue
			}
			j := &jobs[sj.i]
			label := s.entryLevel(j)
			if label == "" {
				continue
			}
			if vo == nil {
				vo = JudgeFor(v, mean, q.Weights, open, s.Hide)
			}
			// A fresh verdict: sj.v is the memo's, shared across searches.
			if vd := vo.Judge(j.VerdictJob()); vd.Show {
				sj.v = &vd
				entry[j.EventID] = label
			}
		}
		s.levels.warm(s.Archive, jobs, s.Archive.Version())
	}
	clock.mark("judge")
	// The bar is the query's own: its k-th best of the month, the bar
	// "Watch this" would push at (core.calibrate). Raw cosines differ per
	// query, so the profile's bar meant nothing here (2026-12-03: best
	// .682 against .69, never "above").
	if bar, n := kthScored(ranked, jobs, core.DefaultSearchPickK, now); n > 0 {
		res.Bar = bar
	}
	// collect fills the result lists for plan p. The query decides the
	// order: lexical and vector ranks fused, on the unsteered query. A
	// company or place it named filters.
	// decorate adds a result's dots (live re-rank), CV evidence and stored
	// level guess, only for results that are sent: RetagJob costs about
	// 47 µs a job, 1.15 s over the archive's 24k (measured 2026-12-05).
	decorate := func(r *Result) {
		attrs := RetagJob(jobs[byID[r.EventID]])
		if r.Level == "" {
			r.Level = InferredLabel(attrs)
		}
		if e := vecs[r.EventID]; set != nil && len(e) == len(base) {
			d := set.EventDots(e, base)
			r.Dots = &d
			r.MatchedSpoke = core.MatchedSpoke(res.SpokeIDs, d.ED, q.Weights, spokeFields, attrs["field"])
		}
		if e := vecs[r.EventID]; len(e) == len(base) {
			r.EvidenceScore, r.Evidence = core.Evidence(e, evVecs, bulletIDs)
		}
	}
	var place map[string]int
	collect := func(p Plan) Response {
		out := res
		out.Results, out.Older, out.HiddenBy = []Result{}, []Result{}, nil
		var tcos []float64
		if p.Role != "" && p.Role == plan.Role {
			<-cosDone
			tcos = roleCos
		}
		hybridIDs, _, related, near := lx.RetrieveNear(p, base, tcos)
		place = make(map[string]int, len(hybridIDs))
		for n, id := range hybridIDs {
			place[id] = n
		}
		// Each list sends only its first otherShown other-role results
		// (trimOther), and in Everything they are most of the archive
		// ("ai engineer": 19k of 25k), so they are picked by the final
		// order's key (byPlace) before any Result is made. Sort by pay
		// orders across roles, so it keeps them all.
		pick := q.Sort != SortPay
		var others [2][]otherPick // results, older
		for k, sj := range ranked {
			j := &jobs[sj.i]
			if !sj.v.Show && (sj.v.Reason == RuleAvoid || sj.v.Reason == RuleEligible) {
				if out.HiddenBy == nil {
					out.HiddenBy = map[string]int{}
				}
				out.HiddenBy[sj.v.Reason]++
			}
			if _, ok := place[j.EventID]; !ok {
				continue // outside the company or place the query named
			}
			// A role read from the query is a guess: a job of another role
			// goes below the role's jobs, and is left out only once the
			// owner confirms the role chip (search v3: "ai engineering"
			// gated on the wrong word and hid 18,857 jobs).
			var matched []string
			other := false
			if related != nil {
				m, ok := related[j.EventID]
				if !ok && p.hard[KindRole] {
					out.Unrelated++
					continue
				}
				matched, other = m, !ok
			}
			// Hidden first, before any per-result work: judgeWith's
			// OutcomeRemoved is an open job its verdict hides.
			if !q.All && (j.Lifecycle != "closed" && !sj.v.Show || JunkTitle(j.Title)) {
				out.Hidden++
				if !other {
					out.HiddenRole++
				}
				continue
			}
			if other && pick {
				out.Unrelated++
				removed := j.Lifecycle != "closed" && !sj.v.Show // judgeScored's OutcomeRemoved
				if sj.v.Eligibility.Band == verdict.Blocked && !removed {
					out.Blocked++
				}
				older := 0
				if Recency(j.PublishedAt, now, q.Days) == PostedOld {
					older = 1
				}
				others[older] = append(others[older], otherPick{k: k, near: near[j.EventID], place: place[j.EventID], score: sj.score})
				continue
			}
			r := judgeScored(j, sj.score, res.Bar, *sj.v)
			r.Gap, r.Matched, r.OtherRole = round(r.Score-res.Bar), matched, other
			r.Level = entry[j.EventID]
			r.TitleNear = near[j.EventID]
			if other {
				out.Unrelated++
			}
			if !other {
				decorate(&r) // other roles once trimmed (otherShown)
			}
			if r.Eligibility.Band == verdict.Blocked && r.Outcome != OutcomeRemoved {
				out.Blocked++
			}
			if r.Posted = Recency(r.PublishedAt, now, q.Days); r.Posted == PostedOld {
				out.Older = append(out.Older, r)
			} else {
				out.Results = append(out.Results, r)
			}
		}
		for n, ps := range others {
			for _, o := range firstOthers(ps, otherShown) {
				sj := ranked[o.k]
				j := &jobs[sj.i]
				r := judgeScored(j, sj.score, res.Bar, *sj.v)
				r.Gap, r.OtherRole = round(r.Score-res.Bar), true
				r.Level, r.TitleNear = entry[j.EventID], o.near
				r.Posted = Recency(r.PublishedAt, now, q.Days)
				if n == 0 {
					out.Results = append(out.Results, r)
				} else {
					out.Older = append(out.Older, r)
				}
			}
		}
		return out
	}
	clock.mark("bar")
	res = collect(plan)
	// A guessed place or company that leaves (almost) nothing is dropped
	// and said so; one typed as "in London" or confirmed stays.
	if n := shownCount(res); n < nearEmpty {
		if loose, had := plan.Loose(n); had {
			keep := place
			if wide := collect(loose); shownCount(wide) > n {
				wide.Read = readOf(loose)
				s.familyRead(wide.Read, roleVec)
				wide.Read.Chips = append(wide.Read.Chips, unapplied(plan, loose)...)
				wide.Read.Note = looseNote(plan, n)
				res = wide
			} else {
				place = keep
			}
		}
	}
	// A typed query leads: results follow the hybrid order, and the score
	// (query steered by the dials) only breaks ties. Steering the order
	// itself dragged short queries toward the dials' concepts (eval:
	// steered P@10 .48 against .65 unsteered); evidence is shown in Why but
	// never reorders (JR-67's reorder made unrelated queries share 17 of
	// their top 20).
	byPlace := func(rs []Result) {
		sortResults(rs, func(x, y *Result) int {
			if x.OtherRole != y.OtherRole {
				if y.OtherRole {
					return -1
				}
				return 1
			}
			if x.TitleNear != y.TitleNear {
				if y.TitleNear {
					return -1
				}
				return 1
			}
			if c := cmp.Compare(place[x.EventID], place[y.EventID]); c != 0 {
				return c
			}
			return cmp.Compare(y.Score, x.Score)
		})
	}
	clock.mark("collect")
	byPlace(res.Results)
	byPlace(res.Older)
	if q.Sort == SortPay {
		byPay(res.Results, q.IncludeEstimates)
		byPay(res.Older, q.IncludeEstimates)
	}
	res.Results, res.Older = trimOther(res.Results, otherShown), trimOther(res.Older, otherShown)
	for _, rs := range [][]Result{res.Results, res.Older} {
		for i := range rs {
			if rs[i].OtherRole {
				decorate(&rs[i])
			}
		}
	}
	clock.mark("sort")
	return res, nil
}

// otherShown is how many other-role results each list carries; Unrelated
// counts them all. Everything sent every one: 7,321 results and 12,536
// older for "ai engineer", 28 MB and a 2.06 s p50 (live, 2026-12-05),
// for a fold the page keeps shut.
const otherShown = 200

// otherPick is an other-role job by its place in byPlace's order: near
// titles first, then the hybrid place, then the score; k (its index in
// ranked) breaks ties as the stable sort would.
type otherPick struct {
	k     int
	near  bool
	place int
	score float64
}

// firstOthers is the first max of ps in byPlace's order, back in ranked
// order, so the stable sort that follows places them as it did before.
func firstOthers(ps []otherPick, max int) []otherPick {
	slices.SortFunc(ps, func(x, y otherPick) int {
		if x.near != y.near {
			if x.near {
				return -1
			}
			return 1
		}
		if c := cmp.Compare(x.place, y.place); c != 0 {
			return c
		}
		if c := cmp.Compare(y.score, x.score); c != 0 {
			return c
		}
		return cmp.Compare(x.k, y.k)
	})
	ps = ps[:min(len(ps), max)]
	slices.SortFunc(ps, func(x, y otherPick) int { return cmp.Compare(x.k, y.k) })
	return ps
}

// trimOther keeps rs's first max other-role results, in order.
func trimOther(rs []Result, max int) []Result {
	out, n := rs[:0], 0
	for _, r := range rs {
		if r.OtherRole {
			if n == max {
				continue
			}
			n++
		}
		out = append(out, r)
	}
	return out
}

// shownCount is how many jobs of the query's role a search shows that no
// rule removed.
func shownCount(r Response) int {
	n := 0
	for _, x := range append(r.Results, r.Older...) {
		if x.Outcome != OutcomeRemoved && !x.OtherRole {
			n++
		}
	}
	return n
}

// unapplied are p's chips that loose dropped, marked not applied.
func unapplied(p, loose Plan) []Chip {
	var out []Chip
	kept := loose.Chips()
	for _, c := range p.Chips() {
		if !slices.ContainsFunc(kept, func(k Chip) bool { return k.Kind == c.Kind }) {
			c.Applied = false
			out = append(out, c)
		}
	}
	return out
}

// looseNote says which guess was dropped: "1 ai engineer role in London;
// showing all places".
func looseNote(p Plan, n int) string {
	var where, all string
	switch {
	case p.City != "" && !p.hard[KindCity]:
		where, all = "in "+p.CityName, "places"
	case p.Country != "" && !p.hard[KindCountry]:
		where, all = "in "+p.Country, "places"
	case p.Company != "" && !p.hard[KindCompany]:
		where, all = "at "+p.Company, "companies"
	default:
		where, all = "remote", "jobs"
	}
	count, noun := "No", "roles"
	if n > 0 {
		count = fmt.Sprint(n)
	}
	if n == 1 {
		noun = "role"
	}
	return fmt.Sprintf("%s %s %s %s; showing all %s", count, strings.Join(p.Terms, " "), noun, where, all)
}

// SortPay is Query.Sort for highest stated pay first.
const SortPay = "pay"

var perYear = map[string]float64{"": 1, "year": 1, "month": 12, "week": 52, "day": 230, "hour": 1950}

// yearly is a stated pay's top yearly amount (max, else min), or -1.
func yearly(p *Pay) float64 { return yearlyOf(p, false) }

// yearlyOf is p's yearly figure for sorting; an estimate counts only with
// est.
func yearlyOf(p *Pay, est bool) float64 {
	if p == nil || (p.Layer == "estimated" && !est) {
		return -1
	}
	x := p.Max
	if x == nil {
		x = p.Min
	}
	k, ok := perYear[p.Period]
	if x == nil || !ok {
		return -1
	}
	return *x * k
}

func byPay(rs []Result, est bool) {
	sort.SliceStable(rs, func(i, k int) bool { return yearlyOf(rs[i].Pay, est) > yearlyOf(rs[k].Pay, est) })
}

// Rank judges every job and orders them by score, highest first; closed
// jobs are left out.
func Rank(jobs []Job, q []float64, bar float64, rules *store.Rules) []Result {
	return RankGated(jobs, q, bar, rules, nil)
}

// RankGated is Rank with the relevance gate g (nil: none).
func RankGated(jobs []Job, q []float64, bar float64, rules *store.Rules, g *core.Gate) []Result {
	return RankJudged(jobs, q, bar, verdict.WithGate(rules, g))
}

// RankJudged ranks jobs with the profile's whole verdict (JR-59).
func RankJudged(jobs []Job, q []float64, bar float64, vj *verdict.Judge) []Result {
	out := make([]Result, 0, len(jobs))
	for _, j := range jobs {
		r := judge(j, q, bar, vj)
		if r.Outcome != OutcomeClosed {
			out = append(out, r)
		}
	}
	sortResults(out, func(x, y *Result) int { return cmp.Compare(y.Score, x.Score) })
	return out
}

// verdictMemos is how many owners' rule sets keep their verdicts.
const verdictMemos = 8

// verdictMemo is one owner's verdicts under one set of rules, dials and
// facts, by job. A verdict does not depend on the query text, and judging
// every job was 17-40 ms of each keystroke's search (2026-12-04).
type verdictMemo struct {
	mu    sync.Mutex
	byPos []*verdict.Verdict           // by lexicon position (Lexicon.at); the memo lives as long as the positions
	m     map[memoKey]*verdict.Verdict // jobs the lexicon does not hold as they are
}

func (m *verdictMemo) get(pos int, j *Job) *verdict.Verdict {
	if pos >= 0 {
		if pos < len(m.byPos) {
			return m.byPos[pos]
		}
		return nil
	}
	return m.m[memoKey{j.EventID, j.ArrivedAt.UnixNano()}]
}

func (m *verdictMemo) put(pos int, j *Job, v *verdict.Verdict) {
	if pos < 0 {
		m.m[memoKey{j.EventID, j.ArrivedAt.UnixNano()}] = v
		return
	}
	if pos >= len(m.byPos) {
		m.byPos = append(m.byPos, make([]*verdict.Verdict, pos+1-len(m.byPos))...)
	}
	m.byPos[pos] = v
}

// memoKey is a job as it arrived: an edit arrives again.
type memoKey struct {
	id string
	at int64
}

// verdictMemo is the memo for v's rules as this query applies them. It
// lives for the lexicon's full build (Lexicon.built, at most lexMaxAge):
// the gate measures from the archive mean, which each arriving job moves
// by about 1/22,000, so a memo outlives a few arrivals and no more.
func (s *Service) verdictMemo(v View, q Query, rules *store.Rules, lx *Lexicon) *verdictMemo {
	if s.verdicts == nil {
		return nil
	}
	rj, _ := json.Marshal(rules)
	key := fmt.Sprintf("%s|%d|%d|%s|%s|%v", v.Sub.ID, v.Sub.IndexVersion, lx.built.UnixNano(), rj, weightsKey(q.Weights), s.Hide) + factsKey(v.Profile.Facts)
	now := time.Now()
	if m, ok := s.verdicts.get(key, now); ok {
		return m
	}
	m := &verdictMemo{m: map[memoKey]*verdict.Verdict{}}
	s.verdicts.put(key, m, now)
	return m
}

func weightsKey(w map[string]float64) string {
	ids := slices.Sorted(maps.Keys(w))
	var b strings.Builder
	for _, k := range ids {
		fmt.Fprintf(&b, "%s=%.2f,", k, w[k])
	}
	return b.String()
}

// lexicon returns the archive's lexicon for jobs read at version. When the
// archive has moved it adds the new jobs (Lexicon.extend) and builds in
// full only when extend says so (80-90 ms for 22k titles).
func (s *Service) lexicon(jobs []Job, version uint64) *Lexicon {
	s.lexMu.Lock()
	defer s.lexMu.Unlock()
	switch {
	case s.lex == nil:
		s.lex = NewLexicon(jobs)
	case s.lexVersion != version:
		if lx, ok := s.lex.extend(jobs, time.Now()); ok {
			s.lex = lx
		} else {
			s.lex = NewLexicon(jobs)
		}
	}
	s.lexVersion = version
	return s.lex
}

// sortResults is a stable sort of rs by c that moves each Result once:
// sorting the structs themselves (a few hundred bytes each, 22k per
// keystroke) was most of a search's time (profile 2026-12-03).
func sortResults(rs []Result, c func(x, y *Result) int) {
	idx := make([]int, len(rs))
	for i := range idx {
		idx[i] = i
	}
	slices.SortStableFunc(idx, func(a, b int) int { return c(&rs[a], &rs[b]) })
	out := make([]Result, len(rs))
	for i, k := range idx {
		out[i] = rs[k]
	}
	copy(rs, out)
}
