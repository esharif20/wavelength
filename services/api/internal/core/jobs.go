package core

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/esharif20/wavelength/libs/go/jobclass"
	"github.com/esharif20/wavelength/services/api/internal/jobtext"
	"log/slog"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/esharif20/wavelength/services/api/internal/blob"
	"github.com/esharif20/wavelength/services/api/internal/steer"
	"github.com/esharif20/wavelength/services/api/internal/store"
	"github.com/esharif20/wavelength/services/api/internal/vec"
	"github.com/esharif20/wavelength/services/api/internal/verdict"
)

// Publisher sends one Pub/Sub message.
type Publisher interface {
	Publish(ctx context.Context, data []byte) error
}

// JobInfo is the job part of an Event (schemas/event.json); research
// Events leave it empty.
type JobInfo struct {
	Kind      string `json:"kind,omitempty"`
	Lifecycle string `json:"lifecycle,omitempty"`
	Company   *struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"company,omitempty"`
	Location *struct {
		Raw     string  `json:"raw"`
		Country *string `json:"country"`
		City    *string `json:"city"`
	} `json:"location,omitempty"`
	Remote       string   `json:"remote,omitempty"`
	Seniority    string   `json:"seniority,omitempty"`
	ClosesAt     *string  `json:"closes_at,omitempty"`
	ApplyURL     *string  `json:"apply_url,omitempty"`
	Sponsor      *bool    `json:"sponsor,omitempty"`
	Requirements []string `json:"requirements,omitempty"`
	// Field, RoleType, Skills, Stated and Salary feed the one verdict
	// (JR-59) on the push path, as the archive feeds it for fill and search.
	Field    string `json:"field,omitempty"`
	RoleType string `json:"role_type,omitempty"`
	// LevelSource and LevelEvidence say a RoleType was inferred from the ad.
	LevelSource   string          `json:"level_source,omitempty"`
	LevelEvidence string          `json:"level_evidence,omitempty"`
	Skills        []string        `json:"skills,omitempty"`
	Stated        []store.Stated  `json:"stated,omitempty"`
	Salary        json.RawMessage `json:"salary,omitempty"`
}

// verdictJob is what verdict.Judge reads of a routed (or filled) job, with
// the attrs under the router's names, as search.JobFromEvent builds them.
func (m Matches) verdictJob() verdict.Job {
	e := m.Event
	attrs := map[string]string{}
	put := func(k, v string) {
		if v != "" && !strings.EqualFold(v, "unknown") {
			attrs[k] = v
		}
	}
	if e.Location != nil && e.Location.Country != nil {
		put("country", *e.Location.Country)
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
	sal := strings.TrimSpace(string(e.Salary))
	return verdict.Job{Title: e.Title, Attrs: attrs, Vector: m.Vector, Skills: e.Skills, Stated: e.Stated,
		PayStated: sal != "" && sal != "null" && sal != "{}"}
}

// judge is the one verdict for a job reaching sub: the subscription's
// rules, gate and weights with its owner's avoid list, skills to learn and
// facts.
func (s *Service) judge(ctx context.Context, sub store.Subscription, m Matches) (store.Verdict, error) {
	p, err := s.Store.GetProfile(ctx, sub.OwnerUID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return store.Verdict{}, err
	}
	var mean []float64
	if s.Mean != nil {
		if mean, err = s.Mean(ctx); err != nil {
			return store.Verdict{}, err
		}
	}
	vj := verdict.New(verdict.Profile{Rules: sub.Rules, Mean: mean, Spokes: sub.Spokes, Weights: sub.Weights,
		Avoid: p.Avoid, Learn: p.Learn, Facts: p.Facts, Hide: s.Hide})
	return vj.Judge(m.verdictJob()), nil
}

func (j JobInfo) cardFields(e store.DeliveryEvent) store.DeliveryEvent {
	if j.Company != nil {
		e.Company, e.CompanyID = j.Company.Name, j.Company.ID
	}
	if j.Location != nil {
		e.Location = j.Location.Raw
		if j.Location.Country != nil {
			e.Country = *j.Location.Country
		}
	}
	e.Remote, e.Seniority, e.Sponsor = j.Remote, j.Seniority, j.Sponsor
	if j.LevelSource == jobclass.LevelInferred {
		e.InferredRole = j.RoleType
	}
	if j.ClosesAt != nil {
		e.ClosesAt = *j.ClosesAt
	}
	if j.ApplyURL != nil {
		e.ApplyURL = *j.ApplyURL
	}
	return e
}

// --- requirement_fit

const (
	// maxRequirements is how many requirements are fitted: the most
	// specific, after duplicates go (lane mail, 2026-12-03: lists of 20
	// repeated themselves and buried what mattered).
	maxRequirements = 12
	// maxReqRead bounds how many are read (and embedded) before dedupe.
	maxReqRead = 40
	// maxReqChars: a longer item is split into its sentences, or trimmed.
	maxReqChars = 200
	// reqSame is the cosine above which two requirements say the same
	// thing (bge-small; related-but-different ones sit near .8).
	reqSame     = 0.93
	reqCacheMax = 5000
)

var (
	sentenceEnd = regexp.MustCompile(`([.;!?])\s+`)
	reqNonWord  = regexp.MustCompile(`[^\pL\pN+#]+`)
)

// reqNorm is a requirement's text for exact-duplicate checks.
func reqNorm(r string) string {
	return strings.TrimSpace(reqNonWord.ReplaceAllString(strings.ToLower(r), " "))
}

// specificity ranks requirements: more words of 3+ letters says more.
func specificity(r string) int {
	n := 0
	for _, w := range strings.Fields(reqNorm(r)) {
		if len([]rune(w)) >= 3 {
			n++
		}
	}
	return n
}

// splitReq splits an item over maxReqChars into its sentences; a sentence
// still too long is trimmed at a word boundary with an ellipsis.
func splitReq(r string) []string {
	r = strings.Join(strings.Fields(r), " ")
	if len([]rune(r)) <= maxReqChars {
		return []string{r}
	}
	var out []string
	for _, part := range strings.Split(sentenceEnd.ReplaceAllString(r, "$1\n"), "\n") {
		if part = strings.TrimSpace(part); part == "" {
			continue
		}
		if len([]rune(part)) > maxReqChars {
			cut := []rune(part)[:maxReqChars-1]
			if i := strings.LastIndex(string(cut), " "); i > 0 {
				part = strings.TrimRight(string(cut)[:i], " ,;:") + "…"
			} else {
				part = string(cut) + "…"
			}
		}
		out = append(out, part)
	}
	return out
}

// cleanRequirements splits long items and drops exact duplicates
// (normalised text), keeping the first, in posting order.
func cleanRequirements(reqs []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, r := range reqs {
		for _, x := range splitReq(r) {
			k := reqNorm(x)
			if k == "" || seen[k] {
				continue
			}
			seen[k] = true
			out = append(out, x)
			if len(out) == maxReqRead {
				return out
			}
		}
	}
	return out
}

// dedupeRequirements keeps one of each group of requirements that say the
// same thing (cosine >= reqSame), the most specific, then at most
// maxRequirements of the most specific; the kept ones stay in posting
// order. It returns their indexes into reqs.
func dedupeRequirements(reqs []string, vs [][]float64) []int {
	order := make([]int, len(reqs))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool { return specificity(reqs[order[a]]) > specificity(reqs[order[b]]) })
	var kept []int
	for _, i := range order {
		if len(kept) == maxRequirements {
			break
		}
		if slices.ContainsFunc(kept, func(k int) bool { return vec.Dot(vs[i], vs[k]) >= reqSame }) {
			continue
		}
		kept = append(kept, i)
	}
	slices.Sort(kept)
	return kept
}

