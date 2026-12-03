// Package gconnect is Connections option B: one row per Google account the
// owner connects with Google's OAuth code flow, for two things only:
//
//   - a "Wavelength" calendar the api creates and writes server-side
//     (scope calendar.app.created: secondary calendars this app made, never
//     the owner's other calendars), replacing the Gmail script's writer;
//   - a Docs template the owner picks in Google Picker (scope drive.file:
//     only files the owner picked or the app made).
//
// Gmail reading stays on the paired script; no Gmail scope is ever kept.
//
// The refresh token is a standing credential. It is sealed with Cloud KMS
// (bound to the owner and the Google account as additional data) before it
// is stored, opened only for the length of one Google call, never logged,
// never returned, and revoked at Google on disconnect and on delete-my-data.
// Errors from Google's libraries can quote a token, so they are never
// logged or returned as text: only a fixed operation name and a class.
package gconnect

import (
	"context"
	"errors"
	"log/slog"
	"regexp"
	"strings"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/googleid"
	"github.com/esharif20/wavelength/services/api/internal/mail"
	"github.com/esharif20/wavelength/services/api/internal/store"
)

const (
	ScopeCalendar  = "https://www.googleapis.com/auth/calendar.app.created"
	ScopeDriveFile = "https://www.googleapis.com/auth/drive.file"
	// DocMime is a Google Doc; a picked template must be one.
	DocMime = "application/vnd.google-apps.document"
	// CalendarName is the secondary calendar the api makes in the account.
	CalendarName = "Wavelength"
)

// allowed are the only scopes a stored grant may hold. Anything wider (a
// Gmail scope from an old consent, say) is refused and revoked.
var allowed = map[string]bool{
	"openid": true, "email": true, "profile": true,
	"https://www.googleapis.com/auth/userinfo.email": true, "https://www.googleapis.com/auth/userinfo.profile": true,
	ScopeCalendar: true, ScopeDriveFile: true,
}

var (
	ErrNotFound = errors.New("not found")
	// ErrTokenInvalid is Google saying the token is already dead (revoked
	// or expired); a revoke that gets it has nothing left to do.
	ErrTokenInvalid = errors.New("token invalid")
)

// Error is a refusal the owner may read; Msg is always a fixed string.
type Error struct {
	Status int
	Code   string
	Msg    string
}

func (e *Error) Error() string { return e.Msg }

func refuse(msg string) error  { return &Error{Status: 403, Code: "forbidden", Msg: msg} }
func invalid(msg string) error { return &Error{Status: 400, Code: "invalid", Msg: msg} }

// upstream stands for a failed Google call. The cause is classified for the
// log and then dropped: its text may quote a token.
func upstream(op string, err error) error {
	class := "error"
	switch {
	case errors.Is(err, ErrTokenInvalid):
		class = "token_invalid"
	case errors.Is(err, context.DeadlineExceeded):
		class = "timeout"
	case errors.Is(err, ErrNotFound):
		class = "not_found"
	}
	slog.Warn("google call failed", "op", op, "class", class)
	if class == "token_invalid" {
		return &Error{Status: 409, Code: "reconnect", Msg: "Google no longer accepts this connection: disconnect and connect again"}
	}
	return &Error{Status: 502, Code: "upstream", Msg: "Google did not answer: " + op}
}

// Grant is what the code exchange returned.
type Grant struct {
	RefreshToken string
	IDToken      string
	Scopes       []string
}

type Sealer interface {
	Seal(ctx context.Context, plain, aad []byte) ([]byte, error)
	Open(ctx context.Context, sealed, aad []byte) ([]byte, error)
}

type OAuth interface {
	Exchange(ctx context.Context, code string) (Grant, error)
	Revoke(ctx context.Context, token string) error
}

type IDVerifier interface {
	Verify(ctx context.Context, raw string) (googleid.Claims, error)
}

// CalendarAPI writes the Wavelength calendar with a refresh token.
type CalendarAPI interface {
	// EnsureCalendar returns id when that calendar still exists, else makes
	// a new Wavelength calendar and returns its id.
	EnsureCalendar(ctx context.Context, token, id string) (string, error)
	// Upsert updates e.CalendarEventID when set and present, else inserts.
	Upsert(ctx context.Context, token, calendarID string, e mail.CalEvent) (string, error)
	Delete(ctx context.Context, token, calendarID, eventID string) error
}

type DriveAPI interface {
	// File is a picked file's name and MIME type; ErrNotFound when the app
	// cannot see it (not picked with this account).
	File(ctx context.Context, token, id string) (name, mime string, err error)
}

