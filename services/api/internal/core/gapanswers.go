package core

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/esharif20/wavelength/services/api/internal/store"
)

// Cover v5 gap questions: "Have you done <requirement>? Where?" The answers are the owner's own words, kept in
// profile_evidence/{uid}, and become evidence for this and later letters like CV bullets. Never logged.
const (
	maxEvidenceText        = 280
	maxEvidenceRequirement = 200
	maxEvidenceSection     = 120
	maxEvidenceAnswers     = 50
)

var evidenceID = regexp.MustCompile(`^[a-f0-9]{16}$`)

// EvidenceItem is one stored answer with its id, as the web lists it.
type EvidenceItem struct {
	ID string `json:"id"`
	store.EvidenceAnswer
}

// EvidenceInput is a PUT /profile/evidence body: a new answer, or (with ID) a changed one.
type EvidenceInput struct {
	ID          string `json:"id"`
	Text        string `json:"text"`
	Requirement string `json:"requirement"`
	Section     string `json:"section"`
}

func (s *Service) evidenceStore() (store.EvidenceStore, error) {
	if s.Evidence != nil {
		return s.Evidence, nil
	}
	e, ok := s.Store.(store.EvidenceStore)
	if !ok {
		return nil, errf("model_unavailable", "answers are not configured")
	}
	return e, nil
}

// GapAnswers lists the owner's answers, oldest first.
func (s *Service) GapAnswers(ctx context.Context, uid string) ([]EvidenceItem, error) {
	e, err := s.evidenceStore()
	if err != nil {
		return nil, err
	}
	m, err := e.GetEvidence(ctx, uid)
	if err != nil {
		return nil, err
	}
	out := make([]EvidenceItem, 0, len(m))
	for id, a := range m {
		out = append(out, EvidenceItem{ID: id, EvidenceAnswer: a})
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.Before(out[j].CreatedAt)
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

// PutGapAnswer stores one answer. The section, if given, must be one of the CV's sections.
func (s *Service) PutGapAnswer(ctx context.Context, uid string, in EvidenceInput) (EvidenceItem, error) {
	in.Text, in.Requirement, in.Section = strings.TrimSpace(in.Text), strings.TrimSpace(in.Requirement), strings.TrimSpace(in.Section)
	switch {
	case in.Text == "" || utf8.RuneCountInString(in.Text) > maxEvidenceText:
		return EvidenceItem{}, errf("invalid", "an answer is 1 to %d characters", maxEvidenceText)
	case in.Requirement == "" || len(in.Requirement) > maxEvidenceRequirement:
		return EvidenceItem{}, errf("invalid", "the requirement is 1 to %d bytes", maxEvidenceRequirement)
	case len(in.Section) > maxEvidenceSection:
		return EvidenceItem{}, errf("invalid", "the section is at most %d bytes", maxEvidenceSection)
	case in.ID != "" && !evidenceID.MatchString(in.ID):
		return EvidenceItem{}, errf("invalid", "bad answer id")
	}
	e, err := s.evidenceStore()
	if err != nil {
		return EvidenceItem{}, err
	}
	// Under the user lock, so a DELETE /profile cascade cannot run between the check and the write.
	defer s.lockUser(uid)()
	p, err := s.Store.GetProfile(ctx, uid)
	if errors.Is(err, store.ErrNotFound) || (err == nil && p.Status == store.ProfileDeleting) {
		return EvidenceItem{}, s.profileNotFound(uid)
	} else if err != nil {
		return EvidenceItem{}, err
	}
	if in.Section != "" {
		known := false
		for _, b := range p.Bullets {
			known = known || b.Section == in.Section
		}
		if !known {
			return EvidenceItem{}, errf("invalid", "the section is not one of your CV's")
		}
	}
	have, err := e.GetEvidence(ctx, uid)
	if err != nil {
		return EvidenceItem{}, err
	}
	a := store.EvidenceAnswer{Text: in.Text, Requirement: in.Requirement, Section: in.Section, CreatedAt: s.now().UTC()}
	if in.ID != "" {
		old, ok := have[in.ID]
		if !ok {
			return EvidenceItem{}, errf("not_found", "no answer %s", in.ID)
		}
		a.CreatedAt = old.CreatedAt
	} else {
		if len(have) >= maxEvidenceAnswers {
			return EvidenceItem{}, errf("invalid", "at most %d answers; delete one in Profile first", maxEvidenceAnswers)
		}
		b := make([]byte, 8)
		if _, err := rand.Read(b); err != nil {
			return EvidenceItem{}, err
		}
		in.ID = hex.EncodeToString(b)
	}
	if err := e.PutEvidence(ctx, uid, in.ID, a); err != nil {
		return EvidenceItem{}, err
	}
	return EvidenceItem{ID: in.ID, EvidenceAnswer: a}, nil
}

// DeleteGapAnswer removes one answer, or all of them when id is "".
func (s *Service) DeleteGapAnswer(ctx context.Context, uid, id string) error {
	if id != "" && !evidenceID.MatchString(id) {
		return errf("invalid", "bad answer id")
	}
	e, err := s.evidenceStore()
	if err != nil {
		return err
	}
	return e.DeleteEvidence(ctx, uid, id)
}