type bulletVecs struct {
	ids  []string
	vecs [][]float64
}

func (s *Service) bulletVectors(ctx context.Context, uid string) (bulletVecs, error) {
	s.mu.Lock()
	b, ok := s.bvecs[uid]
	s.mu.Unlock()
	if ok {
		return b, nil
	}
	p, err := s.Store.GetProfile(ctx, uid)
	if errors.Is(err, store.ErrNotFound) {
		return bulletVecs{}, nil
	}
	if err != nil {
		return b, err
	}
	raw, _, err := s.Blob.Get(ctx, bulletVecKey(uid))
	if errors.Is(err, blob.ErrNotFound) {
		return bulletVecs{}, nil
	}
	if err != nil {
		return b, err
	}
	rows, err := vec.DecodeF32(raw, vec.Dim)
	if err != nil || len(rows) != len(p.Bullets) {
		// A re-upload is half-written; no fit beats a wrong one.
		return bulletVecs{}, nil
	}
	b = bulletVecs{vecs: rows}
	for _, x := range p.Bullets {
		b.ids = append(b.ids, x.ID)
	}
	s.mu.Lock()
	if s.bvecs == nil {
		s.bvecs = map[string]bulletVecs{}
	}
	s.bvecs[uid] = b
	s.mu.Unlock()
	return b, nil
}