// Record is google_connections/{uid}__{id}. Sealed is the only form of the
// refresh token that is ever stored.
type Record struct {
	UID            string    `firestore:"uid"`
	ID             string    `firestore:"-"` // the Google account's sub
	Email          string    `firestore:"email"`
	Scopes         []string  `firestore:"scopes"`
	Sealed         []byte    `firestore:"sealed_token" json:"-"`
	CalendarWriter bool      `firestore:"calendar_writer"`
	CalendarID     string    `firestore:"calendar_id"`
	TemplateID     string    `firestore:"template_id"`
	TemplateName   string    `firestore:"template_name"`
	ConnectedAt    time.Time `firestore:"connected_at"`
}

type Store interface {
	Put(ctx context.Context, r Record) error
	Get(ctx context.Context, uid, id string) (Record, error)
	List(ctx context.Context, uid string) ([]Record, error)
	Delete(ctx context.Context, uid, id string) error
}

// Template is the picked Docs template.
type Template struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Connection is what the owner sees of a Record: never the token.
type Connection struct {
	ID    string `json:"id"`
	Email string `json:"email"`
	// Calendar and Docs say which of the two the account granted.
	Calendar       bool      `json:"calendar"`
	Docs           bool      `json:"docs"`
	CalendarWriter bool      `json:"calendar_writer"`
	CalendarID     string    `json:"calendar_id,omitempty"`
	Template       *Template `json:"template"`
	ConnectedAt    time.Time `json:"connected_at"`
}

func has(scopes []string, s string) bool {
	for _, x := range scopes {
		if x == s {
			return true
		}
	}
	return false
}

func view(r Record) Connection {
	c := Connection{ID: r.ID, Email: r.Email, Calendar: has(r.Scopes, ScopeCalendar), Docs: has(r.Scopes, ScopeDriveFile),
		CalendarWriter: r.CalendarWriter, CalendarID: r.CalendarID, ConnectedAt: r.ConnectedAt}
	if r.TemplateID != "" {
		c.Template = &Template{ID: r.TemplateID, Name: r.TemplateName}
	}
	return c
}

type Service struct {
	// ClientID is the web OAuth client: the ID token's audience must match.
	ClientID string
	// PickerAppID is the project number Google Picker needs (setAppId).
	PickerAppID string
	Store       Store
	Sealer      Sealer
	OAuth       OAuth
	IDs         IDVerifier
	Calendar    CalendarAPI
	Drive       DriveAPI
	Apps        mail.Calendar
	Now         func() time.Time
}

func aad(uid, id string) []byte { return []byte(uid + "|" + id) }

// AccountID is how the calendar entries name this writer (written_by).
func AccountID(id string) string { return "google:" + id }

// Connect exchanges the owner's code, checks the grant is for this client and
// no wider than calendar.app.created and drive.file, and stores the sealed
// refresh token. A grant that fails a check is revoked, not kept.
func (s *Service) Connect(ctx context.Context, uid, code string) (Connection, error) {
	if code == "" || len(code) > 2048 {
		return Connection{}, invalid("missing authorization code")
	}
	g, err := s.OAuth.Exchange(ctx, code)
	if err != nil {
		return Connection{}, upstream("code exchange", err)
	}
	drop := func(e error) (Connection, error) {
		if g.RefreshToken != "" {
			if err := s.OAuth.Revoke(ctx, g.RefreshToken); err != nil && !errors.Is(err, ErrTokenInvalid) {
				slog.Warn("google call failed", "op", "revoke refused grant", "class", "error")
			}
		}
		return Connection{}, e
	}
	c, err := s.IDs.Verify(ctx, g.IDToken)
	if err != nil || c.Subject == "" || c.Audience != s.ClientID {
		return drop(refuse("the sign-in was not for Wavelength"))
	}
	for _, sc := range g.Scopes {
		if !allowed[sc] {
			slog.Warn("google grant refused", "reason", "scope", "scope", sc)
			return drop(refuse("Google granted more than calendar and Docs template access; nothing was kept"))
		}
	}
	if !has(g.Scopes, ScopeCalendar) && !has(g.Scopes, ScopeDriveFile) {
		return drop(refuse("tick calendar or Docs access on Google's screen to connect"))
	}
	rec, err := s.Store.Get(ctx, uid, c.Subject)
	switch {
	case errors.Is(err, ErrNotFound):
		rec = Record{UID: uid, ID: c.Subject}
	case err != nil:
		return drop(err)
	}
	if g.RefreshToken != "" {
		sealed, err := s.Sealer.Seal(ctx, []byte(g.RefreshToken), aad(uid, c.Subject))
		if err != nil {
			slog.Error("seal refresh token failed")
			return drop(&Error{Status: 500, Code: "internal", Msg: "could not store the connection"})
		}
		rec.Sealed = sealed
	} else if len(rec.Sealed) == 0 {
		// Google sends a refresh token only on a fresh consent.
		return Connection{}, refuse("Google sent no long-lived access: remove Wavelength under your Google account's third-party access, then connect again")
	}
	rec.Email, rec.Scopes, rec.ConnectedAt = c.Email, g.Scopes, s.Now().UTC()
	if !has(rec.Scopes, ScopeCalendar) {
		rec.CalendarWriter, rec.CalendarID = false, ""
	}
	if !has(rec.Scopes, ScopeDriveFile) {
		rec.TemplateID, rec.TemplateName = "", ""
	}
	if err := s.Store.Put(ctx, rec); err != nil {
		return Connection{}, err
	}
	slog.Info("google account connected", "calendar", has(rec.Scopes, ScopeCalendar), "docs", has(rec.Scopes, ScopeDriveFile))
	return view(rec), nil
}

