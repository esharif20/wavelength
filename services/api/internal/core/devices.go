package core

import (
	"context"
	"errors"
	"strings"

	"github.com/esharif20/wavelength/services/api/internal/store"
)

// maxTokenLen bounds an FCM registration token (they are ~160-200 chars).
const maxTokenLen = 4096

func checkToken(token string) error {
	if token == "" || len(token) > maxTokenLen || strings.ContainsAny(token, " \t\r\n/") {
		return errf("invalid", "fcm_token must be a registration token")
	}
	return nil
}

// RegisterDevice stores an FCM token for push notifications (JR-32). It
// needs a profile, whose DELETE removes the devices again.
func (s *Service) RegisterDevice(ctx context.Context, uid, token string) error {
	if err := checkToken(token); err != nil {
		return err
	}
	defer s.lockUser(uid)()
	p, err := s.Store.GetProfile(ctx, uid)
	if errors.Is(err, store.ErrNotFound) || err == nil && p.Status == store.ProfileDeleting {
		return errf("not_found", "no profile")
	}
	if err != nil {
		return err
	}
	return s.Store.PutDevice(ctx, uid, token, s.now().UTC())
}

// DropDevice removes a token; removing one that is not there is fine.
func (s *Service) DropDevice(ctx context.Context, uid, token string) error {
	if err := checkToken(token); err != nil {
		return err
	}
	defer s.lockUser(uid)()
	return s.Store.DeleteDevice(ctx, uid, token)
}
