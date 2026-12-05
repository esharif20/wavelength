// Package verdict decides whether a job is shown to a profile, and why
// not (JR-59). Push (deliveries), the inbox fill, search and Market all
// call Judge, so one job gets one answer wherever the owner meets it:
// hard rules, then the avoid list, then the interest gate, then the
// eligibility hide switches. Labels that never hide (eligibility band,
// skills to learn, pay stated) ride along on the same Verdict.
package verdict

import (
	"slices"
	"strings"

	"github.com/esharif20/wavelength/services/api/internal/store"
	"github.com/esharif20/wavelength/services/api/internal/vec"
)

// TauAvoid is the centred cosine at which a job counts as near an avoid
// phrase. Measured 2026-12-03 on 20,341 archived jobs (bge-small, both
// sides centred on the archive mean like GateTau): at 0.35 "recruitment
// agency" hides 35 jobs, all recruiting roles but one ad-agency role;
// "gambling and betting" 7, all casino or betting; "defence and
// weapons" 4, one a lifeguard ad; at 0.30 pub stocktakers and a criminal
// defence solicitor come in. Hiding is stricter than the gate's 0.25
// because a wrong hide is unseen.
const TauAvoid = 0.35

// Profile is what Judge needs from a profile, gathered by the caller.
type Profile struct {
	Rules   *store.Rules
	Mean    []float64 // archive mean, for centring; nil turns gate and avoid off
	Spokes  []store.Spoke
	Weights map[string]float64
	Avoid   []store.Spoke // phrases the owner does not want; Phrase vectors
	Learn   []string      // skills the owner wants to learn (skill-list names)
	Facts   *store.Facts
	Hide    HideKinds
}

// Judge is a Profile compiled once for many jobs.
type Judge struct {
	rules *store.Rules
	gate  *Gate
	mean  []float64
	avoid []avoidPhrase
	learn []string
	facts *store.Facts
	hide  HideKinds
}

type avoidPhrase struct {
	label string
	dir   []float64 // centred, unit
}

// New compiles p. A raised own spoke's phrase lets a job past the field
// rule (Gate), so an AI role at a consultancy can pass on its phrase.
func New(p Profile) *Judge {
	j := &Judge{rules: p.Rules, gate: NewGate(p.Mean, p.Spokes, p.Weights), mean: p.Mean,
		learn: p.Learn, facts: p.Facts, hide: p.Hide}
	if len(p.Mean) > 0 {
		for _, a := range p.Avoid {
			if len(a.Phrase) == len(p.Mean) {
				j.avoid = append(j.avoid, avoidPhrase{a.Label, centre(p.Mean, a.Phrase)})
			}
		}
	}
	return j
}

// WithGate is a Judge of rules and an already built gate only, for views
// that have no avoid list or facts to hand (activity, what-if).
func WithGate(rules *store.Rules, g *Gate) *Judge {
	return &Judge{rules: rules, gate: g}
}

// Job is what Judge reads of a job.
type Job struct {
	Title  string
	Attrs  map[string]string // router names: seniority, country, remote, sponsor, field, role_type
	Vector []float64
	Skills []string
	Stated []Stated
	// PayStated is set when the ad states pay (structured or in its text).
	PayStated bool
}

// Verdict is Judge's answer for one job (store.Verdict, kept on
// deliveries).
type Verdict = store.Verdict

// Judge decides one job. A nil Judge shows everything.
func (j *Judge) Judge(job Job) Verdict {
	v := Verdict{Show: true, PayStated: job.PayStated}
	if j == nil {
		v.Eligibility = Assess(job.Stated, nil, "")
		return v
	}
	attrs := RetagStated(job.Title, job.Attrs, job.Stated)
	v.Eligibility = Assess(job.Stated, j.facts, attrs["country"])
	for _, s := range job.Skills {
		if slices.ContainsFunc(j.learn, func(l string) bool { return strings.EqualFold(l, s) }) {
			v.Learn = append(v.Learn, s)
		}
	}
	hide := func(reason string) Verdict {
		v.Show, v.Reason = false, reason
		return v
	}
	// Radar v2: an own spoke boosts, it never gates. Raising one from 0
	// used to hide every job near none of the raised phrases, so adding a
	// dial removed jobs the curated dials matched. Now a job near a raised
	// phrase (or with a strong tech title) only gets past the field rule,
	// the last rule Removed checks, so raising a dial can only add jobs.
	if r := Removed(j.rules, attrs); r != "" && !(r == RuleField && j.gate != nil && j.gate.Pass(job.Title, job.Vector)) {
		return hide(r)
	}
	// The avoid list beats a tech title: "software engineer at a betting
	// firm" is still betting.
	if a := j.avoided(job.Vector); a != "" {
		v.Avoided = a
		return hide(RuleAvoid)
	}
	if j.hide.Hides(v.Eligibility) {
		return hide(RuleEligible)
	}
	return v
}

func (j *Judge) avoided(v []float64) string {
	if len(j.avoid) == 0 || len(v) != len(j.mean) {
		return ""
	}
	c, best, at := centre(j.mean, v), TauAvoid, ""
	for _, a := range j.avoid {
		if d := vec.Dot(c, a.dir); d >= best {
			best, at = d, a.label
		}
	}
	return at
}

func centre(mean, v []float64) []float64 {
	d := make([]float64, len(v))
	for i := range v {
		d[i] = v[i] - mean[i]
	}
	u, _ := vec.Normalize(d)
	return u
}
