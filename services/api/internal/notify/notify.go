// Package notify sends web push notifications to the owner's devices through
// Firebase Cloud Messaging (JR-32). Each trigger buzzes at most once: a job
// or hiring_soon Delivery only when its create-if-absent made a new doc, and
// ladder-ready and closing-soon through a push_sent marker created first.
//
// A notification carries a title, the company, at most the match score and
// a deep link: never CV text.
package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/esharif20/wavelength/services/api/internal/calendar"
	"io"
	"log/slog"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/store"
)

// Message is one notification.
type Message struct {
	Title   string
	Body    string
	Link    string // app path, e.g. "/#/tailor/<event_id>"
	Kind    string // job | hiring_soon | ladder_ready | closing
	EventID string
}

// ErrUnregistered means the token is dead (app uninstalled, permission
// revoked): the device is dropped.
var ErrUnregistered = errors.New("push token unregistered")

type Sender interface {
	Send(ctx context.Context, token string, m Message) error
}

// FCM sends through the FCM HTTP v1 API. HTTP must carry OAuth credentials
// with the firebase.messaging scope.
type FCM struct {
	HTTP    *http.Client
	Project string
	// AppURL is the web app's https origin; FCM needs an absolute link.
	AppURL string
	// Endpoint overrides the API base in tests.
	Endpoint string
}

// MaxTitle and MaxBody bound the notification text in runes: job titles come
// from ads, and a payload FCM rejects would fail every device.
const (
	MaxTitle = 100
	MaxBody  = 200
)

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

