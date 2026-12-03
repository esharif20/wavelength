package baselines_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/auth"
	"github.com/esharif20/wavelength/services/api/internal/baselines"
	"github.com/esharif20/wavelength/services/api/internal/httpapi"
	"github.com/esharif20/wavelength/services/api/internal/store"
	"github.com/esharif20/wavelength/services/api/internal/testutil"
)

type byUID map[string][]baselines.Sighting

func (b byUID) ListSightings(_ context.Context, uid string, since time.Time) ([]baselines.Sighting, error) {
	var out []baselines.Sighting
	for _, s := range b[uid] {
		if !s.BaselineAt.Before(since) {
			out = append(out, s)
		}
	}
	return out, nil
}

func TestRoute(t *testing.T) {
	e := testutil.New()
	signer := &auth.Signer{Key: []byte("0123456789abcdef0123456789abcdef")}
	srv := &httpapi.Server{Core: e.Core, Lab: e.Lab, Faults: e.Faults, Sandbox: signer, Limits: &auth.Limiter{Now: e.Clock.Now},
		Auth: &auth.Authenticator{Mode: "dev", Users: e.Store, Sandbox: signer, Now: e.Clock.Now}, Origins: []string{"*"}}
	_ = e.Store.PutUser(context.Background(), "alice", store.User{Allowlisted: true})
	_ = e.Store.PutUser(context.Background(), "eve", store.User{Allowlisted: false})
	now := e.Clock.Now()
	first, lead := now.Add(-10*time.Hour), int64(9*3600+38*60)
	src := byUID{
		"alice": {
			{EventID: "e1", Source: baselines.SourceLinkedIn, BaselineAt: now.Add(-time.Hour), OursFirst: &first, LeadS: &lead, Company: "Acme", CompanyID: "acme"},
			{EventID: "e2", Source: baselines.SourceLinkedIn, BaselineAt: now.Add(-2 * time.Hour), Company: "Nova", CompanyID: "nova"},
			{EventID: "old", Source: baselines.SourceLinkedIn, BaselineAt: now.Add(-40 * 24 * time.Hour), Company: "Old"},
		},
		"eve": {{EventID: "x", Source: baselines.SourceCapture, BaselineAt: now}},
	}
	srv.Extra = append(srv.Extra, (&baselines.Routes{Svc: &baselines.Service{Source: src, Now: e.Clock.Now}}).Register)
	h := srv.Handler()
	do := func(path, user string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", path, nil)
		if user != "" {
			r.Header.Set("X-Dev-User", user)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	if w := do("/baselines", ""); w.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous: %d", w.Code)
	}
	if w := do("/baselines", "eve"); w.Code != 403 {
		t.Fatalf("not allowlisted: %d", w.Code)
	}
	if w := do("/baselines?days=0", "alice"); w.Code != 400 {
		t.Fatalf("days=0: %d", w.Code)
	}
	var res baselines.Response
	w := do("/baselines", "alice")
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &res) != nil {
		t.Fatalf("alice: %d %s", w.Code, w.Body)
	}
	if res.LinkedIn.Seen != 2 || res.LinkedIn.HadFirst != 1 || res.LinkedIn.Missed != 1 || res.LinkedIn.LeadMedianS != lead {
		t.Fatalf("linkedin %+v", res.LinkedIn)
	}
	if len(res.MissedCompanies) != 1 || res.MissedCompanies[0].CompanyID != "nova" {
		t.Fatalf("missed %+v", res.MissedCompanies)
	}
	// Another user's sightings never appear.
	if res.Capture.Seen != 0 {
		t.Fatalf("leak: %+v", res.Capture)
	}
	w = do("/baselines?days=60", "alice")
	_ = json.Unmarshal(w.Body.Bytes(), &res)
	if res.LinkedIn.Seen != 3 {
		t.Fatalf("days=60 seen %d", res.LinkedIn.Seen)
	}
}
