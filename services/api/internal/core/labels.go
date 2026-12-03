package core

import (
	"context"
	"slices"
	"strings"

	"github.com/esharif20/wavelength/services/api/internal/store"
)

// Verdicts are the labels the owner can put on a job (JR-69): "show
// anyway" on a job a rule or the gate hid, and the reasons a shown job is
// wrong. They feed the labelled set that eligibility and ranking changes
// are measured against.
var Verdicts = []string{"show_anyway", "wrong_level", "wrong_field", "wrong_industry", "not_eligible", "pay_too_low", "good_fit"}

// PutLabel stores uid's verdict on eventID (the latest replaces any
// earlier one). The owner needs a profile; labels go with it.
func (s *Service) PutLabel(ctx context.Context, uid, eventID, verdict string) (store.Label, error) {
	eventID = strings.TrimSpace(eventID)
	if eventID == "" || len(eventID) > 64 {
		return store.Label{}, errf("invalid", "event_id is required")
	}
	if !slices.Contains(Verdicts, verdict) {
		return store.Label{}, errf("invalid", "verdict must be one of %s", strings.Join(Verdicts, "|"))
	}
	if _, err := s.GetProfile(ctx, uid); err != nil {
		return store.Label{}, err
	}
	l := store.Label{UID: uid, EventID: eventID, Verdict: verdict, CreatedAt: s.now().UTC()}
	return l, s.Store.PutLabel(ctx, l)
}
