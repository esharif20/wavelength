package core

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	netmail "net/mail"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/esharif20/wavelength/services/api/internal/googleid"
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
	had := false // the address was already this profile's: keep its claim
	addr, err := cleanAddress(address)
	if err != nil {
		return acct, "", err
	}
	if addr != "" {
		// One address, one owner: email_addresses/{addr} is taken in a
		// transaction, so two profiles cannot both add it.
		if p, err := s.Store.GetProfile(ctx, uid); err == nil && slices.Contains(p.EmailIngestAddresses, addr) {
			return acct, "", errAddressHere
		}
		if err := s.takeAddress(ctx, uid, addr); err != nil {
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
				had = true
				return errAddressHere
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
	if err != nil && addr != "" && !had {
		// The address was not this profile's before: give the claim back.
		_ = s.release(ctx, addr, uid)
	}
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
// Live switches the account between counting only and reading its mail.
type EmailAccountEdit struct {
	Label    *string `json:"label"`
	Calendar *bool   `json:"calendar"`
	Live     *bool   `json:"live"`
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
		if e.Live != nil {
			a.Live = *e.Live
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
// else the X-Wavelength-Token header (token accounts, the fallback). A
// keyless account answers only to the script copy the owner approved: the
// token's email is its address and its aud the bound one.
func (s *Service) EmailIngestCaller(ctx context.Context, authorization, token string) (uid, accountID string, err error) {
	raw, bearer := strings.CutPrefix(authorization, "Bearer ")
	if !bearer {
		return s.EmailIngestAccount(ctx, token)
	}
	c, err := s.verifyScript(ctx, raw)
	if err != nil {
		return "", "", err
	}
	p, a, err := s.scriptAccount(ctx, c)
	if err != nil {
		return "", "", err
	}
	if a.BoundAud == "" || subtle.ConstantTimeCompare([]byte(a.BoundAud), []byte(c.Audience)) != 1 {
		return "", "", errScriptRefused
	}
	return p.UID, a.ID, s.markReceived(ctx, p.UID, *a)
}

var errScriptRefused = errf("unauthenticated", "this script is not connected: run setup and approve its code in Connections")

// PairWindow is how long a script's pair code waits for the owner, and the
// span its address may ask PairAsksMax times in.
const (
	PairWindow  = 15 * time.Minute
	PairAsksMax = 5
	pairTries   = 5
)

var pairCode = regexp.MustCompile(`^[0-9]{6}$`)

// PairEmailScript is a script's setup asking to connect: its ID token names
// the address (registered on exactly one profile) and its aud; the 6-digit
// code it logged waits, hashed, for the owner to enter it in Connections.
// A new request replaces a pending one; the bound aud changes only when
// the owner approves.
func (s *Service) PairEmailScript(ctx context.Context, authorization, code string) (time.Time, error) {
	if !pairCode.MatchString(code) {
		return time.Time{}, errf("invalid", "the pair code is 6 digits")
	}
	raw, bearer := strings.CutPrefix(authorization, "Bearer ")
	if !bearer {
		return time.Time{}, errScriptRefused
	}
	c, err := s.verifyScript(ctx, raw)
	if err != nil {
		return time.Time{}, err
	}
	p, a, err := s.scriptAccount(ctx, c)
	if err != nil {
		return time.Time{}, err
	}
	now := s.now().UTC()
	expires := now.Add(PairWindow)
	err = s.editEmailAccounts(ctx, p.UID, func(q *store.Profile) error {
		b := findAccount(q, a.ID)
		if b == nil || b.Address != c.Email {
			return errScriptRefused
		}
		// A working binding is not replaced by whoever asks: a paired account
		// takes asks only while the owner has Re-pair open.
		if b.BoundAud != "" && (b.RepairUntil == nil || !now.Before(*b.RepairUntil)) {
			return errf("conflict", "this Gmail account is already connected: press Re-pair in Connections, then run setup again")
		}
		if now.Sub(b.PairWindow) > PairWindow {
			b.PairWindow, b.PairAsks = now, 0
		}
		if b.PairAsks >= PairAsksMax {
			return errf("rate_limited", "too many pair requests; wait 15 minutes")
		}
		b.PairAsks++
		b.Pairing = &store.Pairing{Aud: c.Audience, CodeHash: pairHash(b.ID, code), ExpiresAt: expires, Fingerprint: googleid.Fingerprint(c.Audience)}
		return nil
	})
	return expires, err
}

// ApproveEmailPair is the owner entering the code a script logged. The
// right code binds that script's aud to the account; five wrong ones drop
// the request.
func (s *Service) ApproveEmailPair(ctx context.Context, uid, id, code string) (store.EmailAccount, error) {
	var out store.EmailAccount
	var outcome error
	err := s.editEmailAccounts(ctx, uid, func(p *store.Profile) error {
		a := findAccount(p, id)
		if a == nil {
			return errf("not_found", "no such Gmail account")
		}
		pg := a.Pairing
		now := s.now().UTC()
		if pg == nil || !now.Before(pg.ExpiresAt) {
			return errf("not_found", "no script is waiting to connect, or it waited over 15 minutes: run setup again")
		}
		if subtle.ConstantTimeCompare([]byte(pg.CodeHash), []byte(pairHash(a.ID, strings.TrimSpace(code)))) == 1 {
			a.BoundAud, a.PairedAt, a.Pairing, a.RepairUntil = pg.Aud, &now, nil, nil
			out = *a
			return nil
		}
		// A wrong code is saved (the try counts), then reported.
		pg.Tries++
		if pg.Tries >= pairTries {
			a.Pairing = nil
			outcome = errf("limit", "five wrong codes: run setup again for a new one")
		} else {
			outcome = errf("invalid", "that code does not match; %d tries left", pairTries-pg.Tries)
		}
		out = *a
		return nil
	})
	if err != nil {
		return out, err
	}
	return out, outcome
}

// RepairEmailAccount is the owner pressing Re-pair: for PairWindow the
// paired account takes a new script's ask (approving its code moves the
// account to it); the current script keeps working until then.
func (s *Service) RepairEmailAccount(ctx context.Context, uid, id string) (store.EmailAccount, error) {
	var out store.EmailAccount
	err := s.editEmailAccounts(ctx, uid, func(p *store.Profile) error {
		a := findAccount(p, id)
		if a == nil {
			return errf("not_found", "no such Gmail account")
		}
		if a.Address == "" {
			return errf("invalid", "only an account added by address pairs; rotate its token instead")
		}
		until := s.now().UTC().Add(PairWindow)
		a.RepairUntil = &until
		out = *a
		return nil
	})
	return out, err
}

var errAddressHere = errf("conflict", "that Gmail address is already connected here")

// Claim rules: a claim no profile lists (its release failed) is free after
// orphanGrace (Add claims just before it writes the profile); an address
// added but never paired is free to another profile after unpairedTTL.
const (
	orphanGrace = 5 * time.Minute
	unpairedTTL = 24 * time.Hour
)

// takeAddress claims addr for uid, freeing an orphan or stale claim, and
// refuses when another profile holds it for real (listed, with or without
// a claim, paired or under a day old).
func (s *Service) takeAddress(ctx context.Context, uid, addr string) error {
	taken := errf("conflict", "that Gmail address is connected to another profile")
	ps, err := s.Store.ProfilesByEmailAddress(ctx, addr)
	if err != nil {
		return err
	}
	for _, p := range ps {
		if p.UID == uid {
			continue
		}
		if !s.stale(p, addr) {
			return taken
		}
		if err := s.dropStale(ctx, p.UID, addr); err != nil {
			return err
		}
	}
	now := s.now().UTC()
	err = s.Store.ClaimEmailAddress(ctx, addr, uid, now)
	if !errors.Is(err, store.ErrExists) {
		return err
	}
	c, err := s.Store.EmailAddressClaim(ctx, addr)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}
	if err == nil {
		holder, err := s.Store.GetProfile(ctx, c.UID)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return err
		}
		lists := err == nil && holder.Status != store.ProfileDeleting && slices.Contains(holder.EmailIngestAddresses, addr)
		switch {
		case !lists && now.Sub(c.At) > orphanGrace:
			if err := s.release(ctx, addr, c.UID); err != nil {
				return err
			}
		case lists && s.stale(holder, addr):
			if err := s.dropStale(ctx, c.UID, addr); err != nil {
				return err
			}
		default:
			return taken
		}
	}
	if err := s.Store.ClaimEmailAddress(ctx, addr, uid, now); errors.Is(err, store.ErrExists) {
		return taken
	} else if err != nil {
		return err
	}
	return nil
}

// stale: p's account at addr was never paired and is over a day old.
func (s *Service) stale(p store.Profile, addr string) bool {
	for _, a := range p.EmailAccounts {
		if a.Address == addr {
			return a.BoundAud == "" && s.now().Sub(a.CreatedAt) > unpairedTTL
		}
	}
	return false
}

// dropStale removes a stale unpaired account from its profile, which also
// releases the claim; checked again under that profile's lock.
func (s *Service) dropStale(ctx context.Context, uid, addr string) error {
	err := s.editEmailAccounts(ctx, uid, func(p *store.Profile) error {
		if !s.stale(*p, addr) {
			return errf("conflict", "that Gmail address is connected to another profile")
		}
		kept := p.EmailAccounts[:0]
		for _, a := range p.EmailAccounts {
			if a.Address != addr {
				kept = append(kept, a)
			}
		}
		p.EmailAccounts = kept
		if len(kept) > 0 && !hasCalendar(kept) {
			kept[0].Calendar = true
		}
		return nil
	})
	var ce *Error
	if errors.As(err, &ce) && ce.Code == "not_found" {
		return s.release(ctx, addr, uid)
	}
	return err
}

// release gives up uid's claim on addr, tried three times: a claim left
// behind would block the address (until orphanGrace frees it).
func (s *Service) release(ctx context.Context, addr, uid string) error {
	var err error
	for i := range 3 {
		if err = s.Store.ReleaseEmailAddress(ctx, addr, uid); err == nil {
			return nil
		}
		if i < 2 {
			time.Sleep(time.Duration(i+1) * 20 * time.Millisecond)
		}
	}
	slog.Warn("mail address claim not released; it frees itself once unlisted", "err", err)
	return err
}

// BackfillEmailClaims claims every listed address that has no claim (ones
// added before claims existed). Run at start-up; safe to run again.
func (s *Service) BackfillEmailClaims(ctx context.Context) (int, error) {
	ps, err := s.Store.ProfilesWithEmailAccounts(ctx)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, p := range ps {
		for _, a := range p.EmailAccounts {
			if a.Address == "" {
				continue
			}
			if _, err := s.Store.EmailAddressClaim(ctx, a.Address); err == nil {
				continue
			} else if !errors.Is(err, store.ErrNotFound) {
				return n, err
			}
			at := a.CreatedAt
			if at.IsZero() {
				at = s.now().UTC()
			}
			switch err := s.Store.ClaimEmailAddress(ctx, a.Address, p.UID, at); {
			case err == nil:
				n++
			case errors.Is(err, store.ErrExists):
				slog.Warn("mail address listed on two profiles; the second is refused until one is removed")
			default:
				return n, err
			}
		}
	}
	return n, nil
}

func pairHash(accountID, code string) string {
	h := sha256.Sum256([]byte("wavelength-pair:" + accountID + ":" + code))
	return hex.EncodeToString(h[:])
}

// verifyScript checks a Bearer ID token. Keys Google cannot serve are 503,
// not 401; a refusal logs its kind only, never the token or its text.
func (s *Service) verifyScript(ctx context.Context, raw string) (googleid.Claims, error) {
	if s.IDTokens == nil {
		return googleid.Claims{}, errScriptRefused
	}
	c, err := s.IDTokens.Verify(ctx, strings.TrimSpace(raw))
	if errors.Is(err, googleid.ErrUnavailable) {
		return c, errf("unavailable", "Google's sign-in keys are unavailable; try again shortly")
	}
	if err != nil {
		slog.Info("mail id token refused", "reason", refusal(err))
		return c, errScriptRefused
	}
	return c, nil
}

func refusal(err error) string {
	for _, k := range []struct {
		e    error
		name string
	}{{googleid.ErrMalformed, "malformed"}, {googleid.ErrSignature, "signature"}, {googleid.ErrIssuer, "issuer"},
		{googleid.ErrAudience, "audience"}, {googleid.ErrExpired, "expired"}, {googleid.ErrUnverified, "unverified"}} {
		if errors.Is(err, k.e) {
			return k.name
		}
	}
	return "other"
}

// scriptAccount is the keyless account at a verified email: exactly one
// profile lists it and that profile holds its email_addresses claim.
func (s *Service) scriptAccount(ctx context.Context, c googleid.Claims) (store.Profile, *store.EmailAccount, error) {
	ps, err := s.Store.ProfilesByEmailAddress(ctx, c.Email)
	if err != nil {
		return store.Profile{}, nil, err
	}
	if len(ps) != 1 {
		if len(ps) > 1 {
			slog.Warn("mail id token: address listed on more than one profile; refused")
		}
		return store.Profile{}, nil, errScriptRefused
	}
	p := ps[0]
	if p.Status == store.ProfileDeleting {
		return p, nil, errScriptRefused
	}
	owner, err := s.Store.EmailAddressOwner(ctx, c.Email)
	if errors.Is(err, store.ErrNotFound) {
		// Added before claims existed: claim it now, or refuse on a race.
		if err := s.Store.ClaimEmailAddress(ctx, c.Email, p.UID, s.now().UTC()); err != nil {
			return p, nil, errScriptRefused
		}
		owner = p.UID
	} else if err != nil {
		return p, nil, err
	}
	if owner != p.UID {
		return p, nil, errScriptRefused
	}
	for i := range p.EmailAccounts {
		if a := &p.EmailAccounts[i]; a.Address != "" && a.Address == c.Email {
			return p, a, nil
		}
	}
	return p, nil, errScriptRefused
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

// EmailAccountLive says whether the owner set the account to read its mail
// (see store.EmailAccount.Live).
func (s *Service) EmailAccountLive(ctx context.Context, uid, accountID string) (bool, error) {
	p, err := s.Store.GetProfile(ctx, uid)
	if err != nil {
		return false, err
	}
	foldLegacyToken(&p, s.now())
	if a := findAccount(&p, accountID); a != nil {
		return a.Live, nil
	}
	return false, errf("unauthenticated", "bad email-ingest token")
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
	before := slices.Clone(p.EmailIngestAddresses)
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
	if err := s.Store.PutProfile(ctx, p); err != nil {
		return err
	}
	// An address no account holds any more is free for its next owner.
	for _, a := range before {
		if !slices.Contains(p.EmailIngestAddresses, a) {
			if err := s.release(ctx, a, uid); err != nil {
				return err
			}
		}
	}
	return nil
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
