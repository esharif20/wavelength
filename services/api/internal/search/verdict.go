package search

import (
	"github.com/esharif20/wavelength/services/api/internal/store"
	"github.com/esharif20/wavelength/services/api/internal/verdict"
)

// JudgeFor compiles the one verdict (JR-59) for a loaded profile view:
// rules (the caller may override them, as search's role-type chips do),
// the archive mean for the gate and the avoid list, own spokes under
// weights w, and the profile's avoid list, skills to learn and facts.
func JudgeFor(v View, mean []float64, w map[string]float64, rules *store.Rules, hide verdict.HideKinds) *verdict.Judge {
	return verdict.New(verdict.Profile{Rules: rules, Mean: mean, Spokes: v.Sub.Spokes, Weights: w,
		Avoid: v.Profile.Avoid, Learn: v.Profile.Learn, Facts: v.Profile.Facts, Hide: hide})
}
