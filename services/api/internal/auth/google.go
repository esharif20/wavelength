package auth

import (
	"context"
	"errors"
	"net/http"
	"strings"

	fbauth "firebase.google.com/go/v4/auth"
	"google.golang.org/api/idtoken"
)

// Firebase verifies Firebase ID tokens with the admin SDK. It honours
// FIREBASE_AUTH_EMULATOR_HOST for local runs.
type Firebase struct{ Client *fbauth.Client }

func (f Firebase) Verify(ctx context.Context, tok string) (string, string, error) {
	t, err := f.Client.VerifyIDToken(ctx, tok)
	if err != nil {
		return "", "", err
	}
	email, _ := t.Claims["email"].(string)
	return t.UID, email, nil
}

// PushVerifier checks the OIDC token Pub/Sub attaches to push requests, so
// only our push subscription can write deliveries. An empty Audience turns
// the check off (local emulator, which sends no token).
type PushVerifier struct {
	Audience       string
	ServiceAccount string // expected email claim; empty accepts any Google-signed token for the audience
}

func (p PushVerifier) Check(r *http.Request) error {
	if p.Audience == "" {
		return nil
	}
	tok, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok {
		return ErrUnauthenticated
	}
	pl, err := idtoken.Validate(r.Context(), tok, p.Audience)
	if err != nil {
		return ErrUnauthenticated
	}
	if p.ServiceAccount != "" {
		if email, _ := pl.Claims["email"].(string); email != p.ServiceAccount {
			return errors.New("push token from unexpected service account")
		}
	}
	return nil
}
