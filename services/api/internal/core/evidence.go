package core

import (
	"slices"
	"sort"

	"github.com/esharif20/wavelength/services/api/internal/vec"
)

// Ranking by evidence (JR-67): measured on the owner's archive on
// 2026-12-03, the profile vector (the mean of all CV bullets) leans to
// "generic professional", so its top 20 was client services and
// consultancy roles; scoring a job by its few best-matching bullets
// instead put software, data and compiler roles there. As a first, cheap
// step only the order of the top ReorderTop changes: scores, the bar and
// the matchers stay as they are until a week of keeps and skips says
// whether to change the score itself.
const (
	EvidenceTop = 3
	ReorderTop  = 100
)

// EvidenceBullet is one CV bullet that matched a job, for Why ("your
// strongest evidence"): the bullet's id, never its text.
type EvidenceBullet struct {
	BulletID string  `json:"bullet_id"`
	Score    float64 `json:"score"`
}

// Evidence is the mean similarity of job to its EvidenceTop best bullets
// and those bullets, best first. ids name the bullets (same order as
// bullets). With no bullets it is 0 and nil.
func Evidence(job []float64, bullets [][]float64, ids []string) (float64, []EvidenceBullet) {
	if len(bullets) == 0 || len(bullets) != len(ids) || len(job) == 0 {
		return 0, nil
	}
	all := make([]EvidenceBullet, 0, len(bullets))
	for i, b := range bullets {
		if len(b) == len(job) {
			all = append(all, EvidenceBullet{BulletID: ids[i], Score: vec.Dot(job, b)})
		}
	}
	sort.SliceStable(all, func(i, k int) bool { return all[i].Score > all[k].Score })
	n := min(EvidenceTop, len(all))
	if n == 0 {
		return 0, nil
	}
	sum := 0.0
	for _, b := range all[:n] {
		sum += b.Score
	}
	out := all[:n]
	for i := range out {
		out[i].Score = round4(out[i].Score)
	}
	return sum / float64(n), out
}

func round4(x float64) float64 { return float64(int64(x*1e4+0.5)) / 1e4 }

// ReorderByEvidence reorders, in place, the first ReorderTop of the
// positions in items that eligible accepts, by ev (best first, ties keep
// their order); every other position is left alone. items are in score
// order already.
func ReorderByEvidence[T any](items []T, eligible func(T) bool, ev func(T) float64) {
	var at []int
	for i, it := range items {
		if eligible(it) {
			at = append(at, i)
			if len(at) == ReorderTop {
				break
			}
		}
	}
	picked := make([]T, len(at))
	for k, i := range at {
		picked[k] = items[i]
	}
	slices.SortStableFunc(picked, func(a, b T) int {
		ea, eb := ev(a), ev(b)
		switch {
		case ea > eb:
			return -1
		case ea < eb:
			return 1
		}
		return 0
	})
	for k, i := range at {
		items[i] = picked[k]
	}
}
