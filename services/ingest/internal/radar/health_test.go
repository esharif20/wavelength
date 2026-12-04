package radar

import (
	"context"
	"testing"
	"time"
)

func TestHealthBreakerOpensCoolsAndHalfOpens(t *testing.T) {
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	var h Health
	h.Record(true, 300*time.Millisecond, 40, false, 40, 0, time.Hour, now)
	if h.Jobs != 40 || h.JobsDelta != 40 || h.LatencyMs != 300 || h.OKRate != 1 || h.DayOpened != 40 {
		t.Fatalf("first good poll: %+v", h)
	}
	for i := 1; i <= BreakerFails; i++ {
		h.Record(false, time.Second, 0, false, 0, 0, time.Hour, now)
		if (i < BreakerFails) == (h.Breaker == "open") {
			t.Fatalf("after %d failures breaker %q", i, h.Breaker)
		}
	}
	if !h.Shut(now.Add(59*time.Minute)) || h.Shut(now.Add(time.Hour)) {
		t.Fatalf("first cool-off should be one interval: until %v", h.Until)
	}
	if h.State(now.Add(time.Hour)) != "half_open" {
		t.Fatalf("state after cool-off: %q", h.State(now.Add(time.Hour)))
	}
	// A failed trial reopens for twice as long.
	h.Record(false, time.Second, 0, false, 0, 0, time.Hour, now.Add(time.Hour))
	if !h.Shut(now.Add(2*time.Hour+59*time.Minute)) || h.Shut(now.Add(3*time.Hour)) {
		t.Fatalf("second cool-off: until %v", h.Until)
	}
	if h.OKRate >= 0.5 || h.LastGoodAt != now {
		t.Fatalf("ok rate %v last good %v", h.OKRate, h.LastGoodAt)
	}
	// A good trial closes it and the count delta is against the last good poll.
	h.Record(true, time.Second, 35, false, 0, 5, time.Hour, now.Add(3*time.Hour))
	if h.Breaker != "" || h.Fails != 0 || h.JobsDelta != -5 || h.DayClosed != 5 {
		t.Fatalf("after recovery: %+v", h)
	}
	// A 304 keeps the job count; a new UTC day resets the day counts.
	h.Record(true, time.Second, 0, true, 0, 0, time.Hour, now.Add(15*time.Hour))
	if h.Jobs != 35 || h.Day != "2026-12-05" || h.DayClosed != 0 {
		t.Fatalf("304 next day: %+v", h)
	}
}

// The tick reports what it sends to the embedder and what country and
// field gates would drop (cost guard); nothing is dropped.
func TestTickCountsGateDrops(t *testing.T) {
	tk, _, _, _ := setup(t)
	res, err := tk.Tick(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.Embedded != res.Published || res.Embedded == 0 || res.NonGB > res.Embedded || res.NonTech > res.Embedded {
		t.Fatalf("%+v", res)
	}
	if res.NonGB == 0 {
		t.Fatalf("fixtures hold non-UK jobs (Palantir, Synthesia US): %+v", res)
	}
}
