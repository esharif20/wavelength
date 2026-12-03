package core

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"log/slog"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/calendar"
	"github.com/esharif20/wavelength/services/api/internal/store"
)

// A calendar URL is the only credential a calendar app can send, so its
// token is long and random, and only its hash is stored.
func calendarHash(token string) string {
	h := sha256.Sum256([]byte(token))
	return hex.EncodeToString(h[:])
}

// NewCalendarToken makes a fresh feed token for the owner, replacing any
// earlier one (whose URL stops working).
func (s *Service) NewCalendarToken(ctx context.Context, uid string) (string, error) {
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
	p.CalendarTokenHash = calendarHash(token)
	return token, s.Store.PutProfile(ctx, p)
}

// DropCalendarToken turns the feed off.
func (s *Service) DropCalendarToken(ctx context.Context, uid string) error {
	defer s.lockUser(uid)()
	p, err := s.Store.GetProfile(ctx, uid)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if p.CalendarTokenHash == "" {
		return nil
	}
	p.CalendarTokenHash = ""
	return s.Store.PutProfile(ctx, p)
}

// CalendarFeed is the iCalendar file behind a feed token. An unknown token,
// or a profile being deleted, is not_found.
func (s *Service) CalendarFeed(ctx context.Context, token string) ([]byte, error) {
	if len(token) < 40 {
		return nil, errf("not_found", "no such calendar")
	}
	p, err := s.Store.ProfileByCalendarToken(ctx, calendarHash(token))
	if errors.Is(err, store.ErrNotFound) || (err == nil && p.Status == store.ProfileDeleting) {
		return nil, errf("not_found", "no such calendar")
	}
	if err != nil {
		return nil, err
	}
	apps, err := s.Store.ListApplications(ctx, p.UID)
	if err != nil {
		return nil, err
	}
	s.noteCalendarFetch(ctx, p.UID)
	return calendar.ICS(apps, s.now()), nil
}

// CalendarFetchEvery is how often a feed read is recorded: calendar apps
// poll often, and the owner only needs to see the feed is alive.
const CalendarFetchEvery = time.Hour

// noteCalendarFetch records when a calendar app last read the feed (GET
// /profile calendar_last_fetched_at), at most once per CalendarFetchEvery.
// A failure is logged; the feed is still served.
func (s *Service) noteCalendarFetch(ctx context.Context, uid string) {
	defer s.lockUser(uid)()
	p, err := s.Store.GetProfile(ctx, uid)
	if err != nil {
		return
	}
	now := s.now().UTC()
	if p.CalendarFetchedAt != nil && now.Sub(*p.CalendarFetchedAt) < CalendarFetchEvery {
		return
	}
	p.CalendarFetchedAt = &now
	if err := s.Store.PutProfile(ctx, p); err != nil {
		slog.WarnContext(ctx, "calendar: note fetch", "err", err)
	}
}
