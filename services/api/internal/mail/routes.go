package mail

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/auth"
	"github.com/esharif20/wavelength/services/api/internal/core"
	"github.com/esharif20/wavelength/services/api/internal/httpapi"
	"github.com/esharif20/wavelength/services/api/internal/store"
)

// Accounts is core's email-account list (one token per Gmail account).
type Accounts interface {
	EmailAccounts(ctx context.Context, uid string) ([]store.EmailAccount, error)
	AddEmailAccount(ctx context.Context, uid, label string) (store.EmailAccount, string, error)
	RotateEmailAccount(ctx context.Context, uid, id string) (string, error)
	EditEmailAccount(ctx context.Context, uid, id string, e core.EmailAccountEdit) (store.EmailAccount, error)
	DeleteEmailAccount(ctx context.Context, uid, id string) error
	EmailIngestAccount(ctx context.Context, token string) (uid, accountID string, err error)
	RecordDryRun(ctx context.Context, uid, accountID, label string) (store.MailCounts, error)
	ResetDryRun(ctx context.Context, uid, accountID string) error
}

// Routes are JR-70's endpoints.
type Routes struct {
	Accounts Accounts
	// Live handles a mail outside a dry run; nil means only dry runs are
	// accepted yet.
	Live func(ctx context.Context, uid, accountID string, m Mail) (Verdict, error)
	Now  func() time.Time
}

// TokenHeader carries an account's email-ingest token (as for /jobs/email).
const TokenHeader = "X-Wavelength-Token"

// DryRunHeader set to "1" makes POST /mail/events count what the rules make
// of a mail and keep nothing else.
const DryRunHeader = "X-Wavelength-Dry-Run"

// maxMailBytes bounds one posted mail; the script cuts text to 8000 chars.
const maxMailBytes = 64 << 10

// AccountsView is GET /email-ingest/accounts.
type AccountsView struct {
	Accounts []store.EmailAccount `json:"accounts"`
	Max      int                  `json:"max"`
}

// Register adds the routes (an httpapi.Server.Extra entry).
func (rt *Routes) Register(s *httpapi.Server, m *http.ServeMux) {
	identify := s.Auth.Identify
	m.HandleFunc("GET /email-ingest/accounts", func(w http.ResponseWriter, r *http.Request) {
		uid, ok := owner(identify, w, r)
		if !ok {
			return
		}
		as, err := rt.Accounts.EmailAccounts(r.Context(), uid)
		if err != nil {
			writeErr(w, r, err)
			return
		}
		writeJSON(w, 200, AccountsView{Accounts: as, Max: store.MaxEmailAccounts})
	})
	m.HandleFunc("POST /email-ingest/accounts", func(w http.ResponseWriter, r *http.Request) {
		uid, ok := owner(identify, w, r)
		if !ok {
			return
		}
		var in struct {
			Label string `json:"label"`
		}
		if err := readJSON(r, &in); err != nil {
			fail(w, 400, "invalid", err.Error())
			return
		}
		a, tok, err := rt.Accounts.AddEmailAccount(r.Context(), uid, in.Label)
		if err != nil {
			writeErr(w, r, err)
			return
		}
		writeJSON(w, 201, map[string]any{"account": a, "token": tok})
	})
	m.HandleFunc("PATCH /email-ingest/accounts/{id}", func(w http.ResponseWriter, r *http.Request) {
		uid, ok := owner(identify, w, r)
		if !ok {
			return
		}
		var in core.EmailAccountEdit
		if err := readJSON(r, &in); err != nil {
			fail(w, 400, "invalid", err.Error())
			return
		}
		a, err := rt.Accounts.EditEmailAccount(r.Context(), uid, r.PathValue("id"), in)
		if err != nil {
			writeErr(w, r, err)
			return
		}
		writeJSON(w, 200, a)
	})
	m.HandleFunc("DELETE /email-ingest/accounts/{id}", func(w http.ResponseWriter, r *http.Request) {
		uid, ok := owner(identify, w, r)
		if !ok {
			return
		}
		if err := rt.Accounts.DeleteEmailAccount(r.Context(), uid, r.PathValue("id")); err != nil {
			writeErr(w, r, err)
			return
		}
		w.WriteHeader(204)
	})
	m.HandleFunc("POST /email-ingest/accounts/{id}/token", func(w http.ResponseWriter, r *http.Request) {
		uid, ok := owner(identify, w, r)
		if !ok {
			return
		}
		tok, err := rt.Accounts.RotateEmailAccount(r.Context(), uid, r.PathValue("id"))
		if err != nil {
			writeErr(w, r, err)
			return
		}
		writeJSON(w, 200, map[string]string{"token": tok})
	})
	m.HandleFunc("DELETE /email-ingest/accounts/{id}/dry-run", func(w http.ResponseWriter, r *http.Request) {
		uid, ok := owner(identify, w, r)
		if !ok {
			return
		}
		if err := rt.Accounts.ResetDryRun(r.Context(), uid, r.PathValue("id")); err != nil {
			writeErr(w, r, err)
			return
		}
		w.WriteHeader(204)
	})
	m.HandleFunc("POST /mail/events", rt.events)
}

