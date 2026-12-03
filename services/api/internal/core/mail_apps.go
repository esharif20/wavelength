package core

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"regexp"
	"slices"
	"strings"

	"github.com/esharif20/wavelength/services/api/internal/store"
)

// MailUpdate is what one recruiting email says about an application
// (JR-70). Label is applied|assessment|interview|offer|rejected.
type MailUpdate struct {
	Label   string
	Company string
	Role    string
	// Auto is true only for a rules verdict from a known ATS or assessment
	// platform sender: the one case that may change an application without
	// the owner. Anything the model read is never Auto.
	Auto bool
	// Why is the proposal reason when Auto is false ("model", "sender").
	Why  string
	Note store.MailNote
	// ApplicationID, when set, is the application the owner confirmed.
	ApplicationID string
}

// MailResult says what ApplyMail did. Proposal means nothing changed: the
// owner confirms or dismisses it in the Queue.
type MailResult struct {
	ApplicationID string
	// Candidates are the applications an ambiguous mail matched.
	Candidates []string
	Proposal   bool
	// Reason says why a mail became a proposal (model, sender, outcome,
	// ambiguous, no_match, state) or why it changed nothing (same_state).
	Reason string
	Moved  bool
}

// mailRank orders the states an email can move an application through; an
// email never moves one backwards.
var mailRank = map[string]int{"new": 0, "shortlist": 1, "tailoring": 2, "ready": 3, "applied": 4, "assessment": 5, "interview": 6}

// MailOwnerActive is nil when uid's profile exists, is not being deleted,
// and still has accountID connected. The mail consumer checks it before
// any model call or write, so mail queued before "Delete my data" or an
// account's removal is dropped.
func (s *Service) MailOwnerActive(ctx context.Context, uid, accountID string) error {
	p, err := s.Store.GetProfile(ctx, uid)
	if errors.Is(err, store.ErrNotFound) || (err == nil && p.Status == store.ProfileDeleting) {
		return s.profileNotFound(uid)
	}
	if err != nil {
		return err
	}
	foldLegacyToken(&p, s.now())
	if findAccount(&p, accountID) == nil {
		return errf("not_found", "that Gmail account is no longer connected")
	}
	return nil
}

// ApplyMail applies a recruiting email to the owner's applications,
// matched by company (role narrows). Without confirm it changes an
// application only for an Auto update that moves an existing "applied"
// application to assessment or interview, or adds a note at the state it
// already has; everything else, every offer and rejection included,
// becomes a proposal. confirm applies a proposal the owner accepted; with
// no matching application it creates one "from email".
func (s *Service) ApplyMail(ctx context.Context, uid string, u MailUpdate, confirm bool) (MailResult, error) {
	if _, ok := mailRank[u.Label]; !ok && u.Label != "offer" && u.Label != "rejected" {
		return MailResult{}, errf("invalid", "label %q cannot change an application", u.Label)
	}
	defer s.lockUser(uid)()
	p, err := s.Store.GetProfile(ctx, uid)
	if errors.Is(err, store.ErrNotFound) || (err == nil && p.Status == store.ProfileDeleting) {
		return MailResult{}, s.profileNotFound(uid)
	}
	if err != nil {
		return MailResult{}, err
	}
	var a store.Application
	found := false
	if u.ApplicationID != "" {
		a, err = s.Store.GetApplication(ctx, u.ApplicationID)
		if errors.Is(err, store.ErrNotFound) || (err == nil && a.UID != uid) {
			return MailResult{}, errf("not_found", "no such application")
		}
		if err != nil {
			return MailResult{}, err
		}
		found = true
	} else {
		apps, err := s.Store.ListApplications(ctx, uid)
		if err != nil {
			return MailResult{}, err
		}
		matches := matchCompany(apps, u.Company, u.Role)
		switch {
		case len(matches) == 1:
			a, found = matches[0], true
		case len(matches) > 1 && confirm:
			return MailResult{}, errf("invalid", "choose which application this email is about")
		case len(matches) > 1:
			ids := make([]string, len(matches))
			for i, m := range matches {
				ids[i] = m.ID
			}
			return MailResult{Proposal: true, Reason: "ambiguous", Candidates: ids}, nil
		}
	}
	res := MailResult{ApplicationID: a.ID}
	if !confirm {
		switch {
		case u.Label == "offer" || u.Label == "rejected":
			res.Proposal, res.Reason = true, "outcome"
		case !u.Auto:
			res.Proposal, res.Reason = true, u.Why
		case !found:
			res.Proposal, res.Reason = true, "no_match"
		case u.Label == a.State:
			res.Reason = "same_state"
		case a.State == "applied" && (u.Label == "assessment" || u.Label == "interview"):
		default:
			res.Proposal, res.Reason = true, "state"
		}
		if res.Proposal {
			return res, nil
		}
	}
	now := s.now().UTC()
	if !found {
		if strings.TrimSpace(u.Company) == "" {
			return MailResult{}, errf("invalid", "a company is needed to create an application")
		}
		eventID := mailEventID(u.Company, u.Role)
		a = store.Application{ID: store.UserDocID(uid, eventID), UID: uid, EventID: eventID, FromEmail: true,
			Event: store.DeliveryEvent{Title: u.Role, Company: strings.TrimSpace(u.Company), Source: "email"}}
		if existing, err := s.Store.GetApplication(ctx, a.ID); err == nil {
			a = existing
		} else if !errors.Is(err, store.ErrNotFound) {
			return MailResult{}, err
		}
		res.ApplicationID = a.ID
	}
	note := u.Note
	note.At = now
	a.Mail = &note
	switch u.Label {
	case "offer", "rejected":
		o := u.Label
		a.Outcome = &o
		res.Moved = true
	default:
		if a.State == "" || a.State == "skipped" || mailRank[u.Label] > mailRank[a.State] {
			a.State = u.Label
			res.Moved = true
		}
	}
	if a.State == "" {
		// A new application whose first email is an outcome.
		a.State = "applied"
		res.Moved = true
	}
	if mailRank[a.State] >= mailRank["applied"] && a.AppliedAt == nil {
		a.AppliedAt = &now
	}
	a.UpdatedAt = now
	return res, s.Store.PutApplication(ctx, a)
}