func (s *Service) requirementVectors(ctx context.Context, reqs []string) ([][]float64, error) {
	out := make([][]float64, len(reqs))
	var missing []string
	s.mu.Lock()
	for i, r := range reqs {
		if v, ok := s.reqs[r]; ok {
			out[i] = v
		} else {
			missing = append(missing, r)
		}
	}
	s.mu.Unlock()
	if len(missing) == 0 {
		return out, nil
	}
	vs, err := s.Embed.Embed(ctx, missing)
	if err != nil {
		return nil, fmt.Errorf("embed requirements: %w", err)
	}
	if len(vs) != len(missing) {
		return nil, fmt.Errorf("embed requirements: %d vectors for %d texts", len(vs), len(missing))
	}
	s.mu.Lock()
	if s.reqs == nil || len(s.reqs) > reqCacheMax {
		s.reqs = map[string][]float64{}
	}
	for i, r := range missing {
		s.reqs[r] = vs[i]
	}
	for i, r := range reqs {
		if out[i] == nil {
			out[i] = s.reqs[r]
		}
	}
	s.mu.Unlock()
	return out, nil
}

// requirementFit pairs each job requirement with the CV bullet closest to
// it (cosine; all vectors are unit length), after the list is cleaned
// (split, deduped, capped: cleanRequirements, dedupeRequirements).
func (s *Service) requirementFit(ctx context.Context, uid string, reqs []string) ([]store.RequirementFit, error) {
	clean := cleanRequirements(reqs)
	if len(clean) == 0 {
		return nil, nil
	}
	bv, err := s.bulletVectors(ctx, uid)
	if err != nil || len(bv.vecs) == 0 {
		return nil, err
	}
	rv, err := s.requirementVectors(ctx, clean)
	if err != nil {
		return nil, err
	}
	keep := dedupeRequirements(clean, rv)
	out := make([]store.RequirementFit, len(keep))
	for n, i := range keep {
		best := -2.0
		for j, b := range bv.vecs {
			if d := vec.Dot(rv[i], b); d > best {
				best = d
				out[n] = store.RequirementFit{Requirement: clean[i], BulletID: bv.ids[j], Score: d}
			}
		}
	}
	return out, nil
}

// --- inbox

// InboxItem is a Delivery plus the owner's application state for it.
type InboxItem struct {
	store.Delivery
	State      string  `json:"state"`
	SkipReason *string `json:"skip_reason"`
	// Dots let the client re-rank on a drag (JR-49); absent when the job's
	// vector is no longer archived.
	Dots *steer.EventDots `json:"dots,omitempty"`
	// Sightings: when a LinkedIn alert showed the owner this job (JR-69).
	Sightings *Sightings `json:"sightings,omitempty"`
	// MatchedSpoke is the own spoke adding most to the score, or empty.
	MatchedSpoke string `json:"matched_spoke,omitempty"`
	// Evidence and EvidenceScore: the CV bullets matching the job best, and
	// their mean similarity, which orders the top ReorderTop (JR-67).
	Evidence      []EvidenceBullet `json:"evidence,omitempty"`
	EvidenceScore float64          `json:"evidence_score,omitempty"`
}

