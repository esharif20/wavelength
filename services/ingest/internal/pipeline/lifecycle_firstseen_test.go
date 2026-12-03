package pipeline

import (
	"testing"
	"time"
)

func TestFirstSeenIsSetOnceAndNeverFromABaseline(t *testing.T) {
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	early := now.Add(-48 * time.Hour)
	cases := []struct {
		name string
		prev *Stored
		want time.Time
	}{
		{"new job", nil, now},
		{"kept from an earlier sweep", &Stored{Source: "greenhouse", FirstSeen: early, IngestAt: now.Add(-time.Hour)}, early},
		{"doc from before first_seen", &Stored{Source: "lever", IngestAt: early}, early},
		{"alert doc taken over by a board", &Stored{Source: alertSource, IngestAt: early}, now},
		{"capture doc taken over by a board", &Stored{Source: "capture", IngestAt: early}, now},
	}
	for _, c := range cases {
		if got := firstSeen(c.prev, now); !got.Equal(c.want) {
			t.Errorf("%s: got %v want %v", c.name, got, c.want)
		}
	}
}
