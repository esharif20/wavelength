package mail

import (
	"context"
	"encoding/base64"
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

// Publisher is a Pub/Sub topic.
type Publisher interface {
	Publish(ctx context.Context, data []byte) error
}

// Accounts is core's email-account list (one token per Gmail account).
type Accounts interface {
	EmailAccounts(ctx context.Context, uid string) ([]store.EmailAccount, error)
	AddEmailAccount(ctx context.Context, uid, label, address string) (store.EmailAccount, string, error)
	// PairEmailScript is a keyless script asking to connect with a code it
	// logged; ApproveEmailPair is the owner entering that code.
	PairEmailScript(ctx context.Context, authorization, code string) (time.Time, error)
	ApproveEmailPair(ctx context.Context, uid, id, code string) (store.EmailAccount, error)
	// RepairEmailAccount opens a paired account to a new script's ask.
	RepairEmailAccount(ctx context.Context, uid, id string) (store.EmailAccount, error)
	RotateEmailAccount(ctx context.Context, uid, id string) (string, error)
	EditEmailAccount(ctx context.Context, uid, id string, e core.EmailAccountEdit) (store.EmailAccount, error)
	DeleteEmailAccount(ctx context.Context, uid, id string) error
	// EmailIngestCaller checks a script's Bearer Google ID token (keyless
	// accounts) or its token header (the fallback).
	EmailIngestCaller(ctx context.Context, authorization, token string) (uid, accountID string, err error)
	RecordDryRun(ctx context.Context, uid, accountID, label string) (store.MailCounts, error)
	// EmailAccountLive: the owner set the account to read its mail, so its
	// dry-run posts are read like live ones.
	EmailAccountLive(ctx context.Context, uid, accountID string) (bool, error)
	ResetDryRun(ctx context.Context, uid, accountID string) error
}

// Routes are JR-70's endpoints.
type Routes struct {
	Accounts Accounts
	// Topic publishes mail.events; nil means only dry runs are accepted.
	Topic Publisher
	// Consumer settles mail.events pushes and confirmed proposals.
	Consumer *Consumer
	// Calendar serves the writer account's calendar events; nil: none.
	Calendar Calendar
	// Server is the owner's server-side calendar writer (Connections, package
	// gconnect); nil: the script is the only writer.
	Server ServerCalendar
	Now    func() time.Time
}

// TokenHeader carries an account's email-ingest token (as for /jobs/email).
const TokenHeader = "X-Wavelength-Token"

// DryRunHeader set to "1" makes POST /mail/events count what the rules make
// of a mail and keep nothing else, unless the owner set the account live.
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
			// Address makes the account keyless: no token, its script's
			// Google ID token must carry this address.
			Address string `json:"address"`
		}
		if err := readJSON(r, &in); err != nil {
			fail(w, 400, "invalid", err.Error())
			return
		}
		a, tok, err := rt.Accounts.AddEmailAccount(r.Context(), uid, in.Label, in.Address)
		if err != nil {
			writeErr(w, r, err)
			return
		}
		out := map[string]any{"account": a}
		if tok != "" {
			out["token"] = tok
		}
		writeJSON(w, 201, out)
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
	// A keyless script's setup: its Google ID token and the code it logged.
	m.HandleFunc("POST /email-ingest/pair", s.Script(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Code string `json:"code"`
		}
		if err := readJSON(r, &in); err != nil {
			fail(w, 400, "invalid", err.Error())
			return
		}
		exp, err := rt.Accounts.PairEmailScript(r.Context(), r.Header.Get("Authorization"), in.Code)
		if err != nil {
			writeErr(w, r, err)
			return
		}
		writeJSON(w, 202, map[string]time.Time{"expires_at": exp})
	}))
	// The owner enters the code the script logged; a match connects it.
	m.HandleFunc("POST /email-ingest/accounts/{id}/pair", func(w http.ResponseWriter, r *http.Request) {
		uid, ok := owner(identify, w, r)
		if !ok {
			return
		}
		var in struct {
			Code string `json:"code"`
		}
		if err := readJSON(r, &in); err != nil {
			fail(w, 400, "invalid", err.Error())
			return
		}
		a, err := rt.Accounts.ApproveEmailPair(r.Context(), uid, r.PathValue("id"), in.Code)
		if err != nil {
			writeErr(w, r, err)
			return
		}
		writeJSON(w, 200, a)
	})
	// The owner presses Re-pair: for 15 minutes a paired account takes a
	// new script's ask; otherwise asks are refused (no phish can queue one).
	m.HandleFunc("POST /email-ingest/accounts/{id}/repair", func(w http.ResponseWriter, r *http.Request) {
		uid, ok := owner(identify, w, r)
		if !ok {
			return
		}
		a, err := rt.Accounts.RepairEmailAccount(r.Context(), uid, r.PathValue("id"))
		if err != nil {
			writeErr(w, r, err)
			return
		}
		writeJSON(w, 200, a)
	})
	m.HandleFunc("POST /mail/events", s.Script(rt.events))
	if rt.Calendar != nil {
		(&CalendarRoutes{Accounts: rt.Accounts, Apps: rt.Calendar, Server: rt.Server, Now: rt.now, Limit: s.Script}).Register(m)
	}
	if rt.Consumer == nil {
		return
	}
	m.HandleFunc("POST /push/mail", rt.push(s))
	// The account's script asks which mails to send again: those the model
	// could not read yet (budget spent or a failed call). Nothing of the
	// mail was kept, so only the script, reading Gmail, can resend it.
	m.HandleFunc("GET /mail/retry", s.Script(func(w http.ResponseWriter, r *http.Request) {
		uid, acct, err := rt.Accounts.EmailIngestCaller(r.Context(), r.Header.Get("Authorization"), r.Header.Get(TokenHeader))
		if err != nil {
			writeErr(w, r, err)
			return
		}
		un, err := rt.Consumer.Records.ListByStatus(r.Context(), uid, "unsettled")
		if err != nil {
			writeErr(w, r, err)
			return
		}
		ids := []string{}
		for _, rec := range un {
			if rec.AccountID == acct && Resend(rec) && len(ids) < maxResend {
				ids = append(ids, rec.MessageID)
			}
		}
		writeJSON(w, 200, map[string][]string{"message_ids": ids})
	}))
	m.HandleFunc("GET /mail/proposals", func(w http.ResponseWriter, r *http.Request) {
		uid, ok := owner(identify, w, r)
		if !ok {
			return
		}
		ps, err := rt.Consumer.Records.ListByStatus(r.Context(), uid, "proposal")
		if err != nil {
			writeErr(w, r, err)
			return
		}
		un, err := rt.Consumer.Records.ListByStatus(r.Context(), uid, "unsettled")
		if err != nil {
			writeErr(w, r, err)
			return
		}
		apps := map[string]store.Application{}
		for _, p := range ps {
			if len(p.Candidates) > 0 {
				as, err := rt.Consumer.Apps.MailApplications(r.Context(), uid)
				if err != nil {
					writeErr(w, r, err)
					return
				}
				for _, a := range as {
					apps[a.ID] = a
				}
				break
			}
		}
		out := ProposalsView{Proposals: []Proposal{}, Unsettled: []Proposal{}}
		for _, p := range ps {
			v := proposalOf(p)
			for _, id := range p.Candidates {
				if a, ok := apps[id]; ok {
					v.Candidates = append(v.Candidates, Candidate{ID: a.ID, Company: a.Event.Company, Title: a.Event.Title, State: a.State})
				}
			}
			out.Proposals = append(out.Proposals, v)
		}
		for _, p := range un {
			out.Unsettled = append(out.Unsettled, proposalOf(p))
		}
		writeJSON(w, 200, out)
	})
	m.HandleFunc("POST /mail/proposals/{id}/{action}", func(w http.ResponseWriter, r *http.Request) {
		uid, ok := owner(identify, w, r)
		if !ok {
			return
		}
		var in struct {
			ApplicationID string `json:"application_id"`
		}
		if err := readJSON(r, &in); err != nil {
			fail(w, 400, "invalid", "body is not the expected JSON")
			return
		}
		if err := rt.Consumer.Decide(r.Context(), uid, r.PathValue("id"), r.PathValue("action"), in.ApplicationID); err != nil {
			writeErr(w, r, err)
			return
		}
		w.WriteHeader(204)
	})
}