type Inbox struct {
	// SpokeIDs (curated then own) is the order of Dots.BD and every item's
	// dots.ed; Dots are the profile's unsteered base against them (JR-49).
	SpokeIDs []string       `json:"spoke_ids"`
	Dots     *steer.SubDots `json:"dots,omitempty"`
	// Mix is the Stretch the dots were made at, so the client previews
	// another exactly (steer.Rebase: own spokes scale by 1+stretch).
	Mix   *steer.MixDots `json:"mix,omitempty"`
	Top   []InboxItem    `json:"top"`
	Below struct {
		Count int         `json:"count"`
		Items []InboxItem `json:"items"`
	} `json:"below"`
	// Older holds open jobs delivered in the last 30 days whose own posted
	// date is outside the window ("older, still open").
	Older struct {
		Count int         `json:"count"`
		Items []InboxItem `json:"items"`
	} `json:"older"`
	// FromLinkedIn are LinkedIn alert jobs below the bar (JR-37), best
	// first; they sit outside the daily cap.
	FromLinkedIn struct {
		Count int         `json:"count"`
		Items []InboxItem `json:"items"`
	} `json:"from_linkedin"`
	// UnderBar are delivered jobs the dials (or a new CV) now leave under
	// the bar, best first (radar v2): listed as "below your bar" rather
	// than dropped, outside the counts of what clears it.
	UnderBar struct {
		Count int         `json:"count"`
		Items []InboxItem `json:"items"`
	} `json:"under_bar"`
	// HiddenBy counts deliveries the verdict hid, by reason (avoid,
	// interest, eligibility, or a rule name), for the inbox folds.
	HiddenBy map[string]int `json:"hidden_by,omitempty"`
}

const day = 24 * time.Hour

// inboxWindows filter on the posting's own date, not the delivery's (JR-44).
var inboxWindows = map[string]time.Duration{"24h": day, "3d": 3 * day, "7d": 7 * day, "14d": 14 * day, "30d": jobclass.RecentDays * day}

var seniorityRank = map[string]int{"intern": 0, "grad": 1, "junior": 2, "mid": 3, "senior": 4}

// rulesAllow re-applies the profile's current rules to a stored delivery,
// so tightening a rule hides jobs delivered before the change. Same logic
// as the matcher's filter (plan "M5 shared contract"): unknown passes.
func rulesAllow(r *store.Rules, e store.DeliveryEvent) bool {
	if r == nil {
		return true
	}
	if max, ok := seniorityRank[r.SeniorityMax]; ok {
		if got, ok := seniorityRank[e.Seniority]; ok && got > max {
			return false
		}
	}
	if r.Country != "" && e.Country != "" && !strings.EqualFold(e.Country, "unknown") && !strings.EqualFold(e.Country, r.Country) {
		if !(r.RemoteOK && e.Remote == "remote") {
			return false
		}
	}
	if r.VisaNeeded && e.Sponsor != nil && !*e.Sponsor {
		return false
	}
	if len(r.RoleTypes) > 0 {
		rt := jobclass.RoleType(e.Title, e.Seniority)
		if rt == jobclass.RoleUnstated && e.InferredRole != "" {
			rt = e.InferredRole
		}
		if !slices.Contains(r.RoleTypes, rt) {
			return false
		}
	}
	return true
}

