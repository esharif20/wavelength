package core

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"

	"github.com/esharif20/wavelength/services/api/internal/store"
)

// The email-ingest token (JR-34) is the only credential the owner's Gmail
// Apps Script holds, so it is minted, rotated and stored like the calendar
// token: long, random, and only its sha256 is kept on the profile.

// NewEmailIngestToken makes a fresh token for the owner's Gmail script,
// replacing any earlier one (which stops working).
func (s *Service) NewEmailIngestToken(ctx context.Context, uid string) (string, error) {
	defer s.lockUser(uid)()
	p, err := s.Store.GetProfile(ctx, uid)
	if errors.Is(err, store.ErrNotFound) || (err == nil && p.Status == store.ProfileDeleting) {
		return "", s.profileNotFound(uid)
	}
	if err != nil {
		return "", err
	}
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	token := base64.RawURLEncoding.EncodeToString(b)
	p.EmailIngestTokenHash = calendarHash(token)
	return token, s.Store.PutProfile(ctx, p)
}

// DropEmailIngestToken turns LinkedIn alert ingest off.
func (s *Service) DropEmailIngestToken(ctx context.Context, uid string) error {
	defer s.lockUser(uid)()
	p, err := s.Store.GetProfile(ctx, uid)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if p.EmailIngestTokenHash == "" {
		return nil
	}
	p.EmailIngestTokenHash = ""
	return s.Store.PutProfile(ctx, p)
}

// EmailIngestOwner is the uid behind an email-ingest token. An unknown token,
// or a profile being deleted, is unauthenticated.
func (s *Service) EmailIngestOwner(ctx context.Context, token string) (string, error) {
	if len(token) < 40 || len(token) > 200 {
		return "", errf("unauthenticated", "bad email-ingest token")
	}
	p, err := s.Store.ProfileByEmailIngestToken(ctx, calendarHash(token))
	if errors.Is(err, store.ErrNotFound) || (err == nil && p.Status == store.ProfileDeleting) {
		return "", errf("unauthenticated", "bad email-ingest token")
	}
	if err != nil {
		return "", err
	}
	return p.UID, nil
}
