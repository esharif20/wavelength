package core

import (
	"slices"
	"strings"

	"github.com/esharif20/wavelength/libs/go/jobclass"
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
// ids and ed are a Set's IDs and the job's EventDots.ED. A spoke whose
// fields (SpokeFields) leave out the job's field is never the label: the
// similarity alone put ROBOTICS on a QA analyst (ingest-quality.md). An
// undecided field, or a spoke with no fields known, is not checked.
func MatchedSpoke(ids []string, ed []float64, w map[string]float64, fields map[string][]string, field string) string {
	best, at := 0.0, ""
	for i, id := range ids {
		if i >= len(ed) || !strings.HasPrefix(id, OwnPrefix) {
			continue
		}
		if fs := fields[id]; field != "" && len(fs) > 0 && !slices.Contains(fs, field) {
			continue
		}
		if c := w[id] * ed[i]; c > best {
			best, at = c, id
		}
	}
	return at
}

// SpokeFields is, per own spoke, the job fields its phrase cannot be told
// apart from (jobclass.FieldsNear): "robotics" names other engineering
// and ml, "fintech" nearly every field.
func SpokeFields(spokes []store.Spoke) map[string][]string {
	out := make(map[string][]string, len(spokes))
	for _, sp := range spokes {
		v := sp.Phrase
		if len(v) == 0 {
			v = sp.Dir
		}
		out[sp.ID] = jobclass.FieldsNear(v)
	}
	return out
}
