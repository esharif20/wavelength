package core

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	netmail "net/mail"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/esharif20/wavelength/services/api/internal/store"
)

// An email-ingest token (JR-34, one per Gmail account since JR-70) is the
// only credential an owner's Gmail Apps Script holds, so it is minted,
// rotated and stored like the calendar token: long, random, and only its
// sha256 is kept on the profile.

// ErrEmailAccountLimit is returned when a profile already has
// store.MaxEmailAccounts accounts.
var ErrEmailAccountLimit = errf("limit", "at most %d Gmail accounts; delete one first", store.MaxEmailAccounts)

const maxLabelRunes = 40

// EmailAccounts lists the owner's Gmail accounts (a JR-34 token shows as one
// account labelled "Gmail").
func (s *Service) EmailAccounts(ctx context.Context, uid string) ([]store.EmailAccount, error) {
	p, err := s.Store.GetProfile(ctx, uid)
	if errors.Is(err, store.ErrNotFound) || (err == nil && p.Status == store.ProfileDeleting) {
		return nil, s.profileNotFound(uid)
	}
	if err != nil {
		return nil, err
	}
	foldLegacyToken(&p, s.now())
	if p.EmailAccounts == nil {
		return []store.EmailAccount{}, nil
	}
	return p.EmailAccounts, nil
}

// AddEmailAccount connects one more Gmail account. With an address the
// account is keyless: its script proves itself with a Google ID token for
// that address, so no token is minted. Without one, it returns a token,
// shown once (the setup used before keyless, kept as a fallback). The first
// account also creates calendar events.
func (s *Service) AddEmailAccount(ctx context.Context, uid, label, address string) (store.EmailAccount, string, error) {
	var acct store.EmailAccount
	var token string
	addr, err := cleanAddress(address)
	if err != nil {
		return acct, "", err
	}
	if addr != "" {
		// One address, one owner: otherwise a verified token could name two
		// profiles. Checked again inside the edit for this profile.
		other, err := s.Store.ProfileByEmailAddress(ctx, addr)
		if err == nil && other.UID != uid {
			return acct, "", errf("conflict", "that Gmail address is connected to another profile")
		} else if err != nil && !errors.Is(err, store.ErrNotFound) {
			return acct, "", err
		}
	}
	err = s.editEmailAccounts(ctx, uid, func(p *store.Profile) error {
		if len(p.EmailAccounts) >= store.MaxEmailAccounts {
			return ErrEmailAccountLimit
		}
		l, err := cleanLabel(label, fmt.Sprintf("Gmail %d", len(p.EmailAccounts)+1))
		if err != nil {
			return err
		}
		for _, a := range p.EmailAccounts {
			if addr != "" && a.Address == addr {
				return errf("conflict", "%s is already connected", addr)
			}
		}
		id, err := randomHex(6)
		if err != nil {
			return err
		}
		acct = store.EmailAccount{ID: id, Label: l, Address: addr, CreatedAt: s.now().UTC(), Calendar: !hasCalendar(p.EmailAccounts)}
		if addr == "" {
			if token, err = newToken(); err != nil {
				return err
			}
			acct.TokenHash = calendarHash(token)
		}
		p.EmailAccounts = append(p.EmailAccounts, acct)
		return nil
	})
	return acct, token, err
}

// RotateEmailAccount replaces one account's token; the old one stops working.
func (s *Service) RotateEmailAccount(ctx context.Context, uid, id string) (string, error) {
	var token string
	err := s.editEmailAccounts(ctx, uid, func(p *store.Profile) error {
		a := findAccount(p, id)
		if a == nil {
			return errf("not_found", "no such Gmail account")
		}
		var err error
		if token, err = newToken(); err != nil {
			return err
		}
		a.TokenHash = calendarHash(token)
		return nil
	})
	return token, err
}

// EmailAccountEdit is a PATCH: nil fields stay as they are. Calendar can
// only be turned on; it moves the calendar role off the other accounts.
type EmailAccountEdit struct {
	Label    *string `json:"label"`
	Calendar *bool   `json:"calendar"`
}

func (s *Service) EditEmailAccount(ctx context.Context, uid, id string, e EmailAccountEdit) (store.EmailAccount, error) {
	var out store.EmailAccount
	err := s.editEmailAccounts(ctx, uid, func(p *store.Profile) error {
		a := findAccount(p, id)
		if a == nil {
			return errf("not_found", "no such Gmail account")
		}
		if e.Label != nil {
			l, err := cleanLabel(*e.Label, "")
			if err != nil {
				return err
			}
			a.Label = l
		}
		if e.Calendar != nil {
			if !*e.Calendar {
				return errf("invalid", "choose another account for calendar events instead")
			}
			for i := range p.EmailAccounts {
				p.EmailAccounts[i].Calendar = p.EmailAccounts[i].ID == id
			}
		}
		out = *findAccount(p, id)
		return nil
	})
	return out, err
}

