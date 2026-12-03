package mail

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/core"
	"github.com/esharif20/wavelength/services/api/internal/store"
)

// Apps is core's side: apply a mail to the owner's applications.
type Apps interface {
	ApplyMail(ctx context.Context, uid string, u core.MailUpdate, confirm bool) (core.MailResult, error)
}

// Message is one mail.events message: the owner, the account and the mail.
// It is the only place the text travels after the request.
type Message struct {
	UID       string `json:"uid"`
	AccountID string `json:"account_id"`
	Mail      Mail   `json:"mail"`
}

// Consumer settles mail.events messages.
type Consumer struct {
	Records Records
	Apps    Apps
	// Model is nil when no model is configured: mail the rules cannot
	// settle is then kept as unsettled.
	Model  Model
	Budget Budget
	// DailyCalls is the model's own daily call cap (MAIL_DAILY_CALLS).
	DailyCalls int
	// Ceiling is the monthly micro-USD ceiling shared with tailor.
	Ceiling   int64
	MaxOutput int
	Now       func() time.Time
}

// ErrPermanent marks a message that retrying cannot help.
var ErrPermanent = errors.New("permanent")

// Handle settles one mail. A message seen before changes nothing. An
// error wrapping ErrPermanent is acked; any other error is retried.
func (c *Consumer) Handle(ctx context.Context, msg Message) (Record, error) {
	m := msg.Mail
	if msg.UID == "" || msg.AccountID == "" || m.MessageID == "" {
		return Record{}, fmt.Errorf("%w: missing uid, account or message id", ErrPermanent)
	}
	id := RecordID(msg.UID, msg.AccountID, m.MessageID)
	if r, err := c.Records.Get(ctx, id); err == nil && r.Status != "unsettled" {
		return r, nil
	} else if err != nil && !errors.Is(err, store.ErrNotFound) {
		return Record{}, err
	}
	_, domain := senderParts(m.From)
	rec := Record{ID: id, UID: msg.UID, AccountID: msg.AccountID, MessageID: m.MessageID, SenderDomain: domain,
		ReceivedAt: m.Date.UTC(), CreatedAt: c.now().UTC()}

	v, ok := Rules(m)
	var deadline, eventStart *time.Time
	var deadlineSentence, link string
	if !ok {
		var reason string
		v, deadline, eventStart, deadlineSentence, link, reason = c.ask(ctx, m)
		if reason != "" {
			rec.Status, rec.Reason = "unsettled", reason
			return rec, c.Records.Put(ctx, rec)
		}
	}
	rec.Verdict = v
	if v.Label == LabelIgnore {
		rec.Status, rec.Verdict.Sentence = "ignored", ""
		return rec, c.create(ctx, rec)
	}
	note := store.MailNote{Label: v.Label, Sentence: v.Sentence, Platform: v.Platform, EventStart: eventStart}
	// The rules' deadline reading comes first: it quotes the mail by
	// construction. The model's is used only when it quoted its sentence.
	if t, s, ok := Deadline(m.Text, m.Date); ok {
		note.Deadline, note.DeadlineSentence, note.DeadlineFound = &t, s, true
	} else if deadline != nil {
		note.Deadline, note.DeadlineSentence, note.DeadlineFound = deadline, deadlineSentence, true
	}
	if link == "" {
		link = findLink(m.Text, domain)
	}
	if link != "" {
		if u, err := url.Parse(link); err == nil {
			note.Link, note.LinkHost = link, u.Hostname()
		}
	}
	rec.Note = note
	res, err := c.Apps.ApplyMail(ctx, msg.UID, core.MailUpdate{Label: v.Label, Company: v.Company, Role: v.Role, High: v.Confidence == "high", Note: note}, false)
	var ce *core.Error
	switch {
	case errors.As(err, &ce) && (ce.Code == "not_found" || ce.Code == "invalid"):
		return Record{}, fmt.Errorf("%w: %s", ErrPermanent, ce.Code)
	case err != nil:
		return Record{}, err
	}
	rec.ApplicationID, rec.Reason = res.ApplicationID, res.Reason
	switch {
	case res.Proposal:
		rec.Status = "proposal"
	case res.Moved:
		rec.Status = "applied"
	default:
		rec.Status = "noted"
	}
	return rec, c.create(ctx, rec)
}

