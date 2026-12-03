package core

import (
	"context"
	"errors"
	"fmt"
	"github.com/esharif20/wavelength/libs/go/jobclass"
	"hash/fnv"
	"log/slog"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/blob"
	"github.com/esharif20/wavelength/services/api/internal/index"
	"github.com/esharif20/wavelength/services/api/internal/store"
	"github.com/esharif20/wavelength/services/api/internal/tailor"
	"github.com/esharif20/wavelength/services/api/internal/vec"
)

// CVParser turns a CV .tex into bullets and profile fields (tailor /parse).
type CVParser interface {
	Parse(ctx context.Context, tex string) (tailor.Parsed, error)
}

// JobFields are the values Rules.Fields may hold; a new profile allows all.
var JobFields = []string{"software", "data", "ml", "security", "infra"}

const (
	// DefaultProfileThreshold comes from calibrating the owner's CV against
	// 511 live jobs; research subscriptions keep DefaultThreshold.
	DefaultProfileThreshold = 0.69
	DefaultDailyCap         = 8
	DefaultRadar            = "tech"
	maxCVBytes              = 200 << 10
	// ProfileTTL: profiles idle this long are deleted with their CV.
	ProfileTTL = 90 * 24 * time.Hour
	// touchEvery bounds last_active_at writes to one an hour per profile.
	touchEvery = time.Hour
)

func privatePrefix(uid string) string { return "private/" + uid + "/" }
func cvTexKey(uid string) string      { return privatePrefix(uid) + "cv.tex" }
func cvVecKey(uid string) string      { return privatePrefix(uid) + "cv.f32" }
func targetVecKey(uid string) string  { return privatePrefix(uid) + "target.f32" }

// Seniority order used by the matcher's seniority_max rule.
var seniorities = []string{"intern", "grad", "junior", "mid", "senior"}

// seniorityMax allows one level above the CV's own, so a graduate still sees
// junior roles; unknown seniority sets no limit.
func seniorityMax(s string) string {
	for i, x := range seniorities {
		if x == s {
			return seniorities[min(i+1, len(seniorities)-1)]
		}
	}
	return ""
}

// countries maps location words a CV uses to ISO 3166 codes, for the
// matcher's country rule. Unrecognised locations set no country.
var countries = map[string]string{
	"uk": "GB", "united kingdom": "GB", "england": "GB", "scotland": "GB", "wales": "GB", "great britain": "GB",
	"london": "GB", "manchester": "GB", "edinburgh": "GB", "cambridge": "GB", "oxford": "GB", "bristol": "GB",
	"birmingham": "GB", "leeds": "GB", "glasgow": "GB", "gb": "GB",
	"usa": "US", "united states": "US", "us": "US", "new york": "US", "san francisco": "US",
	"ireland": "IE", "dublin": "IE", "germany": "DE", "berlin": "DE", "france": "FR", "paris": "FR",
	"netherlands": "NL", "amsterdam": "NL", "canada": "CA", "toronto": "CA",
}

func countryOf(locations []string) string {
	for _, l := range locations {
		for _, part := range strings.FieldsFunc(strings.ToLower(l), func(r rune) bool { return r == ',' || r == '/' || r == '(' || r == ')' }) {
			if c, ok := countries[strings.TrimSpace(part)]; ok {
				return c
			}
		}
	}
	return ""
}

func bulletVecKey(uid string) string { return privatePrefix(uid) + "bullets.f32" }