// DeleteEmailAccount disconnects one account. If it made calendar events,
// the oldest remaining account takes over, so events never stop silently.
func (s *Service) DeleteEmailAccount(ctx context.Context, uid, id string) error {
	return s.editEmailAccounts(ctx, uid, func(p *store.Profile) error {
		kept := p.EmailAccounts[:0]
		found := false
		for _, a := range p.EmailAccounts {
			if a.ID == id {
				found = true
				continue
			}
			kept = append(kept, a)
		}
		if !found {
			return errf("not_found", "no such Gmail account")
		}
		p.EmailAccounts = kept
		if len(kept) > 0 && !hasCalendar(kept) {
			kept[0].Calendar = true
		}
		return nil
	})
}

// NewEmailIngestToken is JR-34's single-token route: it rotates the first
// account's token, connecting one if there is none.
func (s *Service) NewEmailIngestToken(ctx context.Context, uid string) (string, error) {
	var token string
	err := s.editEmailAccounts(ctx, uid, func(p *store.Profile) error {
		var err error
		if token, err = newToken(); err != nil {
			return err
		}
		if len(p.EmailAccounts) > 0 {
			p.EmailAccounts[0].TokenHash = calendarHash(token)
			return nil
		}
		id, err := randomHex(6)
		if err != nil {
			return err
		}
		p.EmailAccounts = []store.EmailAccount{{ID: id, Label: "Gmail", TokenHash: calendarHash(token), CreatedAt: s.now().UTC(), Calendar: true}}
		return nil
	})
	return token, err
}

// DropEmailIngestToken turns email ingest off: every account is disconnected.
func (s *Service) DropEmailIngestToken(ctx context.Context, uid string) error {
	err := s.editEmailAccounts(ctx, uid, func(p *store.Profile) error {
		p.EmailAccounts = nil
		return nil
	})
	var ce *Error
	if errors.As(err, &ce) && ce.Code == "not_found" {
		return nil
	}
	return err
}

// EmailIngestOwner is the uid behind an email-ingest token. An unknown token,
// or a profile being deleted, is unauthenticated.
func (s *Service) EmailIngestOwner(ctx context.Context, token string) (string, error) {
	uid, _, err := s.EmailIngestAccount(ctx, token)
	return uid, err
}

// receivedGrain bounds last_received_at writes to one per account per
// minute, whatever the script sends.
const receivedGrain = time.Minute

// EmailIngestAccount names the owner and account behind a token and records
// that the account just sent mail (Connections shows it as last received).
func (s *Service) EmailIngestAccount(ctx context.Context, token string) (uid, accountID string, err error) {
	if len(token) < 40 || len(token) > 200 {
		return "", "", errf("unauthenticated", "bad email-ingest token")
	}
	h := calendarHash(token)
	p, err := s.Store.ProfileByEmailIngestToken(ctx, h)
	if errors.Is(err, store.ErrNotFound) || (err == nil && p.Status == store.ProfileDeleting) {
		return "", "", errf("unauthenticated", "bad email-ingest token")
	}
	if err != nil {
		return "", "", err
	}
	now := s.now().UTC().Truncate(receivedGrain)
	for _, a := range p.EmailAccounts {
		if a.TokenHash != "" && subtle.ConstantTimeCompare([]byte(a.TokenHash), []byte(h)) == 1 {
			return p.UID, a.ID, s.markReceived(ctx, p.UID, a)
		}
	}
	// A JR-34 token: fold it into an account so it gets a last received too.
	err = s.editEmailAccounts(ctx, p.UID, func(q *store.Profile) error {
		if len(q.EmailAccounts) > 0 {
			q.EmailAccounts[0].LastReceivedAt = &now
			accountID = q.EmailAccounts[0].ID
		}
		return nil
	})
	return p.UID, accountID, err
}

// EmailIngestCaller names the owner and account behind a script's request:
// a Google ID token sent as "Authorization: Bearer" (keyless accounts), or
// else the X-Wavelength-Token header (token accounts, the fallback).
func (s *Service) EmailIngestCaller(ctx context.Context, authorization, token string) (uid, accountID string, err error) {
	raw, bearer := strings.CutPrefix(authorization, "Bearer ")
	if !bearer {
		return s.EmailIngestAccount(ctx, token)
	}
	refused := errf("unauthenticated", "bad Google ID token")
	if s.IDTokens == nil {
		return "", "", refused
	}
	c, err := s.IDTokens.Verify(ctx, strings.TrimSpace(raw))
	if err != nil {
		// The reason only (a sentinel), never the token.
		slog.Info("mail id token refused", "reason", err.Error())
		return "", "", refused
	}
	p, err := s.Store.ProfileByEmailAddress(ctx, c.Email)
	if errors.Is(err, store.ErrNotFound) || (err == nil && p.Status == store.ProfileDeleting) {
		return "", "", refused
	}
	if err != nil {
		return "", "", err
	}
	for _, a := range p.EmailAccounts {
		if a.Address != "" && a.Address == c.Email {
			return p.UID, a.ID, s.markReceived(ctx, p.UID, a)
		}
	}
	return "", "", refused
}