func (s *Service) List(ctx context.Context, uid string) ([]Connection, error) {
	rs, err := s.Store.List(ctx, uid)
	if err != nil {
		return nil, err
	}
	out := make([]Connection, 0, len(rs))
	for _, r := range rs {
		out = append(out, view(r))
	}
	return out, nil
}

// open unseals rec's refresh token for one call; the caller drops it after.
func (s *Service) open(ctx context.Context, rec Record) (string, error) {
	b, err := s.Sealer.Open(ctx, rec.Sealed, aad(rec.UID, rec.ID))
	if err != nil {
		slog.Error("open refresh token failed")
		return "", &Error{Status: 500, Code: "internal", Msg: "could not read the connection"}
	}
	return string(b), nil
}

func (s *Service) get(ctx context.Context, uid, id string) (Record, error) {
	r, err := s.Store.Get(ctx, uid, id)
	if errors.Is(err, ErrNotFound) {
		return r, &Error{Status: 404, Code: "not_found", Msg: "no such connected account"}
	}
	return r, err
}

// UseCalendar makes id the one account that writes the Wavelength calendar
// (making the calendar there if needed) and syncs it.
func (s *Service) UseCalendar(ctx context.Context, uid, id string) (Connection, error) {
	rec, err := s.get(ctx, uid, id)
	if err != nil {
		return Connection{}, err
	}
	if !has(rec.Scopes, ScopeCalendar) {
		return Connection{}, refuse("this account did not grant calendar access: connect it again and tick calendar")
	}
	tok, err := s.open(ctx, rec)
	if err != nil {
		return Connection{}, err
	}
	cal, err := s.Calendar.EnsureCalendar(ctx, tok, rec.CalendarID)
	if err != nil {
		return Connection{}, upstream("create calendar", err)
	}
	others, err := s.Store.List(ctx, uid)
	if err != nil {
		return Connection{}, err
	}
	for _, o := range others {
		if o.ID != id && o.CalendarWriter {
			o.CalendarWriter = false
			if err := s.Store.Put(ctx, o); err != nil {
				return Connection{}, err
			}
		}
	}
	rec.CalendarWriter, rec.CalendarID = true, cal
	if err := s.Store.Put(ctx, rec); err != nil {
		return Connection{}, err
	}
	if _, err := s.Sync(ctx, uid); err != nil {
		slog.Warn("calendar sync after connect failed")
	}
	return view(rec), nil
}

// HasCalendar says the owner has a server-side calendar writer, so the
// Gmail script stops writing (mail.CalendarRoutes).
func (s *Service) HasCalendar(ctx context.Context, uid string) (bool, error) {
	_, ok, err := s.writer(ctx, uid)
	return ok, err
}

// Owns and SyncNow make the Service a mail.ServerCalendar.
func (s *Service) Owns(ctx context.Context, uid string) (bool, error) { return s.HasCalendar(ctx, uid) }

func (s *Service) SyncNow(ctx context.Context, uid string) error {
	_, err := s.Sync(ctx, uid)
	return err
}

var _ mail.ServerCalendar = (*Service)(nil)

func (s *Service) writer(ctx context.Context, uid string) (Record, bool, error) {
	rs, err := s.Store.List(ctx, uid)
	if err != nil {
		return Record{}, false, err
	}
	for _, r := range rs {
		if r.CalendarWriter && r.CalendarID != "" {
			return r, true, nil
		}
	}
	return Record{}, false, nil
}