// maxResend bounds one run's resends.
const maxResend = 20

// maxModelAttempts stops resending a mail the model keeps failing on.
const maxModelAttempts = 5

// Resend says whether the script should send an unsettled mail again: a
// spent budget always (it resets), a failed model call a few times.
func Resend(r Record) bool {
	switch r.Reason {
	case "daily_budget", "monthly_budget":
		return true
	case "model_failed":
		return r.Attempts < maxModelAttempts
	}
	return false
}

// ProposalsView is GET /mail/proposals. Unsettled are mails the rules
// could not read and the model did not (budget spent or failed).
type ProposalsView struct {
	Proposals []Proposal `json:"proposals"`
	Unsettled []Proposal `json:"unsettled"`
}

// Proposal is one email-derived change waiting for the owner.
type Proposal struct {
	ID               string      `json:"id"`
	Label            string      `json:"label"`
	Company          string      `json:"company"`
	Role             string      `json:"role"`
	Platform         string      `json:"platform"`
	Sentence         string      `json:"sentence"`
	Deadline         *time.Time  `json:"deadline"`
	DeadlineFound    bool        `json:"deadline_found"`
	DeadlineSentence string      `json:"deadline_sentence"`
	EventStart       *time.Time  `json:"event_start"`
	Link             string      `json:"link"`
	LinkHost         string      `json:"link_host"`
	SenderDomain     string      `json:"sender_domain"`
	ReceivedAt       time.Time   `json:"received_at"`
	ApplicationID    *string     `json:"application_id"`
	By               string      `json:"by"`
	Confidence       string      `json:"confidence"`
	Reason           string      `json:"reason"`
	AccountID        string      `json:"account_id"`
	Candidates       []Candidate `json:"candidates"`
}