// markReceived records that the account just sent mail, at most once per
// receivedGrain.
func (s *Service) markReceived(ctx context.Context, uid string, a store.EmailAccount) error {
	now := s.now().UTC().Truncate(receivedGrain)
	if a.LastReceivedAt != nil && !a.LastReceivedAt.Before(now) {
		return nil
	}
	return s.editEmailAccounts(ctx, uid, func(q *store.Profile) error {
		if b := findAccount(q, a.ID); b != nil {
			b.LastReceivedAt = &now
		}
		return nil
	})
}

// cleanAddress lower-cases a Gmail address; "" stays "" (a token account).
func cleanAddress(a string) (string, error) {
	a = strings.ToLower(strings.TrimSpace(a))
	if a == "" {
		return "", nil
	}
	m, err := netmail.ParseAddress(a)
	if err != nil || m.Address != a || m.Name != "" || len(a) > 254 {
		return "", errf("invalid", "that is not an email address")
	}
	return a, nil
}

// RecordDryRun counts one dry-run mail against its account: the label the
// rules gave it, or that it needs the model (label "").
func (s *Service) RecordDryRun(ctx context.Context, uid, accountID, label string) (store.MailCounts, error) {
	var out store.MailCounts
	err := s.editEmailAccounts(ctx, uid, func(p *store.Profile) error {
		a := findAccount(p, accountID)
		if a == nil {
			return errf("unauthenticated", "bad email-ingest token")
		}
		now := s.now().UTC()
		if a.DryRun == nil {
			a.DryRun = &store.MailCounts{Since: now}
		}
		c := a.DryRun
		if c.ByLabel == nil {
			c.ByLabel = map[string]int{}
		}
		c.Received++
		c.LatestAt = now
		if label == "" {
			c.NeedsModel++
		} else {
			c.ByRules++
			c.ByLabel[label]++
		}
		out = *c
		return nil
	})
	return out, err
}

// ResetDryRun clears one account's dry-run counts (a fresh run).
func (s *Service) ResetDryRun(ctx context.Context, uid, accountID string) error {
	return s.editEmailAccounts(ctx, uid, func(p *store.Profile) error {
		a := findAccount(p, accountID)
		if a == nil {
			return errf("not_found", "no such Gmail account")
		}
		a.DryRun = nil
		return nil
	})
}

// editEmailAccounts loads the profile under the user lock, folds a legacy
// token, applies f, and writes the token index fields back in step.
func (s *Service) editEmailAccounts(ctx context.Context, uid string, f func(*store.Profile) error) error {
	defer s.lockUser(uid)()
	p, err := s.Store.GetProfile(ctx, uid)
	if errors.Is(err, store.ErrNotFound) || (err == nil && p.Status == store.ProfileDeleting) {
		return s.profileNotFound(uid)
	}
	if err != nil {
		return err
	}
	foldLegacyToken(&p, s.now())
	if err := f(&p); err != nil {
		return err
	}
	p.EmailIngestTokenHashes, p.EmailIngestAddresses = nil, nil
	for _, a := range p.EmailAccounts {
		if a.TokenHash != "" {
			p.EmailIngestTokenHashes = append(p.EmailIngestTokenHashes, a.TokenHash)
		}
		if a.Address != "" {
			p.EmailIngestAddresses = append(p.EmailIngestAddresses, a.Address)
		}
	}
	p.EmailIngestOn = len(p.EmailAccounts) > 0
	if len(p.EmailAccounts) == 0 {
		p.EmailAccounts = nil
	}
	return s.Store.PutProfile(ctx, p)
}

// foldLegacyToken turns a JR-34 single token into the first account, so
// a script set up before JR-70 keeps working unchanged.
func foldLegacyToken(p *store.Profile, now time.Time) {
	if p.EmailIngestTokenHash == "" {
		return
	}
	for _, a := range p.EmailAccounts {
		if a.TokenHash == p.EmailIngestTokenHash {
			p.EmailIngestTokenHash = ""
			return
		}
	}
	a := store.EmailAccount{ID: "jr34", Label: "Gmail", TokenHash: p.EmailIngestTokenHash, CreatedAt: now.UTC(), Calendar: !hasCalendar(p.EmailAccounts)}
	p.EmailAccounts = append([]store.EmailAccount{a}, p.EmailAccounts...)
	p.EmailIngestTokenHash = ""
}

func findAccount(p *store.Profile, id string) *store.EmailAccount {
	for i := range p.EmailAccounts {
		if p.EmailAccounts[i].ID == id {
			return &p.EmailAccounts[i]
		}
	}
	return nil
}

func hasCalendar(as []store.EmailAccount) bool {
	for _, a := range as {
		if a.Calendar {
			return true
		}
	}
	return false
}

func cleanLabel(l, fallback string) (string, error) {
	l = strings.Join(strings.Fields(l), " ")
	if l == "" {
		l = fallback
	}
	if l == "" {
		return "", errf("invalid", "label is empty")
	}
	if utf8.RuneCountInString(l) > maxLabelRunes {
		return "", errf("invalid", "label is longer than %d characters", maxLabelRunes)
	}
	return l, nil
}

func newToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func randomHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
