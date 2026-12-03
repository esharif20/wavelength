package store

import (
	"reflect"
	"strings"
	"testing"
)

// UpdateSubscription writes an explicit field list (Update, so a PATCH
// racing a DELETE cannot resurrect the doc). A field missing from it is
// silently never saved in Firestore while the Mem store, which keeps the
// whole struct, passes every test: on 2026-12-03 pick_k, bar_n and bar_at
// (calibrated bars), expires_at and last_seen_at (recent searches) were
// all lost that way. Every stored field is written or named immutable.
func TestUpdateSubscriptionWritesEveryMutableField(t *testing.T) {
	immutable := map[string]bool{"owner_uid": true, "created_at": true, "kind": true, "recent": true}
	written := map[string]bool{}
	for _, u := range subUpdates(Subscription{}) {
		written[u.Path] = true
	}
	ty := reflect.TypeOf(Subscription{})
	for i := range ty.NumField() {
		name := strings.Split(ty.Field(i).Tag.Get("firestore"), ",")[0]
		if name == "" || name == "-" || immutable[name] {
			continue
		}
		if !written[name] {
			t.Errorf("UpdateSubscription never writes %q", name)
		}
	}
}