// Inbox lists the profile subscription's deliveries posted within the
// window (by the posting's date), best first: the top daily_cap and the
// rest "below the line". A posting with no usable date is kept but ranked
// after dated ones; open jobs delivered in the last 30 days but posted
// before the window are folded into Older. Closed jobs, skipped jobs, and
// jobs the current threshold or rules exclude are left out.
//
// keep is the picks the client shows now: each keeps its place unless a
// challenger beats it by PickMargin (SelectPicks), so a dial release does
// not re-draw the list.
func (s *Service) Inbox(ctx context.Context, uid, within string, keep ...string) (Inbox, error) {
	var in Inbox
	in.Top, in.Below.Items, in.FromLinkedIn.Items, in.UnderBar.Items, in.SpokeIDs = []InboxItem{}, []InboxItem{}, []InboxItem{}, []InboxItem{}, []string{}
	in.Older.Items = []InboxItem{}
	if within == "" {
		within = "30d"
	}
	win, ok := inboxWindows[within]
	if !ok {
		return in, errf("invalid", "within must be 24h, 3d, 7d, 14d or 30d")
	}
	p, err := s.GetProfile(ctx, uid)
	if errors.Is(err, ErrNoProfile) {
		return in, nil
	}
	if err != nil {
		return in, err
	}
	sub, err := s.Store.GetSubscription(ctx, p.SubID)
	if errors.Is(err, store.ErrNotFound) {
		return in, nil
	}
	if err != nil {
		return in, err
	}
	// A job is delivered after it is posted, so 30 days of deliveries hold
	// every posting from any window plus the older ones to fold.
	now := s.now()
	since := now.Add(-max(win, jobclass.RecentDays*day)).UTC().Format(time.RFC3339Nano)
	ds, err := s.Store.ListDeliveriesSince(ctx, p.SubID, since)
	if err != nil {
		return in, err
	}
	apps, err := s.Store.ListApplications(ctx, uid)
	if err != nil {
		return in, err
	}
	byEvent := map[string]store.Application{}
	for _, a := range apps {
		byEvent[a.EventID] = a
	}
	var current map[string]store.Verdict
	if s.Verdicts != nil {
		ids := make([]string, 0, len(ds))
		for _, d := range ds {
			ids = append(ids, d.EventID)
		}
		if current, err = s.Verdicts(ctx, uid, ids); err != nil {
			return in, err
		}
	}
	score := func(string) (Live, bool) { return Live{}, false }
	if s.LiveScore != nil {
		if f, err := s.LiveScore(ctx, uid); err == nil {
			score = f
		} else {
			slog.WarnContext(ctx, "inbox: live scores", "err", err)
		}
	}
	var items, older, alerts, under []InboxItem
	dated := map[string]bool{}
	parts := map[string]map[string]float64{}
	for _, d := range ds {
		below := d.Score < p.Threshold
		if x, ok := score(d.EventID); ok {
			d.Score, below = x.Score, !x.Above(p.Threshold)
			parts[d.EventID] = x.Parts
		}
		if d.ClosedAt != nil || !rulesAllow(sub.Rules, d.Event) {
			continue
		}
		// Radar v2: a delivered job the dials now leave under the bar is
		// listed below it, never dropped (it vanished before, so a dial
		// move read as losing jobs).
		underBar := below && !d.BelowBar
		if v, ok := current[d.EventID]; ok {
			d.Verdict = &v
		}
		// A LinkedIn alert job below the bar is the owner's own capture:
		// labelled, never hidden.
		if d.Verdict != nil && !d.Verdict.Show && (!below || underBar) {
			// Counted for the folds ("hidden by your avoid list (N)").
			if in.HiddenBy == nil {
				in.HiddenBy = map[string]int{}
			}
			in.HiddenBy[d.Verdict.Reason]++
			continue
		}
		it := InboxItem{Delivery: d, State: "new"}
		if a, ok := byEvent[d.EventID]; ok {
			if a.State == "skipped" {
				continue
			}
			it.State, it.SkipReason = a.State, a.SkipReason
		}
		if underBar {
			under = append(under, it)
			continue
		}
		if below {
			alerts = append(alerts, it)
			continue
		}
		switch jobclass.RecencyWithin(d.Event.PublishedAt, now, win) {
		case jobclass.PostedOld:
			older = append(older, it)
			continue
		case jobclass.PostedRecent:
			dated[d.EventID] = true
		}
		items = append(items, it)
	}
	sort.SliceStable(items, func(i, j int) bool {
		if di, dj := dated[items[i].EventID], dated[items[j].EventID]; di != dj {
			return di
		}
		return items[i].Score > items[j].Score
	})
	sort.SliceStable(older, func(i, j int) bool { return older[i].Score > older[j].Score })
	in.Older.Items = append(in.Older.Items, older...)
	in.Older.Count = len(older)
	sort.SliceStable(alerts, func(i, j int) bool { return alerts[i].Score > alerts[j].Score })
	in.FromLinkedIn.Items = append(in.FromLinkedIn.Items, alerts...)
	in.FromLinkedIn.Count = len(alerts)
	// The picks: each raised dial's best job, then the best by score, the
	// client's current picks held unless beaten by PickMargin.
	cands := make([]PickCand, len(items))
	for i, it := range items {
		tier := 0
		if dated[it.EventID] {
			tier = 1
		}
		cv := it.Score
		if pt, ok := parts[it.EventID]["base"]; ok {
			cv = pt
		}
		cands[i] = PickCand{ID: it.EventID, Score: it.Score, CV: cv, Parts: parts[it.EventID], Tier: tier}
	}
	prev := map[string]bool{}
	for _, id := range keep {
		prev[id] = true
	}
	picked := make([]bool, len(items))
	var top []InboxItem
	for _, i := range SelectPicks(cands, p.DailyCap, sub.Weights, prev) {
		picked[i], top = true, append(top, items[i])
	}
	s.lazyFits(ctx, uid, top)
	in.Top = append(in.Top, top...)
	for i, it := range items {
		if !picked[i] {
			in.Below.Items = append(in.Below.Items, it)
		}
	}
	in.Below.Count = len(in.Below.Items)
	sort.SliceStable(under, func(i, j int) bool { return under[i].Score > under[j].Score })
	in.UnderBar.Items = append(in.UnderBar.Items, under...)
	in.UnderBar.Count = len(under)
	s.attachSightings(ctx, uid, &in)
	return in, nil
}

