package core

import (
	"testing"

	"github.com/esharif20/wavelength/services/api/internal/store"
)

// A delivered job whose role type ingest inferred passes a Graduate-only
// profile's re-check; the same job without the inference does not.
func TestRulesAllowInferredRole(t *testing.T) {
	r := &store.Rules{RoleTypes: []string{"graduate"}}
	if rulesAllow(r, store.DeliveryEvent{Title: "AI Engineer"}) {
		t.Fatal("unstated passed")
	}
	if !rulesAllow(r, store.DeliveryEvent{Title: "AI Engineer", InferredRole: "graduate"}) {
		t.Fatal("inferred graduate hidden")
	}
	if rulesAllow(r, store.DeliveryEvent{Title: "Senior AI Engineer", InferredRole: "graduate"}) {
		t.Fatal("senior title passed")
	}
}