// embedBullets embeds each bullet on its own and returns the vectors and
// their normalised mean, the CV vector. Embedding the CV as one text would
// not work: bge-small truncates at 512 tokens, so it would only see the top
// of the page.
func (s *Service) embedBullets(ctx context.Context, bs []store.Bullet) ([][]float64, []float64, error) {
	texts := make([]string, len(bs))
	for i, b := range bs {
		texts[i] = b.Text
	}
	vs, err := s.Embed.Embed(ctx, texts)
	if err != nil {
		return nil, nil, fmt.Errorf("embed: %w", err)
	}
	if len(vs) != len(bs) {
		return nil, nil, fmt.Errorf("embed: %d vectors for %d bullets", len(vs), len(bs))
	}
	mean := make([]float64, vec.Dim)
	for _, v := range vs {
		if len(v) != vec.Dim {
			return nil, nil, fmt.Errorf("embed: %d dims", len(v))
		}
		for j := range mean {
			mean[j] += v[j]
		}
	}
	cv, _ := vec.Normalize(mean)
	return vs, cv, nil
}

// MixBase is the profile subscription's base vector:
// normalize((1−stretch)·cv + stretch·target), where cv is the normalised
// mean of the bullet vectors. Without a target it is cv.
func MixBase(cv, target []float64, stretch float64) []float64 {
	if target == nil {
		stretch = 0
	}
	out := make([]float64, len(cv))
	for i := range cv {
		out[i] = (1 - stretch) * cv[i]
		if target != nil {
			out[i] += stretch * target[i]
		}
	}
	u, _ := vec.Normalize(out)
	return u
}

// targetVec is the target role's vector, nil when there is no target role:
// an empty role must not pull the profile anywhere, even if a vector from
// an earlier role is still stored (JR-41).
func (s *Service) targetVec(ctx context.Context, uid, role string) ([]float64, error) {
	if strings.TrimSpace(role) == "" {
		return nil, nil
	}
	return s.getVec(ctx, targetVecKey(uid))
}

func (s *Service) lockUser(uid string) func() {
	h := fnv.New32a()
	_, _ = h.Write([]byte(uid))
	m := &s.ulocks[h.Sum32()%lockStripes]
	m.Lock()
	return m.Unlock
}