// Sightings is when a LinkedIn alert showed the owner a job, and how many
// seconds after Wavelength first had it (negative: LinkedIn was first);
// nil fields when it did not, or we never had the job before it (JR-69).
type Sightings struct {
	LinkedInAt *time.Time `json:"linkedin_at"`
	LeadS      *int64     `json:"lead_s"`
}

// attachSightings adds the owner's LinkedIn alert sightings to the inbox
// items they cover. A read failure is logged; the inbox still returns.
func (s *Service) attachSightings(ctx context.Context, uid string, in *Inbox) {
	ss, err := s.Store.ListSightings(ctx, uid)
	if err != nil {
		slog.WarnContext(ctx, "inbox: sightings", "err", err)
		return
	}
	by := map[string]*Sightings{}
	for _, sg := range ss {
		if sg.Source != AlertSource {
			continue
		}
		at := sg.BaselineAt
		by[sg.EventID] = &Sightings{LinkedInAt: &at, LeadS: sg.LeadS}
	}
	if len(by) == 0 {
		return
	}
	for _, items := range [][]InboxItem{in.Top, in.Below.Items, in.Older.Items, in.FromLinkedIn.Items, in.UnderBar.Items} {
		for i := range items {
			items[i].Sightings = by[items[i].EventID]
		}
	}
}

// --- applications

var (
	AppStates   = []string{"new", "shortlist", "tailoring", "ready", "applied", "assessment", "interview", "skipped"}
	SkipReasons = []string{"too_senior", "wrong_stack", "location", "company", "other"}
)

type tailorRequest struct {
	UID     string `json:"uid"`
	EventID string `json:"event_id"`
}

// SetApplication moves the owner's application for a job to state. The
// job must be in their inbox (a delivery to their profile subscription) or
// already have an application (pasted jobs). The first shortlist publishes
// tailor.requests; later ones do not.
func (s *Service) SetApplication(ctx context.Context, uid, eventID, state string, skipReason *string) (store.Application, error) {
	if !slices.Contains(AppStates, state) {
		return store.Application{}, errf("invalid", "state must be one of %s", strings.Join(AppStates, "|"))
	}
	// A skip records why (the taste mirror and the UI read it); only a skip has one.
	if (state == "skipped") != (skipReason != nil) || skipReason != nil && !slices.Contains(SkipReasons, *skipReason) {
		return store.Application{}, errf("invalid", "state skipped needs skip_reason (one of %s); other states take none", strings.Join(SkipReasons, "|"))
	}
	defer s.lockUser(uid)()
	now := s.now().UTC()
	id := store.UserDocID(uid, eventID)
	a, err := s.Store.GetApplication(ctx, id)
	switch {
	case errors.Is(err, store.ErrNotFound):
		p, err := s.Store.GetProfile(ctx, uid)
		if errors.Is(err, store.ErrNotFound) {
			return a, s.profileNotFound(uid)
		}
		if err != nil {
			return a, err
		}
		d, err := s.Store.GetDelivery(ctx, store.DeliveryID(p.SubID, eventID))
		if errors.Is(err, store.ErrNotFound) {
			return a, errf("not_found", "job %s is not in your inbox", eventID)
		}
		if err != nil {
			return a, err
		}
		a = store.Application{ID: id, UID: uid, EventID: eventID, Event: d.Event, ClosedAt: d.ClosedAt}
	case err != nil:
		return a, err
	}
	// Keeping a job (shortlist or later) watches its company, so its board is
	// polled from the next tick (JR-29). Before the write: if the watch
	// fails, a retry still sees the old state and watches again.
	if KeptStates[state] && !KeptStates[a.State] && a.Event.CompanyID != "" {
		// The name is from the owner's own application, so a company ingest
		// never seeded is created.
		if err := s.Store.WatchCompany(ctx, a.Event.CompanyID, a.Event.Company, uid, true); err != nil && !errors.Is(err, store.ErrNotFound) {
			return a, err
		}
	}
	a.State, a.SkipReason, a.UpdatedAt = state, skipReason, now
	if a.Event.ClosesAt != "" {
		if t, err := time.Parse(time.RFC3339, a.Event.ClosesAt); err == nil {
			a.ClosesAt = &t
		}
	}
	switch state {
	case "shortlist":
		if a.ShortlistedAt == nil {
			a.ShortlistedAt = &now
		}
	case "applied":
		if a.AppliedAt == nil {
			a.AppliedAt = &now
		}
	}
	if state == "shortlist" && !a.TailorRequested {
		b, _ := json.Marshal(tailorRequest{UID: uid, EventID: eventID})
		if err := s.TailorReq.Publish(ctx, b); err != nil {
			return a, fmt.Errorf("publish tailor request: %w", err)
		}
		// If the write below fails, a retry publishes again; tailor creates
		// tailorings/{uid}__{event_id} if absent, so that is harmless.
		a.TailorRequested = true
	}
	return a, s.Store.PutApplication(ctx, a)
}

