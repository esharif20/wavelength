package spokes

import (
	"context"
	"slices"
	"strings"

	"github.com/esharif20/wavelength/services/api/internal/aim"
	"github.com/esharif20/wavelength/services/api/internal/core"
)

// LowCount is the preview count under which a phrase with a hand-listed
// expansion (aim.Expansion) is offered the wider text.
const LowCount = 5

// Proposal is the POST /profile/aim/propose answer: what a sentence would
// add. It writes nothing; the owner confirms each chip (POST
// /profile/spokes with label, text and then the weight) and each role type.
type Proposal struct {
	Chips     []ProposedChip     `json:"chips"`
	RoleTypes []ProposedRoleType `json:"role_types"`
	Notes     []string           `json:"notes"`
}

// ProposedChip is one phrase: Label as typed, Text embedded, its tier and
// the weight that tier sets (the Steer dial's own number), and the preview
// at that weight. Exists marks a phrase already added; Blocked says why it
// cannot be added now (the cap).
type ProposedChip struct {
	Label     string     `json:"label"`
	Text      string     `json:"text"`
	Tier      string     `json:"tier"`
	Weight    float64    `json:"weight"`
	Preview   Preview    `json:"preview"`
	Expansion *Expansion `json:"expansion,omitempty"`
	Exists    bool       `json:"exists,omitempty"`
	Blocked   string     `json:"blocked,omitempty"`
}

// Expansion is a wider embedded text for a phrase that matches few jobs;
// the label stays.
type Expansion struct {
	Label   string  `json:"label"`
	Text    string  `json:"text"`
	Preview Preview `json:"preview"`
}

// ProposedRoleType is a role type a level word asked for; On says whether
// it is already allowed. The owner toggles each one; none is set here.
type ProposedRoleType struct {
	Type string `json:"type"`
	On   bool   `json:"on"`
}

// MaxSentence bounds the sentence read.
const MaxSentence = 500

// Propose reads text (aim.Parse) and previews each phrase against the
// owner's inbox gate and bar, embedding every text in one call and
// scanning the archive once.
func (s *Service) Propose(ctx context.Context, uid, text string) (Proposal, error) {
	out := Proposal{Chips: []ProposedChip{}, RoleTypes: []ProposedRoleType{}, Notes: []string{}}
	if len([]rune(text)) > MaxSentence {
		return out, &core.Error{Code: "invalid", Message: "at most 500 characters"}
	}
	p := aim.Parse(text)
	v, err := s.Profiles.Load(ctx, uid)
	if err != nil {
		return out, err
	}
	var allowed []string
	if v.Sub.Rules != nil {
		allowed = v.Sub.Rules.RoleTypes
	}
	for _, t := range p.RoleTypes {
		out.RoleTypes = append(out.RoleTypes, ProposedRoleType{Type: t, On: slices.Contains(allowed, t)})
	}
	out.Notes = append(out.Notes, p.Notes...)
	if len(p.Chips) == 0 {
		return out, nil
	}
	texts := make([]string, len(p.Chips))
	for i, c := range p.Chips {
		texts[i] = c.Text
	}
	vs, err := s.embed(ctx, texts)
	if err != nil {
		return out, err
	}
	sc, err := s.scan(ctx)
	if err != nil {
		return out, err
	}
	have := map[string]bool{}
	for _, sp := range v.Sub.Spokes {
		have[strings.ToLower(sp.Label)] = true
	}
	room := core.MaxSpokes - len(v.Sub.Spokes)
	var widen []int
	for i, c := range p.Chips {
		w := c.Tier.Weight()
		pc := ProposedChip{Label: c.Label, Text: c.Text, Tier: c.Tier.String(), Weight: w, Preview: sc.preview(v, vs[i], w),
			Exists: have[strings.ToLower(c.Label)]}
		pc.Preview.Label = c.Label
		if !pc.Exists {
			if room <= 0 {
				pc.Blocked = "Remove one to add this"
			}
			room--
		}
		if !pc.Exists && pc.Preview.Count < LowCount {
			if x, ok := aim.Expansion(c.Label); ok && x != c.Text {
				pc.Expansion = &Expansion{Label: c.Label, Text: x}
				widen = append(widen, len(out.Chips))
			}
		}
		out.Chips = append(out.Chips, pc)
	}
	if len(widen) > 0 {
		texts = texts[:0]
		for _, i := range widen {
			texts = append(texts, out.Chips[i].Expansion.Text)
		}
		xs, err := s.embed(ctx, texts)
		if err != nil {
			return out, err
		}
		for n, i := range widen {
			c := &out.Chips[i]
			c.Expansion.Preview = sc.preview(v, xs[n], c.Weight)
			c.Expansion.Preview.Label = c.Label
		}
	}
	return out, nil
}
