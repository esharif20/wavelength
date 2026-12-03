package mail_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/mail"
)

func TestOnlyTheWriterAccountGetsCalendarEventsAndSwitchingDoesNotRecreate(t *testing.T) {
	r := newRig(t)
	first, second := added{Token: r.tok}, r.add(t, "home")
	first.Account.ID = r.acct
	id := r.putApp("Globex", "Graduate Engineer", "applied")
	r.handle(t, msg("m1", "HackerRank <support-noreply@hackerrank.com>", "Globex invited you to a test",
		"Globex has invited you to complete the assessment. Please complete it within 7 days. https://www.hackerrank.com/tests/abc"))

	get := func(tok string) mail.CalendarView {
		t.Helper()
		w := r.do("GET", "/mail/calendar", nil, map[string]string{mail.TokenHeader: tok})
		var v mail.CalendarView
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &v) != nil {
			t.Fatalf("calendar %d %s", w.Code, w.Body)
		}
		return v
	}
	ack := func(tok, key, eventID, version string, deleted bool) int {
		b, _ := json.Marshal(map[string]any{"key": key, "calendar_event_id": eventID, "version": version, "deleted": deleted})
		return r.do("POST", "/mail/calendar/ack", b, map[string]string{mail.TokenHeader: tok}).Code
	}

	if v := get(second.Token); v.Writer || len(v.Events) != 0 {
		t.Fatalf("non-writer got %+v", v)
	}
	v := get(first.Token)
	if !v.Writer || len(v.Events) != 1 {
		t.Fatalf("writer got %+v", v)
	}
	e := v.Events[0]
	if e.Key != id+":assessment" || e.Action != "upsert" || e.Title != "Assessment due: Globex (HackerRank)" || e.CalendarEventID != "" ||
		!e.End.Equal(time.Date(2026, 12, 10, 23, 59, 0, 0, time.UTC)) || !strings.Contains(e.Description, "www.hackerrank.com") {
		t.Fatalf("event %+v", e)
	}
	if c := ack(second.Token, e.Key, "ev1", e.Version, false); c != 403 {
		t.Errorf("non-writer ack: %d", c)
	}
	if c := ack(first.Token, "bob__x:assessment", "ev1", e.Version, false); c != 400 {
		t.Errorf("another owner's key: %d", c)
	}
	if c := ack(first.Token, e.Key, "ev1", e.Version, false); c != 204 {
		t.Fatalf("ack: %d", c)
	}
	if v := get(first.Token); len(v.Events) != 0 {
		t.Fatalf("written event sent again %+v", v.Events)
	}
	if l := r.list(t); l.Accounts[0].LastWrittenAt == nil {
		t.Error("no last written")
	}

	// Switch the writer: the old event is not re-created in the new account.
	if w := r.do("PATCH", "/email-ingest/accounts/"+second.Account.ID, []byte(`{"calendar":true}`), alice); w.Code != 200 {
		t.Fatal(w.Code)
	}
	if v := get(second.Token); !v.Writer || len(v.Events) != 0 {
		t.Fatalf("after switch %+v", v)
	}
	if v := get(first.Token); v.Writer {
		t.Fatal("old writer still writes")
	}

	// A changed deadline is sent again; the first account's event id is not
	// given to the second account.
	r.handle(t, msg("m2", "HackerRank <support-noreply@hackerrank.com>", "Globex reminder: assessment",
		"Globex has invited you to complete the assessment. The test must be completed by 14 December."))
	v = get(second.Token)
	if len(v.Events) != 1 || v.Events[0].CalendarEventID != "" || !v.Events[0].End.Equal(time.Date(2026, 12, 14, 23, 59, 0, 0, time.UTC)) {
		t.Fatalf("changed %+v", v.Events)
	}
	if c := ack(second.Token, v.Events[0].Key, "ev2", v.Events[0].Version, false); c != 204 {
		t.Fatal(c)
	}

	// A confirmed rejection deletes the writer's own event.
	rec := r.handle(t, msg("m3", "Globex Careers <careers@globex.com>", "Your application to Globex", "We regret to inform you we will not be progressing."))
	if w := r.do("POST", "/mail/proposals/"+rec.ID+"/confirm", nil, alice); w.Code != 204 {
		t.Fatal(w.Code)
	}
	if a, _ := r.e.Store.GetApplication(context.Background(), id); a.Outcome == nil {
		t.Fatal("no outcome")
	}
	v = get(second.Token)
	if len(v.Events) != 1 || v.Events[0].Action != "delete" || v.Events[0].CalendarEventID != "ev2" {
		t.Fatalf("delete %+v", v.Events)
	}
	if c := ack(second.Token, v.Events[0].Key, "ev2", "", true); c != 204 {
		t.Fatal(c)
	}
	if v := get(second.Token); len(v.Events) != 0 {
		t.Fatalf("deleted event sent again %+v", v.Events)
	}
}

type serverCal struct {
	owns   bool
	synced []string
}

func (s *serverCal) Owns(_ context.Context, uid string) (bool, error) { return s.owns, nil }
func (s *serverCal) SyncNow(_ context.Context, uid string) error {
	s.synced = append(s.synced, uid)
	return nil
}

// Connections option B: once the owner connects a Google calendar, the api writes it; the script stops writing
// and its poll only nudges the server's sync.
func TestScriptStopsWritingOnceTheServerOwnsTheCalendar(t *testing.T) {
	sc := &serverCal{}
	r := newRigWith(t, func(rt *mail.Routes) { rt.Server = sc })
	r.putApp("Globex", "Graduate Engineer", "applied")
	r.handle(t, msg("m1", "HackerRank <support-noreply@hackerrank.com>", "Globex invited you to a test",
		"Globex has invited you to complete the assessment. Please complete it within 7 days. https://www.hackerrank.com/tests/abc"))
	get := func() mail.CalendarView {
		w := r.do("GET", "/mail/calendar", nil, map[string]string{mail.TokenHeader: r.tok})
		var v mail.CalendarView
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &v) != nil {
			t.Fatalf("calendar %d %s", w.Code, w.Body)
		}
		return v
	}
	if v := get(); !v.Writer || len(v.Events) != 1 || len(sc.synced) != 0 {
		t.Fatalf("before: %+v, synced %v", v, sc.synced)
	}
	sc.owns = true
	if v := get(); v.Writer || len(v.Events) != 0 {
		t.Fatalf("script still writes: %+v", v)
	}
	if len(sc.synced) != 1 || sc.synced[0] != "alice" {
		t.Fatalf("server sync not run: %v", sc.synced)
	}
	b, _ := json.Marshal(map[string]any{"key": "x:assessment", "calendar_event_id": "e", "version": "v"})
	if c := r.do("POST", "/mail/calendar/ack", b, map[string]string{mail.TokenHeader: r.tok}).Code; c != 403 {
		t.Fatalf("script ack after the server took over: %d", c)
	}
}
