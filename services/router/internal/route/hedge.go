package route

import (
	"slices"
	"sync"
	"time"
)

// hedgeDelay is the p95 of recent successful primary call latencies, so
// about 5% of calls get hedged (Dean and Barroso, "The Tail at Scale").
// Until it has minSamples it uses the configured start value.
type hedgeDelay struct {
	mu      sync.Mutex
	start   time.Duration
	ceiling time.Duration
	ring    []time.Duration
	next    int
	full    bool
}

const (
	hedgeWindow     = 256
	hedgeMinSamples = 20
)

func newHedgeDelay(start, ceiling time.Duration) *hedgeDelay {
	return &hedgeDelay{start: start, ceiling: ceiling, ring: make([]time.Duration, hedgeWindow)}
}

func (h *hedgeDelay) observe(d time.Duration) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.ring[h.next] = d
	h.next = (h.next + 1) % hedgeWindow
	h.full = h.full || h.next == 0
}

func (h *hedgeDelay) delay() time.Duration {
	h.mu.Lock()
	n := h.next
	if h.full {
		n = hedgeWindow
	}
	if n < hedgeMinSamples {
		h.mu.Unlock()
		return h.start
	}
	xs := slices.Clone(h.ring[:n])
	h.mu.Unlock()
	slices.Sort(xs)
	d := xs[(n*95-1)/100]
	// A hedge at or past the deadline can never win.
	return min(max(d, time.Millisecond), h.ceiling)
}