// KeptStates are the application states that mean the owner kept a job.
var KeptStates = map[string]bool{"shortlist": true, "tailoring": true, "ready": true, "applied": true, "assessment": true, "interview": true}

// WatchCompany adds or removes the owner as a watcher of a company. It needs
// a profile, so DELETE /profile (which unwatches all) covers every watch.
func (s *Service) WatchCompany(ctx context.Context, uid, companyID string, on bool) error {
	if companyID == "" || len(companyID) > 100 || strings.ContainsAny(companyID, "/") {
		return errf("invalid", "bad company id")
	}
	defer s.lockUser(uid)()
	p, err := s.Store.GetProfile(ctx, uid)
	if errors.Is(err, store.ErrNotFound) || (err == nil && p.Status == store.ProfileDeleting) {
		return s.profileNotFound(uid)
	}
	if err != nil {
		return err
	}
	// The id comes from the client, so a company is created only when it is
	// on one of the owner's own jobs, named from that job; otherwise only a
	// company that already exists can be watched.
	name := ""
	if on {
		switch n, err := s.Store.CompanyOnOwnersJob(ctx, uid, p.SubID, companyID); {
		case err == nil:
			name = strings.TrimSpace(n)
			if name == "" {
				name = companyID
			}
		case !errors.Is(err, store.ErrNotFound):
			return err
		}
	}
	if err := s.Store.WatchCompany(ctx, companyID, name, uid, on); errors.Is(err, store.ErrNotFound) {
		return errf("not_found", "no company %s", companyID)
	} else if err != nil {
		return err
	}
	return nil
}

// WatchedCompanies lists the company ids the owner watches.
func (s *Service) WatchedCompanies(ctx context.Context, uid string) ([]string, error) {
	return s.Store.WatchedCompanies(ctx, uid)
}

func (s *Service) ListApplications(ctx context.Context, uid string) ([]store.Application, error) {
	return s.Store.ListApplications(ctx, uid)
}

// --- paste and CV source

type PasteInput struct {
	Title   string  `json:"title"`
	Company string  `json:"company"`
	Text    string  `json:"text"`
	URL     *string `json:"url"`
}

func hexSum(parts ...string) string {
	h := sha256.Sum256([]byte(strings.Join(parts, "")))
	return hex.EncodeToString(h[:])
}

func normWords(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }

// PasteJob publishes a job the owner pasted as an Event (source paste) and
// files it in their apply queue as new. The canonical_key hashes company,
// title and text, so pasting the same ad twice is one Event.
func (s *Service) PasteJob(ctx context.Context, uid string, in PasteInput) (string, error) {
	in.Title, in.Company, in.Text = strings.TrimSpace(in.Title), strings.TrimSpace(in.Company), strings.TrimSpace(in.Text)
	if in.Title == "" || len(in.Title) > 200 || in.Company == "" || len(in.Company) > 200 || in.Text == "" || len(in.Text) > 20000 {
		return "", errf("invalid", "title and company are 1 to 200 characters, text 1 to 20000")
	}
	url := ""
	if in.URL != nil {
		var err error
		if url, err = cleanURL(*in.URL); err != nil {
			return "", err
		}
	}
	key := "paste:" + hexSum(normWords(in.Company), "|", normWords(in.Title), "|", normWords(in.Text))[:16]
	a, err := s.addJob(ctx, uid, ownJob{Source: "paste", Key: key, Title: in.Title, Company: in.Company, Text: in.Text, URL: url, State: "new"})
	return a.EventID, err
}