// EventResult is POST /mail/events' answer. Settled is "rules", "model" or
// "pending" (queued for the model).
type EventResult struct {
	Label   string            `json:"label,omitempty"`
	Settled string            `json:"settled"`
	DryRun  *store.MailCounts `json:"dry_run,omitempty"`
}

// events takes one recruiting mail from an account's script. Like
// /jobs/email it needs no sign-in: the token names owner and account.
func (rt *Routes) events(w http.ResponseWriter, r *http.Request) {
	uid, acct, err := rt.Accounts.EmailIngestAccount(r.Context(), r.Header.Get(TokenHeader))
	if err != nil {
		writeErr(w, r, err)
		return
	}
	var m Mail
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxMailBytes)).Decode(&m); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			fail(w, 413, "too_large", "mail over 64 KiB")
			return
		}
		// Never the body or the decoder's message: both can quote the mail.
		fail(w, 400, "invalid", "mail is not the expected JSON")
		return
	}
	if strings.TrimSpace(m.MessageID) == "" || len(m.MessageID) > 128 {
		fail(w, 400, "invalid", "message_id is required")
		return
	}
	if m.Date.IsZero() {
		m.Date = rt.now()
	}
	if r.Header.Get(DryRunHeader) == "1" {
		v, ok := Rules(m)
		label := ""
		if ok {
			label = v.Label
		}
		c, err := rt.Accounts.RecordDryRun(r.Context(), uid, acct, label)
		if err != nil {
			writeErr(w, r, err)
			return
		}
		res := EventResult{Label: label, Settled: "model", DryRun: &c}
		if ok {
			res.Settled = "rules"
		}
		slog.Info("mail dry run", "account", acct, "settled", res.Settled, "label", label)
		writeJSON(w, 200, res)
		return
	}
	if rt.Live == nil {
		fail(w, 409, "dry_run_only", "only dry runs are accepted yet: set the dry-run header")
		return
	}
	v, err := rt.Live(r.Context(), uid, acct, m)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	settled := v.By
	if settled == "" {
		settled = "pending"
	}
	slog.Info("mail event", "account", acct, "settled", settled, "label", v.Label)
	writeJSON(w, 200, EventResult{Label: v.Label, Settled: settled})
}

func (rt *Routes) now() time.Time {
	if rt.Now != nil {
		return rt.Now()
	}
	return time.Now()
}

func readJSON(r *http.Request, v any) error {
	b, err := io.ReadAll(io.LimitReader(r.Body, 4<<10))
	if err != nil {
		return err
	}
	if len(b) == 0 {
		return nil
	}
	return json.Unmarshal(b, v)
}

// owner mirrors httpapi's owner check: a signed-in, allowlisted user, never
// a sandbox token.
func owner(identify func(*http.Request) (auth.Identity, error), w http.ResponseWriter, r *http.Request) (string, bool) {
	id, err := identify(r)
	switch {
	case err != nil:
		writeErr(w, r, err)
	case !id.User() && id.SandboxSub != "":
		fail(w, 403, "forbidden", "sandbox tokens cannot use the Job Radar")
	case !id.User():
		fail(w, 401, "unauthenticated", "sign in required")
	case !id.Allowlisted:
		fail(w, 403, "forbidden", "this account is not on the allowlist")
	default:
		return id.UID, true
	}
	return "", false
}

var statusOf = map[string]int{"not_found": 404, "forbidden": 403, "unauthenticated": 401, "invalid": 400, "limit": 409}

func writeErr(w http.ResponseWriter, r *http.Request, err error) {
	var ce *core.Error
	switch {
	case errors.As(err, &ce):
		st, ok := statusOf[ce.Code]
		if !ok {
			st = 500
		}
		fail(w, st, ce.Code, ce.Message)
	case errors.Is(err, auth.ErrUnauthenticated):
		fail(w, 401, "unauthenticated", err.Error())
	default:
		slog.Error("request failed", "method", r.Method, "path", r.URL.Path, "err", err)
		fail(w, 500, "internal", "internal error")
	}
}

func fail(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]string{"code": code, "message": msg})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