// Candidate is an application an ambiguous proposal could be about.
type Candidate struct {
	ID      string `json:"id"`
	Company string `json:"company"`
	Title   string `json:"title"`
	State   string `json:"state"`
}

func proposalOf(r Record) Proposal {
	p := Proposal{ID: r.ID, Label: r.Verdict.Label, Company: r.Verdict.Company, Role: r.Verdict.Role, Platform: r.Verdict.Platform,
		Sentence: r.Verdict.Sentence, Deadline: r.Note.Deadline, DeadlineFound: r.Note.DeadlineFound, DeadlineSentence: r.Note.DeadlineSentence,
		EventStart: r.Note.EventStart, Link: r.Note.Link, LinkHost: r.Note.LinkHost, SenderDomain: r.SenderDomain, ReceivedAt: r.ReceivedAt,
		By: r.Verdict.By, Confidence: r.Verdict.Confidence, Reason: r.Reason, AccountID: r.AccountID}
	if r.ApplicationID != "" {
		id := r.ApplicationID
		p.ApplicationID = &id
	}
	return p
}

// push is the mail.events push endpoint. Malformed and permanent failures
// are acked (logged without the mail); others are 503 so Pub/Sub retries.
func (rt *Routes) push(s *httpapi.Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := s.Push.Check(r); err != nil {
			fail(w, 401, "unauthenticated", "push token rejected")
			return
		}
		var env struct {
			Message struct {
				Data      string `json:"data"`
				MessageID string `json:"messageId"`
			} `json:"message"`
		}
		var msg Message
		if err := json.NewDecoder(io.LimitReader(r.Body, 2*maxMailBytes)).Decode(&env); err != nil {
			slog.Error("dropping malformed mail message")
			w.WriteHeader(204)
			return
		}
		raw, err := base64.StdEncoding.DecodeString(env.Message.Data)
		if err != nil || json.Unmarshal(raw, &msg) != nil {
			slog.Error("dropping malformed mail message", "message_id", env.Message.MessageID)
			w.WriteHeader(204)
			return
		}
		rec, err := rt.Consumer.Handle(r.Context(), msg)
		switch {
		case errors.Is(err, ErrPermanent):
			slog.Error("dropping mail message", "message_id", env.Message.MessageID, "err", err)
			w.WriteHeader(204)
		case err != nil:
			slog.Warn("mail message failed, will retry", "message_id", env.Message.MessageID, "err", err)
			w.WriteHeader(503)
		default:
			slog.Info("mail settled", "status", rec.Status, "label", rec.Verdict.Label, "by", rec.Verdict.By, "reason", rec.Reason)
			w.WriteHeader(204)
		}
	}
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
	uid, acct, err := rt.Accounts.EmailIngestCaller(r.Context(), r.Header.Get("Authorization"), r.Header.Get(TokenHeader))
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
	dry := r.Header.Get(DryRunHeader) == "1"
	if dry && rt.Topic != nil {
		// A copy set up in counting mode keeps sending the dry-run header;
		// once its owner presses "Start reading" the api reads those posts
		// instead. The script labels each mail it posted, and records are
		// keyed by message id, so nothing is read twice.
		live, err := rt.Accounts.EmailAccountLive(r.Context(), uid, acct)
		if err != nil {
			writeErr(w, r, err)
			return
		}
		dry = !live
	}
	if dry {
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
	if rt.Topic == nil {
		fail(w, 409, "dry_run_only", "only dry runs are accepted yet: set the dry-run header")
		return
	}
	if !Prefilter(m.From, m.Subject) {
		// Not recruiting mail: it goes no further than this request.
		writeJSON(w, 200, EventResult{Label: LabelIgnore, Settled: "rules"})
		return
	}
	b, _ := json.Marshal(Message{UID: uid, AccountID: acct, Mail: m})
	if err := rt.Topic.Publish(r.Context(), b); err != nil {
		slog.Error("mail publish failed", "account", acct, "err", err)
		fail(w, 503, "unavailable", "try again later")
		return
	}
	writeJSON(w, 202, EventResult{Settled: "pending"})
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

var statusOf = map[string]int{"conflict": 409, "not_found": 404, "forbidden": 403, "unauthenticated": 401, "invalid": 400, "limit": 409, "rate_limited": 429, "unavailable": 503}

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
