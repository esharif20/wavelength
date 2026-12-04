package search

import (
	"container/list"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"math"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/store"
)

// lru is a small fixed-size least-recently-used map, safe for concurrent
// use. The api is one instance (the index writer), so an in-process cache
// is the whole cache; Memorystore would break the GBP 5 a month ceiling.
type lru[V any] struct {
	mu    sync.Mutex
	max   int
	ttl   time.Duration // 0: no expiry
	order *list.List
	items map[string]*list.Element
}

type lruItem[V any] struct {
	key string
	at  time.Time
	v   V
}

func newLRU[V any](max int, ttl time.Duration) *lru[V] {
	return &lru[V]{max: max, ttl: ttl, order: list.New(), items: map[string]*list.Element{}}
}

func (c *lru[V]) get(key string, now time.Time) (V, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	var zero V
	el, ok := c.items[key]
	if !ok {
		return zero, false
	}
	it := el.Value.(*lruItem[V])
	if c.ttl > 0 && now.Sub(it.at) > c.ttl {
		c.order.Remove(el)
		delete(c.items, key)
		return zero, false
	}
	c.order.MoveToFront(el)
	return it.v, true
}

func (c *lru[V]) put(key string, v V, now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.items[key]; ok {
		el.Value = &lruItem[V]{key, now, v}
		c.order.MoveToFront(el)
		return
	}
	c.items[key] = c.order.PushFront(&lruItem[V]{key, now, v})
	for c.order.Len() > c.max {
		old := c.order.Back()
		c.order.Remove(old)
		delete(c.items, old.Value.(*lruItem[V]).key)
	}
}

// Cache sizes. A results entry is a few hundred KB at most (one Result
// per open job in the window), so 64 stays well inside the api's memory.
const (
	resultsCacheSize = 64
	embedCacheSize   = 512
	// resultsTTL bounds an entry even when nothing moves, because the
	// posted-date windows are relative to now.
	resultsTTL = 10 * time.Minute
)

// normText is the query text as both caches key it.
func normText(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }

// roundWeights rounds each weight to the nearest 0.05: a drag that moves a
// dial less than that reuses the cached answer (the client re-ranks
// exactly from the dots anyway).
func roundWeights(w map[string]float64) map[string]float64 {
	out := make(map[string]float64, len(w))
	for k, x := range w {
		out[k] = math.Round(x*20) / 20
	}
	return out
}

// factsKey keys a cached answer to the owner's eligibility facts, which
// change the bands, as a hash so the facts never sit in a key.
func factsKey(f *store.Facts) string {
	if f == nil {
		return ""
	}
	b, _ := json.Marshal(f)
	h := fnv.New64a()
	h.Write(b)
	return fmt.Sprintf("|f:%x", h.Sum64())
}

// resultsKey identifies one search answer: who asked, the profile and
// archive versions it was computed against, and every input.
func resultsKey(uid string, subVersion int, archiveVersion uint64, q Query) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s|%d|%d|%s|%d|%t|%s|", uid, subVersion, archiveVersion, normText(q.Text), q.Days, q.All, q.Sort)
	if q.IncludeEstimates {
		b.WriteString("est|")
	}
	if q.RoleTypes == nil {
		b.WriteString("rt:profile|")
	} else {
		rt := slices.Clone(*q.RoleTypes)
		slices.Sort(rt)
		fmt.Fprintf(&b, "rt:%s|", strings.Join(rt, ","))
	}
	for _, l := range [][]string{q.Drop, q.Confirm} {
		ks := slices.Clone(l)
		slices.Sort(ks)
		fmt.Fprintf(&b, "%s|", strings.Join(ks, ","))
	}
	ids := make([]string, 0, len(q.Weights))
	for k := range q.Weights {
		ids = append(ids, k)
	}
	slices.Sort(ids)
	for _, k := range ids {
		if x := q.Weights[k]; x != 0 {
			fmt.Fprintf(&b, "%s=%.2f,", k, x)
		}
	}
	return b.String()
}
