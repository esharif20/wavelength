package radar

import "time"

// Health is a source's record across polls, for the Sweep panel and the
// source breaker. It is stored inline in ingest_sources/{id}.
type Health struct {
	// LatencyMs is the last poll's fetch time.
	LatencyMs int `firestore:"latency_ms" json:"latency_ms"`
	// OKRate is an EWMA of poll success (alpha 0.2), 1 for a new source.
	OKRate float64 `firestore:"ok_rate" json:"ok_rate"`
	// LastGoodAt is the last poll that fetched and processed the listing.
	LastGoodAt time.Time `firestore:"last_good_at" json:"last_good_at"`
	// Jobs is the listing size at LastGoodAt; JobsDelta its change from the
	// good poll before.
	Jobs      int `firestore:"jobs" json:"jobs"`
	JobsDelta int `firestore:"jobs_delta" json:"jobs_delta"`
	// Fails counts failed polls in a row.
	Fails int `firestore:"fails" json:"fails"`
	// Breaker is "" (closed), "open" or "half_open"; Until is when an open
	// breaker lets one trial poll through.
	Breaker string    `firestore:"breaker" json:"breaker,omitempty"`
	Until   time.Time `firestore:"breaker_until" json:"breaker_until,omitempty"`
	// Day (UTC date) and the jobs opened and closed on it, for "new and
	// closed today".
	Day       string `firestore:"day" json:"day"`
	DayOpened int    `firestore:"day_opened" json:"day_opened"`
	DayClosed int    `firestore:"day_closed" json:"day_closed"`
}

// Source breaker: it opens after BreakerFails failed polls in a row and
// stays open for the source's interval times 2^(fails-BreakerFails), at
// most BreakerMaxCool; then one trial poll (half open) closes it on
// success or opens it again for longer. A broken board then costs one
// call per cool-off instead of one per tick.
const (
	BreakerFails   = 3
	BreakerMaxCool = 24 * time.Hour
	okAlpha        = 0.2
)

// Shut reports an open breaker still cooling at now: the source is not due.
func (h Health) Shut(now time.Time) bool {
	return h.Breaker == "open" && now.Before(h.Until)
}

// Record folds one poll into h. jobs is the listing size (ignored when
// notModified, which keeps the last count).
func (h *Health) Record(ok bool, latency time.Duration, jobs int, notModified bool, opened, closed int, every time.Duration, now time.Time) {
	if h.LastGoodAt.IsZero() && h.Fails == 0 && h.OKRate == 0 {
		h.OKRate = 1
	}
	h.LatencyMs = int(latency / time.Millisecond)
	v := 0.0
	if ok {
		v = 1
	}
	h.OKRate = okAlpha*v + (1-okAlpha)*h.OKRate
	day := now.UTC().Format("2006-01-02")
	if h.Day != day {
		h.Day, h.DayOpened, h.DayClosed = day, 0, 0
	}
	if ok {
		h.DayOpened += opened
		h.DayClosed += closed
		h.LastGoodAt = now
		if !notModified {
			h.JobsDelta, h.Jobs = jobs-h.Jobs, jobs
		}
		h.Fails, h.Breaker, h.Until = 0, "", time.Time{}
		return
	}
	h.Fails++
	if h.Fails < BreakerFails {
		return
	}
	cool := every << min(h.Fails-BreakerFails, 6)
	if cool <= 0 || cool > BreakerMaxCool {
		cool = BreakerMaxCool
	}
	h.Breaker, h.Until = "open", now.Add(cool)
}

// State is the breaker as the Sweep panel shows it: an open breaker whose
// cool-off has passed is half open (its next poll is the trial).
func (h Health) State(now time.Time) string {
	if h.Breaker == "open" && !now.Before(h.Until) {
		return "half_open"
	}
	return h.Breaker
}