func (s *Service) getVec(ctx context.Context, key string) ([]float64, error) {
	b, _, err := s.Blob.Get(ctx, key)
	if errors.Is(err, blob.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	rows, err := vec.DecodeF32(b, vec.Dim)
	if err != nil || len(rows) != 1 {
		return nil, fmt.Errorf("vector %s: %v", key, err)
	}
	return rows[0], nil
}

func (s *Service) embedOne(ctx context.Context, text string) ([]float64, error) {
	vs, err := s.Embed.Embed(ctx, []string{text})
	if err != nil {
		return nil, fmt.Errorf("embed: %w", err)
	}
	if len(vs) != 1 || len(vs[0]) != vec.Dim {
		return nil, fmt.Errorf("embed: bad vector")
	}
	return vs[0], nil
}

// putProfileSub writes the profile subscription's base vector, index row and
// document under the subscription's lock, so a delivery sees either the old
// or the new state, never a mix.
func (s *Service) putProfileSub(ctx context.Context, sub store.Subscription, base []float64, create bool) (store.Subscription, error) {
	defer s.lockSub(sub.ID)()
	s.ownDirs(ctx, &sub, base)
	s.calibrate(ctx, &sub, base)
	if err := s.Blob.Put(ctx, baseKey(sub.ID), vec.EncodeF32(base)); err != nil {
		return sub, err
	}
	sub.BaseVectorURI = s.Blob.URI(baseKey(sub.ID))
	s.forget(sub.ID)
	v, err := s.Index.Apply(ctx, index.Change{Upserts: []index.Entry{s.entry(sub, base)}})
	if err != nil {
		return sub, err
	}
	sub.IndexVersion = v
	sub.UpdatedAt = s.now().UTC()
	if create {
		err = s.Store.CreateSubscription(ctx, sub)
	} else {
		err = s.Store.UpdateSubscription(ctx, sub)
	}
	if err != nil {
		return sub, err
	}
	// Not remember(): a profile's cache entry also needs its cv and target
	// vectors, which the next lookup loads.
	s.forget(sub.ID)
	return sub, nil
}

func subText(p store.Profile) string {
	if p.TargetRole != "" {
		return "Job profile: " + p.TargetRole
	}
	return "Job profile from CV"
}

// UploadCV parses the .tex (tailor, never TeX), stores it privately, and
// creates or updates the owner's profile and its profile subscription.
// Dials already set (target role, stretch, weights, threshold, daily cap,
// remote_ok) survive a re-upload.
func (s *Service) UploadCV(ctx context.Context, uid, tex string) (store.Profile, error) {
	if strings.TrimSpace(tex) == "" || len(tex) > maxCVBytes {
		return store.Profile{}, errf("invalid", "tex must be 1 byte to 200 KB")
	}
	parsed, err := s.Tailor.Parse(ctx, tex)
	if errors.Is(err, tailor.ErrInvalid) {
		return store.Profile{}, errf("invalid", "%v", err)
	}
	if err != nil {
		return store.Profile{}, err
	}
	if len(parsed.Bullets) == 0 {
		return store.Profile{}, errf("invalid", "no bullets found in the CV")
	}
	defer s.lockUser(uid)()
	now := s.now().UTC()
	p, err := s.Store.GetProfile(ctx, uid)
	create := errors.Is(err, store.ErrNotFound)
	if err != nil && !create {
		return p, err
	}
	if create {
		p = store.Profile{UID: uid, RadarID: DefaultRadar, Weights: map[string]float64{}, Threshold: DefaultProfileThreshold,
			DailyCap: DefaultDailyCap, RemoteOK: true, SubID: newID(), Status: "pending", LastActiveAt: now}
		// Written before anything else, so if a later step fails the cv.tex
		// and vectors still have a profile that expiry and DELETE can find,
		// and a retry reuses this SubID instead of minting a second one.
		if err := s.Store.PutProfile(ctx, p); err != nil {
			return p, err
		}
	}
	p.UID = uid
	p.Bullets, p.Skills, p.Locations = parsed.Bullets, parsed.Skills, parsed.Locations
	p.Seniority = parsed.Seniority
	if p.Seniority == "" {
		p.Seniority = "unknown"
	}
	p.VisaNeeded = parsed.VisaNeeded != nil && *parsed.VisaNeeded
	p.LastActiveAt = now

	if err := s.Blob.Put(ctx, cvTexKey(uid), []byte(tex)); err != nil {
		return p, err
	}
	p.CVURI = s.Blob.URI(cvTexKey(uid))
	bvs, cv, err := s.embedBullets(ctx, p.Bullets)
	if err != nil {
		return p, err
	}
	// Row order = p.Bullets order; requirement_fit reads them back by index.
	if err := s.Blob.Put(ctx, bulletVecKey(uid), vec.EncodeF32(bvs...)); err != nil {
		return p, err
	}
	s.forgetBullets(uid)
	if err := s.Blob.Put(ctx, cvVecKey(uid), vec.EncodeF32(cv)); err != nil {
		return p, err
	}
	// JR-43: a profile with no target role takes the CV's own (the owner's
	// choice, once set, is never replaced by an upload).
	if p.TargetRole == "" && parsed.TargetRole != nil && strings.TrimSpace(*parsed.TargetRole) != "" {
		role := strings.TrimSpace(*parsed.TargetRole)
		t, err := s.embedOne(ctx, role)
		if err != nil {
			return p, err
		}
		if err := s.Blob.Put(ctx, targetVecKey(uid), vec.EncodeF32(t)); err != nil {
			return p, err
		}
		p.TargetRole, p.TargetVectorURI = role, s.Blob.URI(targetVecKey(uid))
	}
	target, err := s.targetVec(ctx, uid, p.TargetRole)
	if err != nil {
		return p, err
	}

	rules := &store.Rules{Country: countryOf(p.Locations), SeniorityMax: seniorityMax(p.Seniority), VisaNeeded: p.VisaNeeded,
		RemoteOK: p.RemoteOK, Fields: append([]string(nil), JobFields...)}
	sub := store.Subscription{ID: p.SubID, OwnerUID: uid, Kind: store.KindProfile, CreatedAt: now}
	createSub := false
	{
		old, err := s.Store.GetSubscription(ctx, p.SubID)
		switch {
		case errors.Is(err, store.ErrNotFound) || (err == nil && s.isGone(p.SubID)):
			// The subscription is missing (first upload, or a DELETE failed
			// part-way) or a DELETE has started on it. A tombstoned id never
			// gets deliveries again in this process, so finish removing it
			// and rebuild under a fresh id.
			if err == nil {
				if err := s.DeleteSubscription(ctx, p.SubID, uid); err != nil {
					return p, err
				}
			}
			if s.isGone(p.SubID) {
				p.SubID = newID()
				sub.ID = p.SubID
			}
			createSub = true
		case err != nil:
			return p, err
		default:
			sub = old
			// A re-upload re-derives country, seniority and visa from the
			// new CV, but keeps the fields the owner chose.
			if old.Rules != nil && old.Rules.Fields != nil {
				rules.Fields = old.Rules.Fields
			}
			// Role types are the owner's choice, never read from the CV.
			if old.Rules != nil {
				rules.RoleTypes = old.Rules.RoleTypes
			}
		}
	}
	sub.Text, sub.Weights, sub.Threshold, sub.Rules, sub.Stretch = subText(p), p.Weights, p.Threshold, rules, p.Stretch
	sub.PickK = p.PickK
	sub, err = s.putProfileSub(ctx, sub, MixBase(cv, target, p.Stretch), createSub)
	if err != nil {
		return p, err
	}
	p.Threshold = sub.Threshold // calibrated, unless manual
	p.Status = "ready"
	if err := s.Store.PutProfile(ctx, p); err != nil {
		return p, err
	}
	p.Rules, p.OwnSpokes = rules, sub.Spokes
	return p, nil
}

func (s *Service) profileNotFound(uid string) error {
	return ErrNoProfile
}

// ErrNoProfile is the account with no CV uploaded yet. GET /profile
// answers it as 404 not_found (the web's "upload a CV" signal); the other
// owner reads answer an empty 200 (e2e-live #25).
var ErrNoProfile = &Error{Code: "not_found", Message: "no profile yet: upload a CV first"}

// GetProfile returns the caller's profile with its rules and records the
// visit (last_active_at) so it does not expire.
func (s *Service) GetProfile(ctx context.Context, uid string) (store.Profile, error) {
	defer s.lockUser(uid)()
	p, err := s.Store.GetProfile(ctx, uid)
	if errors.Is(err, store.ErrNotFound) {
		return p, s.profileNotFound(uid)
	}
	if err != nil {
		return p, err
	}
	if p.Avoid == nil {
		p.Avoid = []store.Spoke{}
	}
	if p.Learn == nil {
		p.Learn = []string{}
	}
	if s.now().Sub(p.LastActiveAt) > touchEvery {
		// Only last_active_at, and never creating: a full write here could
		// bring back a profile a DELETE just removed, or overwrite bullets
		// a concurrent upload just wrote.
		p.LastActiveAt = s.now().UTC()
		if err := s.Store.TouchProfile(ctx, uid, p.LastActiveAt); errors.Is(err, store.ErrNotFound) {
			return p, s.profileNotFound(uid)
		} else if err != nil {
			return p, err
		}
	}
	if sub, err := s.Store.GetSubscription(ctx, p.SubID); err == nil {
		p.Rules, p.OwnSpokes = sub.Rules, sub.Spokes
	}
	return p, nil
}

// ProfileInput is the body of PATCH /profile. Rules replace the whole set.
type ProfileInput struct {
	TargetRole *string            `json:"target_role"`
	Stretch    *float64           `json:"stretch"`
	Weights    map[string]float64 `json:"weights"`
	Threshold  *float64           `json:"threshold"`
	// PickK is "how picky" as a rank: the bar is the k-th best score of
	// the profile's month. Threshold instead sets a manual bar.
	PickK    *int         `json:"pick_k"`
	DailyCap *int         `json:"daily_cap"`
	Rules    *store.Rules `json:"rules"`
}

func validRules(r *store.Rules) error {
	if r == nil {
		return nil
	}
	if r.SeniorityMax != "" && seniorityMax(r.SeniorityMax) == "" {
		return errf("invalid", "seniority_max must be one of %s", strings.Join(seniorities, "|"))
	}
	if r.Country != "" && len(r.Country) != 2 {
		return errf("invalid", "country must be an ISO 3166 alpha-2 code")
	}
	for _, f := range r.Fields {
		if !slices.Contains(JobFields, f) {
			return errf("invalid", "fields must be from %s", strings.Join(JobFields, "|"))
		}
	}
	for _, t := range r.RoleTypes {
		if !slices.Contains(jobclass.RoleTypes, t) {
			return errf("invalid", "role_types must be from %s", strings.Join(jobclass.RoleTypes, "|"))
		}
	}
	return nil
}

// PatchProfile changes the dials and rewrites the profile subscription
// (base mix, steering, threshold, rules) into a new index version.
func (s *Service) PatchProfile(ctx context.Context, uid string, in ProfileInput) (store.Profile, int, error) {
	if in.TargetRole != nil && len(strings.TrimSpace(*in.TargetRole)) > 200 {
		return store.Profile{}, 0, errf("invalid", "target_role is at most 200 characters")
	}
	if in.Stretch != nil && (math.IsNaN(*in.Stretch) || *in.Stretch < 0 || *in.Stretch > 1) {
		return store.Profile{}, 0, errf("invalid", "stretch must be in [0, 1]")
	}
	if in.DailyCap != nil && (*in.DailyCap < 1 || *in.DailyCap > 50) {
		return store.Profile{}, 0, errf("invalid", "daily_cap must be 1 to 50")
	}
	// Weights are checked once the subscription is loaded: own spokes are
	// valid weight keys for this profile only.
	if err := s.validate(Input{Threshold: in.Threshold, PickK: in.PickK}); err != nil {
		return store.Profile{}, 0, err
	}
	if err := validRules(in.Rules); err != nil {
		return store.Profile{}, 0, err
	}
	defer s.lockUser(uid)()
	p, err := s.Store.GetProfile(ctx, uid)
	if errors.Is(err, store.ErrNotFound) {
		return p, 0, s.profileNotFound(uid)
	}
	if err != nil {
		return p, 0, err
	}
	sub, err := s.Store.GetSubscription(ctx, p.SubID)
	if errors.Is(err, store.ErrNotFound) {
		return p, 0, errf("not_found", "profile subscription missing: upload the CV again")
	}
	if err != nil {
		return p, 0, err
	}
	if set := s.ConceptsFor(sub); set != nil {
		var dropped []string
		if in.Weights, dropped = set.Known(in.Weights); len(dropped) > 0 {
			slog.WarnContext(ctx, "profile: dropping unknown weights", "ids", dropped)
		}
		if err := set.Validate(in.Weights); err != nil {
			return p, 0, errf("invalid", "%v", err)
		}
	}
	cv, err := s.getVec(ctx, cvVecKey(uid))
	if err != nil {
		return p, 0, err
	}
	if cv == nil {
		return p, 0, errf("not_found", "CV vector missing: upload the CV again")
	}
	if in.TargetRole != nil && strings.TrimSpace(*in.TargetRole) != p.TargetRole {
		p.TargetRole = strings.TrimSpace(*in.TargetRole)
		if p.TargetRole == "" {
			if err := s.Blob.Delete(ctx, targetVecKey(uid)); err != nil {
				return p, 0, err
			}
			p.TargetVectorURI = ""
		} else {
			t, err := s.embedOne(ctx, p.TargetRole)
			if err != nil {
				return p, 0, err
			}
			if err := s.Blob.Put(ctx, targetVecKey(uid), vec.EncodeF32(t)); err != nil {
				return p, 0, err
			}
			p.TargetVectorURI = s.Blob.URI(targetVecKey(uid))
		}
	}
	target, err := s.targetVec(ctx, uid, p.TargetRole)
	if err != nil {
		return p, 0, err
	}
	if in.Stretch != nil {
		p.Stretch = *in.Stretch
	}
	if in.Threshold != nil {
		p.Threshold, p.PickK = *in.Threshold, ManualBar
	}
	if in.PickK != nil {
		p.PickK = *in.PickK
	}
	if in.DailyCap != nil {
		p.DailyCap = *in.DailyCap
	}
	if in.Weights != nil {
		p.Weights = map[string]float64{}
		for k, v := range in.Weights {
			if v != 0 {
				p.Weights[k] = v
			}
		}
	}
	if in.Rules != nil {
		r := *in.Rules
		sub.Rules = &r
		p.VisaNeeded, p.RemoteOK = r.VisaNeeded, r.RemoteOK
	}
	p.LastActiveAt = s.now().UTC()
	sub.Text, sub.Weights, sub.Threshold, sub.Stretch = subText(p), p.Weights, p.Threshold, p.Stretch
	sub.PickK = p.PickK
	sub, err = s.putProfileSub(ctx, sub, MixBase(cv, target, p.Stretch), false)
	if err != nil {
		return p, 0, err
	}
	p.Threshold = sub.Threshold // calibrated, unless manual
	if err := s.Store.PutProfile(ctx, p); err != nil {
		return p, 0, err
	}
	p.Rules, p.OwnSpokes = sub.Rules, sub.Spokes
	return p, sub.IndexVersion, nil
}

// DeleteProfile removes everything the Job Radar holds for uid: the profile
// subscription (index row, deliveries, base vector), the private GCS prefix
// (cv.tex, vectors, tailored PDFs), applications, tailorings and finally the
// profile document. The document goes last, so a DELETE that failed
// part-way can be retried; a missing profile still cleans up the rest.
func (s *Service) DeleteProfile(ctx context.Context, uid string) error {
	defer s.lockUser(uid)()
	return s.deleteProfileLocked(ctx, uid)
}

func (s *Service) deleteProfileLocked(ctx context.Context, uid string) error {
	subIDs := map[string]bool{}
	p, err := s.Store.GetProfile(ctx, uid)
	switch {
	case err == nil:
		if p.SubID != "" {
			subIDs[p.SubID] = true
		}
		// Marked first: the tailor service writes a tailoring only in a transaction
		// that sees a profile not being deleted, so none lands after the cascade
		// below has removed the tailorings.
		if p.Status != store.ProfileDeleting {
			p.Status = store.ProfileDeleting
			if err := s.Store.PutProfile(ctx, p); err != nil {
				return err
			}
		}
	case !errors.Is(err, store.ErrNotFound):
		return err
	}
	// First, so a revoke Google refuses fails the delete before anything else
	// goes: a retry then finds the stored token to revoke again.
	if s.GoogleDelete != nil {
		if err := s.GoogleDelete(ctx, uid); err != nil {
			return err
		}
	}
	subs, err := s.Store.ListSubscriptions(ctx, uid)
	if err != nil {
		return err
	}
	// Every subscription the owner made goes, watched searches included:
	// they hold the owner's query text and uid (QA B6).
	for _, sub := range subs {
		subIDs[sub.ID] = true
	}
	for id := range subIDs {
		if err := s.DeleteSubscription(ctx, id, uid); err != nil {
			return err
		}
	}
	if err := s.Blob.DeletePrefix(ctx, privatePrefix(uid)); err != nil {
		return err
	}
	if err := s.Store.DeleteApplications(ctx, uid); err != nil {
		return err
	}
	if err := s.Store.UnwatchAll(ctx, uid); err != nil {
		return err
	}
	if err := s.Store.DeleteTailorings(ctx, uid); err != nil {
		return err
	}
	// Firestore keeps subcollections when their parent doc goes.
	if err := s.Store.DeleteDevices(ctx, uid); err != nil {
		return err
	}
	if err := s.Store.DeletePushMarkers(ctx, uid); err != nil {
		return err
	}
	if err := s.Store.DeleteSightings(ctx, uid); err != nil {
		return err
	}
	if err := s.Store.DeleteLabels(ctx, uid); err != nil {
		return err
	}
	if s.MailDelete != nil {
		if err := s.MailDelete(ctx, uid); err != nil {
			return err
		}
	}
	// Its Gmail addresses are free for whoever proves them next.
	for _, a := range p.EmailIngestAddresses {
		if err := s.release(ctx, a, uid); err != nil {
			return err
		}
	}
	s.forgetBullets(uid)
	if err := s.Store.DeleteProfile(ctx, uid); err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}
	return nil
}