func (f FCM) Send(ctx context.Context, token string, m Message) error {
	web := map[string]any{"notification": map[string]string{"title": clip(m.Title, MaxTitle), "body": clip(m.Body, MaxBody)}}
	if strings.HasPrefix(f.AppURL, "https://") {
		web["fcm_options"] = map[string]string{"link": strings.TrimRight(f.AppURL, "/") + m.Link}
	}
	body, _ := json.Marshal(map[string]any{"message": map[string]any{
		"token":   token,
		"data":    map[string]string{"kind": m.Kind, "event_id": m.EventID, "link": m.Link},
		"webpush": web,
	}})
	base := f.Endpoint
	if base == "" {
		base = "https://fcm.googleapis.com"
	}
	req, err := http.NewRequestWithContext(ctx, "POST", base+"/v1/projects/"+f.Project+"/messages:send", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := f.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == 200 {
		return nil
	}
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	var e struct {
		Error struct {
			Status  string `json:"status"`
			Message string `json:"message"`
			Details []struct {
				ErrorCode string `json:"errorCode"`
			} `json:"details"`
		} `json:"error"`
	}
	_ = json.Unmarshal(b, &e)
	for _, d := range e.Error.Details {
		if d.ErrorCode == "UNREGISTERED" {
			return ErrUnregistered
		}
	}
	// 404 and a 400 that names the token mean the token is dead. Any other
	// INVALID_ARGUMENT is about our payload, and must not cost a device.
	if resp.StatusCode == 404 || (resp.StatusCode == 400 && strings.Contains(e.Error.Message, "registration token")) {
		return ErrUnregistered
	}
	return fmt.Errorf("fcm: HTTP %d %s", resp.StatusCode, e.Error.Status)
}

// KeptStates are the application states a closing-soon push covers.
var KeptStates = map[string]bool{"shortlist": true, "tailoring": true, "ready": true, "applied": true, "assessment": true, "interview": true}

// Notifier decides what to send and sends it. Store must be the plain
// store, not the notifying wrapper.
type Notifier struct {
	Store  store.Store
	Sender Sender
	Now    func() time.Time
}

func (n *Notifier) now() time.Time {
	if n.Now == nil {
		return time.Now()
	}
	return n.Now()
}

// send pushes m to every device of uid. Best effort: the trigger already
// happened and will not repeat, so failures are logged, not returned.
func (n *Notifier) send(ctx context.Context, uid string, m Message) int {
	if n == nil || n.Sender == nil {
		return 0
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	tokens, err := n.Store.ListDevices(ctx, uid)
	if err != nil {
		slog.Warn("push: list devices", "err", err)
		return 0
	}
	sent := 0
	for _, t := range tokens {
		switch err := n.Sender.Send(ctx, t, m); {
		case errors.Is(err, ErrUnregistered):
			if err := n.Store.DeleteDevice(ctx, uid, t); err != nil {
				slog.Warn("push: drop dead token", "err", err)
			}
		case err != nil:
			slog.Warn("push: send failed", "kind", m.Kind, "event_id", m.EventID, "err", err)
		default:
			sent++
		}
	}
	return sent
}

func label(title, company string) string {
	if company == "" {
		return title
	}
	return title + " at " + company
}

// Delivered runs after a Delivery doc was created (never for an existing
// one). It buzzes for the owner's profile subscription only: a job above
// the bar while today's count of such jobs is within the daily cap, or a
// hiring_soon.
func (n *Notifier) Delivered(ctx context.Context, d store.Delivery) {
	if n == nil || d.Sandbox || (d.Kind != "job" && d.Kind != "hiring_soon") || (d.Verdict != nil && !d.Verdict.Show) {
		return
	}
	p, err := n.Store.GetProfile(ctx, d.OwnerUID)
	if err != nil || p.SubID != d.SubID || p.Status == store.ProfileDeleting {
		return
	}
	if d.Kind == "hiring_soon" {
		n.send(ctx, d.OwnerUID, Message{Title: d.Event.Company + " may be hiring soon",
			Body: fmt.Sprintf("%d signals in the last 30 days", len(d.Signals)), Link: "/#/jobs", Kind: d.Kind, EventID: d.EventID})
		return
	}
	if d.BelowBar || d.Score < p.Threshold || d.ClosedAt != nil {
		return
	}
	now := n.now().UTC()
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC).Format(time.RFC3339Nano)
	ds, err := n.Store.ListDeliveriesSince(ctx, d.SubID, day)
	if err != nil {
		slog.Warn("push: count today's deliveries", "err", err)
		return
	}
	count := 0
	for _, x := range ds {
		if x.Kind == "job" && x.Score >= p.Threshold && (x.Verdict == nil || x.Verdict.Show) {
			count++
		}
	}
	if count > p.DailyCap {
		return // today's cap is full: it waits in the inbox's "below" list
	}
	n.send(ctx, d.OwnerUID, Message{Title: "New job: " + d.Event.Title,
		Body: fmt.Sprintf("%s · match %.2f", d.Event.Company, d.Score), Link: "/#/jobs", Kind: "job", EventID: d.EventID})
}

// ReadyWindow is how far back Tick looks for applications that turned
// ready. It is wider than the tick interval so a missed tick loses
// nothing; the marker stops a second push.
const ReadyWindow = 2 * time.Hour

// Ladder buzzes once per tailoring that reached ready (tailor moves the
// application to ready in the same step) within ReadyWindow. Tailor writes
// Firestore directly, so the api sees it on the tick, not at once.
func (n *Notifier) Ladder(ctx context.Context) (int, error) {
	now := n.now().UTC()
	apps, err := n.Store.ListApplicationsInState(ctx, "ready")
	if err != nil {
		return 0, err
	}
	sent := 0
	for _, a := range apps {
		if a.UID == "" || a.UpdatedAt.Before(now.Add(-ReadyWindow)) {
			continue
		}
		t, err := n.Store.GetTailoring(ctx, store.UserDocID(a.UID, a.EventID))
		if errors.Is(err, store.ErrNotFound) || err == nil && t.Status != "ready" {
			continue // moved to ready by hand, not by a finished ladder
		}
		if err != nil {
			return sent, err
		}
		ok, err := n.mark(ctx, a.UID, "ladder__"+a.EventID, now)
		if err != nil {
			return sent, err
		}
		if ok {
			n.send(ctx, a.UID, Message{Title: "Tailored CV ready", Body: label(a.Event.Title, a.Event.Company),
				Link: "/#/tailor/" + a.EventID, Kind: "ladder_ready", EventID: a.EventID})
			sent++
		}
	}
	return sent, nil
}

// mark creates the sent marker; false if it already existed or the user is
// gone or being deleted. The store checks the profile in the same
// transaction as the write, so no marker outlives the DELETE cascade.
func (n *Notifier) mark(ctx context.Context, uid, key string, now time.Time) (bool, error) {
	switch err := n.Store.CreatePushMarker(ctx, uid, key, now); {
	case errors.Is(err, store.ErrExists), errors.Is(err, store.ErrNotFound):
		return false, nil
	case err != nil:
		return false, err
	}
	return true, nil
}

// Tick runs the scheduled triggers: ladder ready and closing soon.
func (n *Notifier) Tick(ctx context.Context) (ladder, closing int, err error) {
	if ladder, err = n.Ladder(ctx); err != nil {
		return
	}
	closing, err = n.Closing(ctx)
	return
}

// Closing buzzes once per kept, open job whose closing time (the
// application's, else the job card's, as the calendar feed reads it) falls
// in the next 24 hours. Run it from a scheduler tick; returns how many it
// sent for.
func (n *Notifier) Closing(ctx context.Context) (int, error) {
	now := n.now().UTC()
	states := make([]string, 0, len(KeptStates))
	for st := range KeptStates {
		states = append(states, st)
	}
	sort.Strings(states)
	sent := 0
	for _, st := range states {
		apps, err := n.Store.ListApplicationsInState(ctx, st)
		if err != nil {
			return sent, err
		}
		for _, a := range apps {
			t, ok := calendar.ClosesAt(a)
			if !ok || t.Before(now) || !t.Before(now.Add(24*time.Hour)) || a.ClosedAt != nil || a.UID == "" {
				continue
			}
			ok, err := n.mark(ctx, a.UID, "closing__"+a.EventID, now)
			if err != nil {
				return sent, err
			}
			if !ok {
				continue
			}
			n.send(ctx, a.UID, Message{Title: "Closes within 24 h", Body: label(a.Event.Title, a.Event.Company),
				Link: "/#/tailor/" + a.EventID, Kind: "closing", EventID: a.EventID})
			sent++
		}
	}
	return sent, nil
}

// Store wraps a store.Store so every Delivery the create-if-absent actually
// creates, from any writer (core's matches or hiring's signals), reaches
// the Notifier. A redelivered message gets ErrExists and never buzzes.
type Store struct {
	store.Store
	N *Notifier
}

func (s Store) CreateDelivery(ctx context.Context, d store.Delivery) error {
	if err := s.Store.CreateDelivery(ctx, d); err != nil {
		return err
	}
	s.N.Delivered(ctx, d)
	return nil
}

// RefreshDelivery passes a below-bar alert delivery that now clears the
// bar to the Notifier. Core refreshes only deliveries that were below the
// bar, so this buzzes at most once per job.
func (s Store) RefreshDelivery(ctx context.Context, d store.Delivery) error {
	if err := s.Store.RefreshDelivery(ctx, d); err != nil {
		return err
	}
	if !d.BelowBar {
		s.N.Delivered(ctx, d)
	}
	return nil
}
