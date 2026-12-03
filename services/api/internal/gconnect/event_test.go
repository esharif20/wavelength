package gconnect

import (
	"testing"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/mail"
)

// Server-written events keep what the script wrote: the key as a private property (so a retry updates rather than
// duplicates) and popup reminders a day and two hours before.
func TestEventCarriesKeyAndTheScriptsReminders(t *testing.T) {
	s := time.Date(2026, 12, 5, 12, 0, 0, 0, time.FixedZone("BST", 3600))
	e := event(mail.CalEvent{Key: "u__e1:interview", Version: "v1", Title: "Interview: Acme", Start: s, End: s.Add(time.Hour)})
	if e.ExtendedProperties.Private["wavelength_key"] != "u__e1:interview" || e.Start.DateTime != "2026-12-05T11:00:00Z" {
		t.Fatalf("event = %+v %+v", e.ExtendedProperties, e.Start)
	}
	r := e.Reminders
	if r == nil || r.UseDefault || len(r.Overrides) != 2 || r.Overrides[0].Minutes != 1440 || r.Overrides[1].Minutes != 120 {
		t.Fatalf("reminders = %+v", r)
	}
}