func (c *Consumer) create(ctx context.Context, r Record) error {
	err := c.Records.Create(ctx, r)
	if errors.Is(err, store.ErrExists) {
		// An unsettled record retried, or a race with a redelivery.
		return c.Records.Put(ctx, r)
	}
	return err
}

// ask runs the model inside the budget. reason is non-empty when there is
// no usable answer: "no_model", "daily_budget", "monthly_budget",
// "unpriced", "model_failed" or "model_invalid".
func (c *Consumer) ask(ctx context.Context, m Mail) (v Verdict, deadline, eventStart *time.Time, deadlineSentence, link, reason string) {
	if c.Model == nil {
		return v, nil, nil, "", "", "no_model"
	}
	worst, priced := WorstCase(c.Model.Name(), m, c.MaxOutput)
	if !priced {
		return v, nil, nil, "", "", "unpriced"
	}
	now := c.now().UTC()
	month := "gemini_month_" + now.Format("2006-01")
	callID := newCallID()
	got, err := c.Budget.Reserve(ctx, "mail_"+now.Format("2006-01-02"), c.DailyCalls, month, worst, c.Ceiling, callID)
	switch {
	case err != nil:
		slog.Warn("mail budget reserve failed", "err", err)
		return v, nil, nil, "", "", "model_failed"
	case got == "daily":
		return v, nil, nil, "", "", "daily_budget"
	case got == "month":
		return v, nil, nil, "", "", "monthly_budget"
	}
	a, use, err := c.Model.Read(ctx, m)
	actual := worst
	if use.In > 0 || use.Out > 0 {
		actual, _ = Cost(c.Model.Name(), use.In, use.Out)
	}
	if err := c.Budget.Settle(ctx, month, callID, actual); err != nil {
		// The worst case stays charged: over-counting is the safe side.
		slog.Warn("mail budget settle failed", "err", err)
	}
	if err != nil {
		slog.Warn("mail model failed", "err", err)
		return v, nil, nil, "", "", "model_failed"
	}
	v, deadline, eventStart, deadlineSentence, link, ok := Validate(a, m)
	if !ok {
		return v, nil, nil, "", "", "model_invalid"
	}
	return v, deadline, eventStart, deadlineSentence, link, ""
}

var urlRe = regexp.MustCompile(`https://[^\s<>"')\]]+`)

// findLink is the first https link in the text on a known assessment
// platform, else on the sender's own domain. Links are never fetched.
func findLink(text, senderDomain string) string {
	var own string
	for _, l := range urlRe.FindAllString(text, 20) {
		u, err := url.Parse(strings.TrimRight(l, ".,;"))
		if err != nil {
			continue
		}
		h := strings.ToLower(u.Hostname())
		if platformOf(h) != "" {
			return u.String()
		}
		if own == "" && senderDomain != "" && (h == senderDomain || strings.HasSuffix(h, "."+senderDomain)) {
			own = u.String()
		}
	}
	return own
}

func (c *Consumer) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

func newCallID() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// Decide applies (confirm) or drops (dismiss) one of the owner's proposals.
func (c *Consumer) Decide(ctx context.Context, uid, id, action string) error {
	r, err := c.Records.Get(ctx, id)
	if errors.Is(err, store.ErrNotFound) || (err == nil && r.UID != uid) {
		return notFound()
	}
	if err != nil {
		return err
	}
	if r.Status != "proposal" {
		return conflict()
	}
	switch action {
	case "dismiss":
		r.Status = "dismissed"
	case "confirm":
		res, err := c.Apps.ApplyMail(ctx, uid, core.MailUpdate{Label: r.Verdict.Label, Company: r.Verdict.Company, Role: r.Verdict.Role,
			High: true, Note: r.Note, ApplicationID: r.ApplicationID}, true)
		if err != nil {
			return err
		}
		r.Status, r.ApplicationID = "confirmed", res.ApplicationID
	default:
		return notFound()
	}
	return c.Records.Put(ctx, r)
}

func notFound() error { return core.MailError("not_found", "no such proposal") }
func conflict() error { return core.MailError("conflict", "this proposal was already decided") }