var nonWord = regexp.MustCompile(`[^a-z0-9]+`)

// companySuffix are legal-form words that differ between a job board and
// an email ("Acme Ltd" vs "Acme").
var companySuffix = regexp.MustCompile(`\b(ltd|limited|plc|inc|llc|llp|gmbh|corp|corporation|group|uk|the|co)\b`)

func companyWords(c string) []string {
	return strings.Fields(nonWord.ReplaceAllString(companySuffix.ReplaceAllString(strings.ToLower(c), " "), " "))
}

func normCompany(c string) string {
	c = strings.ToLower(c)
	c = companySuffix.ReplaceAllString(c, " ")
	return nonWord.ReplaceAllString(c, "")
}

// matchCompany returns the applications at company, narrowed by role words
// when several match; most recently updated first (ListApplications' order).
func matchCompany(apps []store.Application, company, role string) []store.Application {
	key := normCompany(company)
	if key == "" {
		return nil
	}
	var out []store.Application
	for _, a := range apps {
		if normCompany(a.Event.Company) == key {
			out = append(out, a)
		}
	}
	if len(out) == 0 {
		// A name read from a subject can carry trailing words ("Globex
		// reminder"): accept an application whose company is the leading
		// words of it.
		mw := companyWords(company)
		for _, a := range apps {
			if aw := companyWords(a.Event.Company); len(aw) > 0 && len(aw) < len(mw) && slices.Equal(aw, mw[:len(aw)]) && len(strings.Join(aw, "")) >= 3 {
				out = append(out, a)
			}
		}
	}
	if len(out) <= 1 || strings.TrimSpace(role) == "" {
		return out
	}
	r := normCompany(role)
	var narrowed []store.Application
	for _, a := range out {
		if t := normCompany(a.Event.Title); t != "" && (strings.Contains(t, r) || strings.Contains(r, t)) {
			narrowed = append(narrowed, a)
		}
	}
	if len(narrowed) > 0 {
		return narrowed
	}
	return out
}

// mailEventID names an application created from email, stable per company
// and role so a second email about it finds the same one.
func mailEventID(company, role string) string {
	h := sha1.Sum([]byte(normCompany(company) + "|" + normCompany(role)))
	return "mail-" + hex.EncodeToString(h[:8])
}

// MailError is a core error with code, for the mail package.
func MailError(code, msg string) error { return errf(code, "%s", msg) }

// MailApplications lists the owner's applications (the calendar reads the
// mail notes on them).
func (s *Service) MailApplications(ctx context.Context, uid string) ([]store.Application, error) {
	return s.Store.ListApplications(ctx, uid)
}

// AckCalendar records that accountID's script wrote (or deleted) the
// event kind for an application, and when that account last wrote.
func (s *Service) AckCalendar(ctx context.Context, uid, accountID, appID, kind string, e store.CalendarEntry) error {
	err := func() error {
		defer s.lockUser(uid)()
		a, err := s.Store.GetApplication(ctx, appID)
		if errors.Is(err, store.ErrNotFound) || (err == nil && a.UID != uid) {
			return errf("not_found", "no such application")
		}
		if err != nil {
			return err
		}
		if a.Calendar == nil {
			a.Calendar = map[string]store.CalendarEntry{}
		}
		e.WrittenBy, e.WrittenAt = accountID, s.now().UTC()
		a.Calendar[kind] = e
		return s.Store.PutApplication(ctx, a)
	}()
	if err != nil {
		return err
	}
	now := s.now().UTC()
	return s.editEmailAccounts(ctx, uid, func(p *store.Profile) error {
		if a := findAccount(p, accountID); a != nil {
			a.LastWrittenAt = &now
		}
		return nil
	})
}
