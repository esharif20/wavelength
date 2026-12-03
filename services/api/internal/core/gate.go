package core

import (
	"strings"

	"github.com/esharif20/wavelength/services/api/internal/store"
	"github.com/esharif20/wavelength/services/api/internal/verdict"
)

// GateTau, Gate, NewGate and StrongTechTitle live in verdict, the one
// place that decides whether a job is shown (JR-59).
const GateTau = verdict.GateTau

type Gate = verdict.Gate

func NewGate(mean []float64, spokes []store.Spoke, w map[string]float64) *Gate {
	return verdict.NewGate(mean, spokes, w)
}

func StrongTechTitle(title string) bool { return verdict.StrongTechTitle(title) }

// MatchedSpoke is the own spoke with the largest positive contribution
// w·(e·d) to a job's score, for Why ("matches your interest: X"), or "".
// ids and ed are a Set's IDs and the job's EventDots.ED.
func MatchedSpoke(ids []string, ed []float64, w map[string]float64) string {
	best, at := 0.0, ""
	for i, id := range ids {
		if i >= len(ed) || !strings.HasPrefix(id, OwnPrefix) {
			continue
		}
		if c := w[id] * ed[i]; c > best {
			best, at = c, id
		}
	}
	return at
}