// ExpireProfiles deletes profiles idle for ProfileTTL, with the same cascade
// as DELETE /profile. Each profile is re-checked under its lock, so one used
// since the list is kept, and a failing profile does not stop the rest: it
// returns how many it deleted and every error, joined.
func (s *Service) ExpireProfiles(ctx context.Context) (int, error) {
	cutoff := s.now().Add(-ProfileTTL)
	uids, err := s.Store.ListInactiveProfiles(ctx, cutoff)
	if err != nil {
		return 0, err
	}
	n := 0
	var errs []error
	for _, uid := range uids {
		deleted, err := s.expireOne(ctx, uid, cutoff)
		if err != nil {
			errs = append(errs, fmt.Errorf("expire %s: %w", uid, err))
		}
		if deleted {
			n++
		}
	}
	return n, errors.Join(errs...)
}

func (s *Service) expireOne(ctx context.Context, uid string, cutoff time.Time) (bool, error) {
	defer s.lockUser(uid)()
	p, err := s.Store.GetProfile(ctx, uid)
	if errors.Is(err, store.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !p.LastActiveAt.Before(cutoff) {
		return false, nil
	}
	if err := s.deleteProfileLocked(ctx, uid); err != nil {
		return false, err
	}
	return true, nil
}

func (s *Service) forgetBullets(uid string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.bvecs, uid)
}

