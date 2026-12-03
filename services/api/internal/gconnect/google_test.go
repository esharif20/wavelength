package gconnect_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"golang.org/x/oauth2"

	"github.com/esharif20/wavelength/services/api/internal/gconnect"
)

func TestGoogleExchangeReadsTheGrantAndRevokeClassifies(t *testing.T) {
	var revoked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		switch r.URL.Path {
		case "/token":
			if r.Form.Get("redirect_uri") != "postmessage" || r.Form.Get("code") != code {
				w.WriteHeader(400)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"access_token":"ya29.x","refresh_token":"` + refresh + `","id_token":"id-token","scope":"openid ` + gconnect.ScopeCalendar + `","expires_in":3599,"token_type":"Bearer"}`))
		case "/revoke":
			revoked = append(revoked, r.Form.Get("token"))
			if r.Form.Get("token") == "dead" {
				w.WriteHeader(400)
				return
			}
			if r.Form.Get("token") == "flaky" {
				w.WriteHeader(503)
			}
		}
	}))
	defer srv.Close()
	g := gconnect.NewGoogle(client, "synthetic-secret")
	g.Config.Endpoint = oauth2.Endpoint{TokenURL: srv.URL + "/token", AuthStyle: oauth2.AuthStyleInParams}
	g.RevokeURL = srv.URL + "/revoke"
	gr, err := g.Exchange(context.Background(), code)
	if err != nil {
		t.Fatal(err)
	}
	if gr.RefreshToken != refresh || gr.IDToken != "id-token" || strings.Join(gr.Scopes, " ") != "openid "+gconnect.ScopeCalendar {
		t.Fatalf("grant = %+v", gr)
	}
	if err := g.Revoke(context.Background(), refresh); err != nil {
		t.Fatal(err)
	}
	if err := g.Revoke(context.Background(), "dead"); !errors.Is(err, gconnect.ErrTokenInvalid) {
		t.Fatalf("400 = %v", err)
	}
	err = g.Revoke(context.Background(), "flaky")
	if err == nil || errors.Is(err, gconnect.ErrTokenInvalid) {
		t.Fatalf("503 = %v", err)
	}
	if len(revoked) != 3 || revoked[0] != refresh {
		t.Fatalf("revoked = %v", revoked)
	}
}
