package mail

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/store"
)

// Calendar is core's side of the calendar sync.
type Calendar interface {
	MailApplications(ctx context.Context, uid string) ([]store.Application, error)
	AckCalendar(ctx context.Context, uid, accountID, appID, kind string, e store.CalendarEntry) error
}

// Event kinds the script writes, one per kind per application.
const (
	KindAssessment = "assessment"
	KindInterview  = "interview"
)

// CalEvent is one calendar change for the writer account's script. Action
// is "upsert" or "delete". CalendarEventID is set when this account wrote
// the event before, so the script updates it rather than adding another.
type CalEvent struct {
	Key             string    `json:"key"`
	ApplicationID   string    `json:"application_id"`
	Kind            string    `json:"kind"`
	Action          string    `json:"action"`
	Title           string    `json:"title"`
	Start           time.Time `json:"start"`
	End             time.Time `json:"end"`
	Description     string    `json:"description"`
	Version         string    `json:"version"`
	CalendarEventID string    `json:"calendar_event_id,omitempty"`
}

// CalendarView is GET /mail/calendar. Only the account marked as the
// calendar writer gets events; the others get writer false and none.
type CalendarView struct {
	Writer bool       `json:"writer"`
	Events []CalEvent `json:"events"`
}

// interviewLength is the block an interview with only a start time gets.
const interviewLength = time.Hour

// assessmentBlock is the event that ends at an assessment's deadline.
const assessmentBlock = 30 * time.Minute

// Pending is what accountID's script should write now. An event already
// written at its current version is not sent again, whoever wrote it, so
// switching the writer account does not re-create old events.
func Pending(apps []store.Application, accountID string, now time.Time) []CalEvent {
	out := []CalEvent{}
	for _, a := range apps {
		if a.Outcome != nil && *a.Outcome == "rejected" {
			// The writer removes the events it made; another account's
			// events are left to that account's owner.
			for _, kind := range []string{KindAssessment, KindInterview} {
				if have, ok := a.Calendar[kind]; ok && !have.Deleted && have.WrittenBy == accountID {
					out = append(out, CalEvent{Key: a.ID + ":" + kind, ApplicationID: a.ID, Kind: kind, Action: "delete", CalendarEventID: have.EventID})
				}
			}
			continue
		}
		for _, e := range wanted(a) {
			if e.End.Before(now.Add(-24 * time.Hour)) {
				continue
			}
			have, ok := a.Calendar[e.Kind]
			if ok && have.Version == e.Version && !have.Deleted {
				continue
			}
			e.Action = "upsert"
			if ok && have.WrittenBy == accountID && !have.Deleted {
				e.CalendarEventID = have.EventID
			}
			out = append(out, e)
		}
	}
	return out
}

// wanted are the events an application's latest mail note calls for.
func wanted(a store.Application) []CalEvent {
	n := a.Mail
	if n == nil {
		return nil
	}
	company := strings.TrimSpace(a.Event.Company)
	if company == "" {
		company = "application"
	}
	var out []CalEvent
	if n.Label == LabelAssessment && n.DeadlineFound && n.Deadline != nil {
		title := "Assessment due: " + company
		if n.Platform != "" {
			title += " (" + n.Platform + ")"
		}
		desc := describe(n.DeadlineSentence, n)
		out = append(out, CalEvent{Kind: KindAssessment, Title: title, Start: n.Deadline.Add(-assessmentBlock).UTC(), End: n.Deadline.UTC(), Description: desc})
	}
	if n.EventStart != nil {
		desc := describe(n.Sentence, n)
		out = append(out, CalEvent{Kind: KindInterview, Title: "Interview: " + company, Start: n.EventStart.UTC(), End: n.EventStart.Add(interviewLength).UTC(), Description: desc})
	}
	for i := range out {
		out[i].ApplicationID = a.ID
		out[i].Key = a.ID + ":" + out[i].Kind
		h := sha1.Sum([]byte(out[i].Title + "|" + out[i].Start.Format(time.RFC3339) + "|" + out[i].End.Format(time.RFC3339) + "|" + out[i].Description))
		out[i].Version = hex.EncodeToString(h[:6])
	}
	return out
}