// explain returns the contributions for an event against a cached
// subscription. For a profile the "base" term is split into "cv" and
// "target": base = mix/N with mix = (1−s)·cv + s·target, so
// e·base/Z = (1−s)(e·cv)/(N·Z) + s(e·target)/(N·Z), and the parts still add
// to the score (up to the float32 rounding of the stored base vector).
func (s *Service) explain(ev []float64, c cached) map[string]float64 {
	_, contrib := s.ConceptsFor(c.sub).Explain(ev, c.base, c.sub.Weights)
	if c.sub.Kind != store.KindProfile || c.cv == nil {
		return contrib
	}
	st := c.sub.Stretch
	if c.target == nil {
		st = 0
	}
	mix := make([]float64, len(c.cv))
	for i := range mix {
		mix[i] = (1 - st) * c.cv[i]
		if c.target != nil {
			mix[i] += st * c.target[i]
		}
	}
	_, n := vec.Normalize(mix)
	_, z := s.ConceptsFor(c.sub).Steer(c.base, c.sub.Weights)
	if n == 0 || z == 0 {
		return contrib
	}
	delete(contrib, "base")
	contrib["cv"] = (1 - st) * vec.Dot(ev, c.cv) / (n * z)
	contrib["target"] = 0
	if c.target != nil {
		contrib["target"] = st * vec.Dot(ev, c.target) / (n * z)
	}
	return contrib
}
