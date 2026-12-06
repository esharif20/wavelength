package store

import (
	"testing"

	"github.com/esharif20/wavelength/services/ingest/internal/radar"
)

// Every kind polled per company has a radar interval; without one the
// tick drops it after the store listed it.
func TestPollableKindsHaveIntervals(t *testing.T) {
	for k := range pollable {
		if _, ok := radar.Intervals[k]; !ok {
			t.Errorf("%s has no radar interval", k)
		}
	}
	for _, k := range []string{"jsonld", "oracle", "amazon", "workday"} {
		if !pollable[k] {
			t.Errorf("%s not polled", k)
		}
	}
}
