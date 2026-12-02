package route

import (
	"sort"
	"time"

	"github.com/esharif20/wavelength/services/router/internal/snapshot"
)

// The semantic Lab modes scan partitions in-process at the router. The
// matchers hold hash shards, not semantic partitions, and the question
// these modes answer is how much recall a partition choice loses for the
// fan-out it saves (pruning-check.md), not RPC latency. Each partition
// scanned is recorded as one call with worker "local", so msgs_per_event
// counts partitions queried and stays comparable to k/P.

const localWorker = "local"

func scanPartitions(p *snapshot.Partitions, v []float32, attrs map[string]string, chosen []int) result {
	var found []snapshot.Match
	calls := make([]Call, 0, len(chosen))
	ids := make([]int32, 0, len(chosen))
	for _, i := range chosen {
		start := time.Now()
		found = snapshot.ScanRows(v, attrs, p.Rows[i], found)
		calls = append(calls, Call{Worker: localWorker, Shards: []int32{int32(i)}, Status: StatusOK,
			Role: RolePartition, LatencyUs: time.Since(start).Microseconds()})
		ids = append(ids, int32(i))
	}
	return result{matches: toMatches(found), route: Route{Shards: ids, Calls: calls}, matchedAt: time.Now()}
}

// nearestK scans the k partitions whose centroids are closest to the
// event. Lossy by design.
func nearestK(p *snapshot.Partitions, v []float32, attrs map[string]string, k int) result {
	order := make([]int, p.P)
	sims := make([]float32, p.P)
	for i := range p.P {
		order[i] = i
		sims[i] = snapshot.Dot(v, p.Centroids[i])
	}
	sort.SliceStable(order, func(a, b int) bool { return sims[order[a]] > sims[order[b]] })
	return scanPartitions(p, v, attrs, order[:min(k, p.P)])
}

// bounded scans every partition the lossless angular bound cannot rule out.
func bounded(p *snapshot.Partitions, v []float32, attrs map[string]string) result {
	var keep []int
	for i := range p.P {
		if !p.CanSkip(i, v) {
			keep = append(keep, i)
		}
	}
	return scanPartitions(p, v, attrs, keep)
}
