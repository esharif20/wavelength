package store

import (
	"reflect"
	"strings"
	"testing"

	"github.com/esharif20/wavelength/services/ingest/internal/pipeline"
)

// Every Stored field the pipeline reads back must be written by Put, or
// a later poll sees its zero value. A missing loc_v made every poll
// republish every open job as "refreshed".
func TestEventDocWritesEveryStoredField(t *testing.T) {
	doc := eventDoc(pipeline.Stored{})
	st := reflect.TypeOf(pipeline.Stored{})
	for i := 0; i < st.NumField(); i++ {
		tag := strings.Split(st.Field(i).Tag.Get("firestore"), ",")[0]
		if tag == "" || tag == "-" {
			continue
		}
		// first_seen is set once and only when known, so a zero is not written.
		if tag == "first_seen" {
			continue
		}
		if _, ok := doc[tag]; !ok {
			t.Errorf("Put does not write %s (Stored.%s)", tag, st.Field(i).Name)
		}
	}
}