func describe(sentence string, n *store.MailNote) string {
	var b strings.Builder
	if sentence != "" {
		b.WriteString("“" + sentence + "”\n")
	}
	if n.Link != "" {
		b.WriteString("Link (" + n.LinkHost + "): " + n.Link + "\n")
	}
	b.WriteString("Added by Wavelength from your email.")
	return b.String()
}

// CalendarRoutes are the script's calendar endpoints (token auth).
// ServerCalendar is a calendar the api writes itself with the owner's Google
// grant (Connections option B). When the owner has one, no script writes:
// a script's poll only runs the server's sync, on the script's own cadence.
type ServerCalendar interface {
	Owns(ctx context.Context, uid string) (bool, error)
	SyncNow(ctx context.Context, uid string) error
}

type CalendarRoutes struct {
	Accounts Accounts
	Apps     Calendar
	Server   ServerCalendar
	Now      func() time.Time
	// Limit caps the script's calls (httpapi.Server.Script); nil: none.
	Limit func(http.HandlerFunc) http.HandlerFunc
}

func (c *CalendarRoutes) Register(m *http.ServeMux) {
	limit := c.Limit
	if limit == nil {
		limit = func(h http.HandlerFunc) http.HandlerFunc { return h }
	}
	m.HandleFunc("GET /mail/calendar", limit(func(w http.ResponseWriter, r *http.Request) {
		uid, acct, ok := c.writer(w, r)
		if !ok {
			return
		}
		if acct == "" {
			writeJSON(w, 200, CalendarView{Events: []CalEvent{}})
			return
		}
		apps, err := c.Apps.MailApplications(r.Context(), uid)
		if err != nil {
			writeErr(w, r, err)
			return
		}
		writeJSON(w, 200, CalendarView{Writer: true, Events: Pending(apps, acct, c.Now())})
	}))
	m.HandleFunc("POST /mail/calendar/ack", limit(func(w http.ResponseWriter, r *http.Request) {
		uid, acct, ok := c.writer(w, r)
		if !ok {
			return
		}
		if acct == "" {
			fail(w, 403, "forbidden", "this account does not write calendar events")
			return
		}
		var in struct {
			Key             string `json:"key"`
			CalendarEventID string `json:"calendar_event_id"`
			Version         string `json:"version"`
			Deleted         bool   `json:"deleted"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 4<<10)).Decode(&in); err != nil {
			fail(w, 400, "invalid", "ack is not the expected JSON")
			return
		}
		i := strings.LastIndex(in.Key, ":")
		if i < 0 || !strings.HasPrefix(in.Key, uid+"__") || len(in.CalendarEventID) > 1024 || len(in.Version) > 64 {
			fail(w, 400, "invalid", "bad key")
			return
		}
		appID, kind := in.Key[:i], in.Key[i+1:]
		if kind != KindAssessment && kind != KindInterview {
			fail(w, 400, "invalid", "bad kind")
			return
		}
		if err := c.Apps.AckCalendar(r.Context(), uid, acct, appID, kind, store.CalendarEntry{EventID: in.CalendarEventID, Version: in.Version, Deleted: in.Deleted}); err != nil {
			writeErr(w, r, err)
			return
		}
		slog.Info("mail calendar written", "account", acct, "kind", kind, "deleted", in.Deleted)
		w.WriteHeader(204)
	}))
}

// writer resolves the token; acct is "" when the account is not the
// calendar writer.
func (c *CalendarRoutes) writer(w http.ResponseWriter, r *http.Request) (uid, acct string, ok bool) {
	uid, id, err := c.Accounts.EmailIngestCaller(r.Context(), r.Header.Get("Authorization"), r.Header.Get(TokenHeader))
	if err != nil {
		writeErr(w, r, err)
		return "", "", false
	}
	as, err := c.Accounts.EmailAccounts(r.Context(), uid)
	if err != nil {
		writeErr(w, r, err)
		return "", "", false
	}
	if c.Server != nil {
		owns, err := c.Server.Owns(r.Context(), uid)
		if err != nil {
			writeErr(w, r, err)
			return "", "", false
		}
		if owns {
			if err := c.Server.SyncNow(r.Context(), uid); err != nil {
				// The cause can come from Google and is not logged (gconnect logs its own class).
				slog.Warn("server calendar sync failed")
			}
			return uid, "", true
		}
	}
	for _, a := range as {
		if a.ID == id && a.Calendar {
			return uid, id, true
		}
	}
	return uid, "", true
}