// cleanURL keeps an http(s) link. The URL ends up in the ICS feed and in
// links; CR/LF and other control characters have no place in it.
func cleanURL(raw string) (string, error) {
	url := strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, raw))
	if len(url) > 2000 {
		return "", errf("invalid", "url is over 2000 characters")
	}
	if url != "" && !strings.HasPrefix(url, "https://") && !strings.HasPrefix(url, "http://") {
		return "", errf("invalid", "url must be http(s)")
	}
	return url, nil
}

// ownJob is a job the owner added by hand (paste or capture).
type ownJob struct {
	Source, Key, Title, Company, CompanyID, Text, URL, Location string
	PublishedAt                                                 time.Time
	State                                                       string
	AppliedAt                                                   *time.Time
}

// addJob publishes j as an Event and files the owner's application in
// j.State. An existing application is kept, except that a capture marked
// applied moves it to applied.
func (s *Service) addJob(ctx context.Context, uid string, j ownJob) (store.Application, error) {
	eventID := hexSum("job:", j.Key)[:16]
	now := s.now().UTC()
	pub := j.PublishedAt
	if pub.IsZero() {
		pub = now
	}
	if j.CompanyID == "" {
		j.CompanyID = normWords(j.Company)
	}
	text := j.Title + "\n" + j.Text
	// The same sections and skills ingest gives a scraped ad (QA C2); skills
	// come from the requirements, or the whole ad when it names none.
	reqs, resps := jobtext.Sections(j.Text)
	src := reqs
	if len(src) == 0 {
		src = []string{text}
	}
	skills := s.Skills.Extract(src)
	ev := map[string]any{
		"event_id": eventID, "source": j.Source, "source_id": eventID, "url": j.URL, "title": j.Title,
		"text": text, "published_at": pub.Format(time.RFC3339), "content_hash": hexSum(text),
		"kind": "job", "lifecycle": "opened", "canonical_key": j.Key,
		"company": map[string]string{"id": j.CompanyID, "name": j.Company},
		"remote":  "unknown", "seniority": "unknown", "apply_url": j.URL, "requirements": reqs,
		"responsibilities": resps, "skills": skills,
		"trace": map[string]string{"published_at": now.Format(time.RFC3339Nano)},
	}
	if j.Location != "" {
		ev["location"] = map[string]string{"raw": j.Location}
	}
	b, _ := json.Marshal(ev)
	defer s.lockUser(uid)()
	if err := s.putJobText(ctx, eventID, j.Title, j.Company, text, reqs); err != nil {
		return store.Application{}, err
	}
	if err := s.Events.Publish(ctx, b); err != nil {
		return store.Application{}, fmt.Errorf("publish %s job: %w", j.Source, err)
	}
	id := store.UserDocID(uid, eventID)
	a, err := s.Store.GetApplication(ctx, id)
	switch {
	case err == nil:
		if j.State != "applied" || a.State == "applied" {
			return a, nil
		}
	case !errors.Is(err, store.ErrNotFound):
		return store.Application{}, err
	default:
		a = store.Application{ID: id, UID: uid, EventID: eventID,
			Event: store.DeliveryEvent{Title: j.Title, URL: j.URL, Source: j.Source, PublishedAt: pub.Format(time.RFC3339), Company: j.Company, ApplyURL: j.URL}}
	}
	a.State, a.UpdatedAt = j.State, now
	if j.State == "applied" {
		at := now
		if j.AppliedAt != nil {
			at = *j.AppliedAt
		}
		a.AppliedAt = &at
	}
	return a, s.Store.PutApplication(ctx, a)
}

// CV returns the owner's stored .tex source.
func (s *Service) CV(ctx context.Context, uid string) (string, error) {
	b, _, err := s.Blob.Get(ctx, cvTexKey(uid))
	if errors.Is(err, blob.ErrNotFound) {
		return "", s.profileNotFound(uid)
	}
	return string(b), err
}
