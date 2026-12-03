package core

import (
	"strings"

	"github.com/esharif20/wavelength/libs/go/jobclass"
	"github.com/esharif20/wavelength/services/api/internal/store"
	"github.com/esharif20/wavelength/services/api/internal/vec"
)

// GateTau is the centred cosine a job must reach against one of the
// profile's own spoke phrases to pass the relevance gate (JR-58). Raw
// cosines between a phrase and a posting are compressed (every job scored
// 0.35 or more against every phrase, plant biologists 0.66 against
// "compiler engineer"), so both sides are centred on the archive mean
// first. Measured on the owner's archive on 2026-12-03: 0.25 keeps 9 to 23
// roles per phrase for a graduate/junior profile, and they are the right
// ones (Forward Deployed Engineer, Software Engineer (Compilers)).
const GateTau = 0.25

// Gate is the relevance gate of a profile with own spokes: a job is shown
// only if it is near one of the spoke phrases or has a strong tech title.
// It replaces the field rule for such profiles, so "AI engineering at a
// consultancy" can pass while "Client Services Associate" does not.
type Gate struct {
	mean    []float64
	phrases [][]float64 // centred, unit
}

// NewGate returns the gate for the spokes weighted above zero in w, or nil
// (no gate) when none of them carries its phrase vector or there is no
// archive mean. A spoke at zero or below never lets a job in: a negative
// weight says "less of this".
func NewGate(mean []float64, spokes []store.Spoke, w map[string]float64) *Gate {
	if len(mean) == 0 {
		return nil
	}
	g := &Gate{mean: mean}
	for _, sp := range spokes {
		if len(sp.Phrase) == len(mean) && w[sp.ID] > 0 {
			g.phrases = append(g.phrases, g.centre(sp.Phrase))
		}
	}
	if len(g.phrases) == 0 {
		return nil
	}
	return g
}

func (g *Gate) centre(v []float64) []float64 {
	d := make([]float64, len(v))
	for i := range v {
		d[i] = v[i] - g.mean[i]
	}
	u, _ := vec.Normalize(d)
	return u
}

// Pass reports whether a job with title and vector v passes. A nil gate
// passes everything; a job with no vector passes (nothing to judge by).
func (g *Gate) Pass(title string, v []float64) bool {
	if g == nil || len(v) != len(g.mean) || StrongTechTitle(title) {
		return true
	}
	c := g.centre(v)
	for _, p := range g.phrases {
		if vec.Dot(c, p) >= GateTau {
			return true
		}
	}
	return false
}

// Near is the best centred cosine of v against the gate's phrases.
func (g *Gate) Near(v []float64) float64 {
	if g == nil || len(v) != len(g.mean) {
		return 0
	}
	c, best := g.centre(v), -1.0
	for _, p := range g.phrases {
		best = max(best, vec.Dot(c, p))
	}
	return best
}

// StrongTechTitle reports a title that by itself names a tech field
// (jobclass: software, data, ml, security or infra).
func StrongTechTitle(title string) bool {
	switch jobclass.Field(title, "") {
	case jobclass.FieldSoftware, jobclass.FieldData, jobclass.FieldML, jobclass.FieldSecurity, jobclass.FieldInfra:
		return true
	}
	return false
}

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