type SyncResult struct {
	Written int `json:"written"`
	Deleted int `json:"deleted"`
	Failed  int `json:"failed"`
}

// Sync writes what mail.Pending says the calendar lacks, as the script did,
// and acks each change so the next sync skips it.
func (s *Service) Sync(ctx context.Context, uid string) (SyncResult, error) {
	var res SyncResult
	rec, ok, err := s.writer(ctx, uid)
	if err != nil || !ok {
		return res, err
	}
	apps, err := s.Apps.MailApplications(ctx, uid)
	if err != nil {
		return res, err
	}
	pend := mail.Pending(apps, AccountID(rec.ID), s.Now())
	if len(pend) == 0 {
		return res, nil
	}
	tok, err := s.open(ctx, rec)
	if err != nil {
		return res, err
	}
	var last error
	for _, e := range pend {
		entry := store.CalendarEntry{Version: e.Version}
		if e.Action == "delete" {
			if err := s.Calendar.Delete(ctx, tok, rec.CalendarID, e.CalendarEventID); err != nil && !errors.Is(err, ErrNotFound) {
				res.Failed++
				last = upstream("delete calendar event", err)
				continue
			}
			entry = store.CalendarEntry{EventID: e.CalendarEventID, Deleted: true}
			res.Deleted++
		} else {
			id, err := s.Calendar.Upsert(ctx, tok, rec.CalendarID, e)
			if err != nil {
				res.Failed++
				last = upstream("write calendar event", err)
				continue
			}
			entry.EventID = id
			res.Written++
		}
		if err := s.Apps.AckCalendar(ctx, uid, AccountID(rec.ID), e.ApplicationID, e.Kind, entry); err != nil {
			return res, err
		}
	}
	if res.Failed > 0 && res.Written+res.Deleted == 0 {
		return res, last
	}
	return res, nil
}

var fileID = regexp.MustCompile(`^[A-Za-z0-9_-]{10,200}$`)

// SetTemplate stores the Docs template the owner picked with this account.
func (s *Service) SetTemplate(ctx context.Context, uid, id, file string) (Connection, error) {
	if !fileID.MatchString(file) {
		return Connection{}, invalid("not a Google Docs file id")
	}
	rec, err := s.get(ctx, uid, id)
	if err != nil {
		return Connection{}, err
	}
	if !has(rec.Scopes, ScopeDriveFile) {
		return Connection{}, refuse("this account did not grant Docs access: connect it again and tick Docs")
	}
	tok, err := s.open(ctx, rec)
	if err != nil {
		return Connection{}, err
	}
	name, mime, err := s.Drive.File(ctx, tok, file)
	if errors.Is(err, ErrNotFound) {
		return Connection{}, invalid("Wavelength cannot see that file: pick it with this account")
	}
	if err != nil {
		return Connection{}, upstream("read template", err)
	}
	if mime != DocMime {
		return Connection{}, invalid("the template must be a Google Doc")
	}
	if r := []rune(strings.TrimSpace(name)); len(r) > 200 {
		name = string(r[:200])
	}
	rec.TemplateID, rec.TemplateName = file, strings.TrimSpace(name)
	if err := s.Store.Put(ctx, rec); err != nil {
		return Connection{}, err
	}
	return view(rec), nil
}

// Disconnect revokes the account's token at Google, then deletes the record.
// A revoke that fails (other than "already dead") keeps the record and
// fails, so the owner can retry rather than leave a live token behind.
func (s *Service) Disconnect(ctx context.Context, uid, id string) error {
	rec, err := s.get(ctx, uid, id)
	if err != nil {
		return err
	}
	return s.drop(ctx, rec)
}

func (s *Service) drop(ctx context.Context, rec Record) error {
	if len(rec.Sealed) > 0 {
		tok, err := s.open(ctx, rec)
		if err != nil {
			return err
		}
		if err := s.OAuth.Revoke(ctx, tok); err != nil && !errors.Is(err, ErrTokenInvalid) {
			return upstream("revoke", err)
		}
	}
	if err := s.Store.Delete(ctx, rec.UID, rec.ID); err != nil {
		return err
	}
	slog.Info("google account disconnected")
	return nil
}

// DeleteAll is delete-my-data's part: every account revoked and deleted. It
// tries them all and returns the first failure, so the cascade is retried.
func (s *Service) DeleteAll(ctx context.Context, uid string) error {
	rs, err := s.Store.List(ctx, uid)
	if err != nil {
		return err
	}
	var first error
	for _, r := range rs {
		if err := s.drop(ctx, r); err != nil && first == nil {
			first = err
		}
	}
	return first
}
