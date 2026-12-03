package gconnect_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/gconnect"
	"github.com/esharif20/wavelength/services/api/internal/googleid"
	"github.com/esharif20/wavelength/services/api/internal/mail"
	"github.com/esharif20/wavelength/services/api/internal/store"
)

// Synthetic credentials only. A refresh token is a standing credential: these tests hold the api to never logging it,
// never returning it, keeping it only sealed at rest, and revoking it on disconnect and on delete-my-data.
const (
	uid     = "owner-1"
	sub     = "1170000000000000001"
	code    = "4/0AX4XfWsynthetic-code"
	refresh = "1//synthetic-refresh-token-SECRET"
	client  = "123-web.apps.googleusercontent.com"
)

var now = time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)

// sealer is a stand-in for Cloud KMS: reversible, but the sealed bytes never contain the plaintext.
type sealer struct {
	mu   sync.Mutex
	aads []string
}

func (s *sealer) Seal(_ context.Context, plain, aad []byte) ([]byte, error) {
	s.mu.Lock()
	s.aads = append(s.aads, string(aad))
	s.mu.Unlock()
	out := make([]byte, len(plain))
	for i, b := range plain {
		out[len(plain)-1-i] = b ^ 0x5a
	}
	return append([]byte(string(aad)+"|"), out...), nil
}

func (s *sealer) Open(_ context.Context, ct, aad []byte) ([]byte, error) {
	p := []byte(string(aad) + "|")
	if !bytes.HasPrefix(ct, p) {
		return nil, errors.New("aad mismatch")
	}
	ct = ct[len(p):]
	out := make([]byte, len(ct))
	for i, b := range ct {
		out[len(ct)-1-i] = b ^ 0x5a
	}
	return out, nil
}

type oauth struct {
	grant     gconnect.Grant
	err       error
	revokeErr error
	revoked   []string
}

func (o *oauth) Exchange(_ context.Context, c string) (gconnect.Grant, error) {
	if c != code {
		return gconnect.Grant{}, fmt.Errorf("oauth2: bad code %q", c)
	}
	return o.grant, o.err
}
func (o *oauth) Revoke(_ context.Context, token string) error {
	o.revoked = append(o.revoked, token)
	return o.revokeErr
}

type ids struct{ aud string }

func (v ids) Verify(_ context.Context, raw string) (googleid.Claims, error) {
	if raw != "id-token" {
		return googleid.Claims{}, googleid.ErrSignature
	}
	return googleid.Claims{Subject: sub, Email: "owner@example.com", Audience: v.aud}, nil
}

type cal struct {
	err      error
	calendar int
	upserts  []mail.CalEvent
	tokens   []string
}

func (c *cal) EnsureCalendar(_ context.Context, token, id string) (string, error) {
	c.tokens = append(c.tokens, token)
	if c.err != nil {
		return "", c.err
	}
	if id != "" {
		return id, nil
	}
	c.calendar++
	return fmt.Sprintf("wl-cal-%d@group.calendar.google.com", c.calendar), nil
}
func (c *cal) Upsert(_ context.Context, token, _ string, e mail.CalEvent) (string, error) {
	c.tokens = append(c.tokens, token)
	if c.err != nil {
		return "", c.err
	}
	c.upserts = append(c.upserts, e)
	return "ev-" + e.Kind, nil
}
func (c *cal) Delete(_ context.Context, token, _, _ string) error {
	c.tokens = append(c.tokens, token)
	return c.err
}

type drive struct{ mime string }

func (d drive) File(_ context.Context, token, id string) (string, string, error) {
	if token != refresh {
		return "", "", errors.New("bad token")
	}
	if id != "1TmplDocAbCdEfGh_-9" {
		return "", "", gconnect.ErrNotFound
	}
	return "CV template", d.mime, nil
}

type apps struct {
	list []store.Application
	acks []string
}

func (a *apps) MailApplications(context.Context, string) ([]store.Application, error) {
	return a.list, nil
}
func (a *apps) AckCalendar(_ context.Context, u, acct, app, kind string, e store.CalendarEntry) error {
	a.acks = append(a.acks, strings.Join([]string{u, acct, app, kind, e.EventID}, "|"))
	for i := range a.list {
		if a.list[i].ID == app {
			if a.list[i].Calendar == nil {
				a.list[i].Calendar = map[string]store.CalendarEntry{}
			}
			e.WrittenBy = acct
			a.list[i].Calendar[kind] = e
		}
	}
	return nil
}

type rig struct {
	svc   *gconnect.Service
	store *gconnect.MemStore
	seal  *sealer
	oauth *oauth
	cal   *cal
	apps  *apps
	logs  *bytes.Buffer
}

func newRig(t *testing.T) *rig {
	t.Helper()
	logs := &bytes.Buffer{}
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(old) })
	start := now.Add(48 * time.Hour)
	r := &rig{store: &gconnect.MemStore{}, seal: &sealer{}, cal: &cal{}, logs: logs,
		oauth: &oauth{grant: gconnect.Grant{RefreshToken: refresh, IDToken: "id-token", Scopes: []string{"openid", "email", gconnect.ScopeCalendar, gconnect.ScopeDriveFile}}},
		apps:  &apps{list: []store.Application{{ID: uid + "__e1", Event: store.DeliveryEvent{Company: "Acme"}, Mail: &store.MailNote{EventStart: &start, Sentence: "Interview on Friday"}}}}}
	r.svc = &gconnect.Service{ClientID: client, Store: r.store, Sealer: r.seal, OAuth: r.oauth, IDs: ids{aud: client}, Calendar: r.cal, Drive: drive{mime: gconnect.DocMime}, Apps: r.apps, Now: func() time.Time { return now }}
	return r
}

// noSecret fails if the refresh token or the auth code shows anywhere the owner or a log reader could see it.
func noSecret(t *testing.T, where, s string) {
	t.Helper()
	for _, secret := range []string{refresh, code, "SECRET"} {
		if strings.Contains(s, secret) {
			t.Fatalf("%s leaks a secret: %q", where, s)
		}
	}
}

func TestConnectSealsTheRefreshTokenAtRest(t *testing.T) {
	r := newRig(t)
	c, err := r.svc.Connect(context.Background(), uid, code)
	if err != nil {
		t.Fatal(err)
	}
	rec, err := r.store.Get(context.Background(), uid, sub)
	if err != nil {
		t.Fatal(err)
	}
	if len(rec.Sealed) == 0 || bytes.Contains(rec.Sealed, []byte(refresh)) {
		t.Fatalf("stored token is not sealed: %q", rec.Sealed)
	}
	// Bound to the owner and the Google account: a sealed token copied to another record does not open.
	if len(r.seal.aads) != 1 || r.seal.aads[0] != uid+"|"+sub {
		t.Fatalf("aad = %v", r.seal.aads)
	}
	b, _ := json.Marshal(c)
	noSecret(t, "connection JSON", string(b))
	if strings.Contains(string(b), "sealed") {
		t.Fatalf("connection JSON carries the sealed token: %s", b)
	}
	if c.Email != "owner@example.com" || !c.Calendar || !c.Docs {
		t.Fatalf("connection = %+v", c)
	}
}

func TestTokenNeverLoggedOrReturned(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	if _, err := r.svc.Connect(ctx, uid, code); err != nil {
		t.Fatal(err)
	}
	// Google's client libraries can echo a token in an error: those errors must not reach a log or a response.
	r.cal.err = fmt.Errorf("calendar: 401 for token %s", refresh)
	_, err := r.svc.UseCalendar(ctx, uid, sub)
	if err == nil {
		t.Fatal("want an error")
	}
	noSecret(t, "UseCalendar error", err.Error())
	_, err = r.svc.Sync(ctx, uid)
	noSecret(t, "Sync error", fmt.Sprint(err))
	r.oauth.revokeErr = fmt.Errorf("revoke: 503 token=%s", refresh)
	err = r.svc.Disconnect(ctx, uid, sub)
	if err == nil {
		t.Fatal("a failed revoke must fail the disconnect so it can be retried")
	}
	noSecret(t, "Disconnect error", err.Error())
	_, err = r.svc.Connect(ctx, uid, "4/0AX4XfW-wrong-code-SECRET")
	noSecret(t, "Connect error", fmt.Sprint(err))
	noSecret(t, "logs", r.logs.String())
}

func TestRoutesNeverReturnTheToken(t *testing.T) {
	r := newRig(t)
	m := http.NewServeMux()
	(&gconnect.Routes{Svc: r.svc, Owner: func(http.ResponseWriter, *http.Request) (string, bool) { return uid, true }}).Mux(m)
	do := func(method, path, body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		m.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
		noSecret(t, method+" "+path, w.Body.String())
		return w
	}
	if w := do("POST", "/google/connections", `{"code":"`+code+`"}`); w.Code != 200 {
		t.Fatalf("connect: %d %s", w.Code, w.Body)
	}
	if w := do("GET", "/google/connections", ""); w.Code != 200 || !strings.Contains(w.Body.String(), `"client_id":"`+client+`"`) {
		t.Fatalf("list: %d %s", w.Code, w.Body)
	}
	r.cal.err = fmt.Errorf("401 for %s", refresh)
	if w := do("POST", "/google/connections/"+sub+"/calendar", ""); w.Code < 500 {
		t.Fatalf("calendar with a failing api: %d", w.Code)
	}
	r.cal.err = nil
	if w := do("POST", "/google/connections/"+sub+"/template", `{"file_id":"1TmplDocAbCdEfGh_-9"}`); w.Code != 200 {
		t.Fatalf("template: %d %s", w.Code, w.Body)
	}
	if w := do("DELETE", "/google/connections/"+sub, ""); w.Code != 204 {
		t.Fatalf("disconnect: %d %s", w.Code, w.Body)
	}
	noSecret(t, "logs", r.logs.String())
}

func TestConnectRefusesAnotherClientOrWiderScopes(t *testing.T) {
	r := newRig(t)
	r.svc.IDs = ids{aud: "other-client"}
	if _, err := r.svc.Connect(context.Background(), uid, code); err == nil {
		t.Fatal("an ID token for another client must be refused")
	}
	r = newRig(t)
	r.oauth.grant.Scopes = append(r.oauth.grant.Scopes, "https://www.googleapis.com/auth/gmail.readonly")
	if _, err := r.svc.Connect(context.Background(), uid, code); err == nil {
		t.Fatal("a grant wider than calendar.app.created and drive.file must be refused")
	}
	// Refused grants are revoked at once, not left standing.
	if len(r.oauth.revoked) != 1 {
		t.Fatalf("revoked = %d", len(r.oauth.revoked))
	}
	if _, err := r.store.Get(context.Background(), uid, sub); !errors.Is(err, gconnect.ErrNotFound) {
		t.Fatalf("refused grant was stored: %v", err)
	}
}

func TestDisconnectRevokesThenDeletes(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	if _, err := r.svc.Connect(ctx, uid, code); err != nil {
		t.Fatal(err)
	}
	r.oauth.revokeErr = errors.New("503")
	if err := r.svc.Disconnect(ctx, uid, sub); err == nil {
		t.Fatal("want error")
	}
	if _, err := r.store.Get(ctx, uid, sub); err != nil {
		t.Fatal("a failed revoke must keep the record so the owner can retry")
	}
	// Google says the token is already dead (the owner removed access in their Google account): delete.
	r.oauth.revokeErr = gconnect.ErrTokenInvalid
	if err := r.svc.Disconnect(ctx, uid, sub); err != nil {
		t.Fatal(err)
	}
	if _, err := r.store.Get(ctx, uid, sub); !errors.Is(err, gconnect.ErrNotFound) {
		t.Fatalf("record kept: %v", err)
	}
	if r.oauth.revoked[len(r.oauth.revoked)-1] != refresh {
		t.Fatal("revoke was not sent the opened token")
	}
}

func TestDeleteAllRevokesEveryAccount(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	if _, err := r.svc.Connect(ctx, uid, code); err != nil {
		t.Fatal(err)
	}
	other := gconnect.Record{UID: uid, ID: "2220000000000000002", Email: "two@example.com"}
	other.Sealed, _ = r.seal.Seal(ctx, []byte("1//second-refresh"), []byte(uid+"|"+other.ID))
	if err := r.store.Put(ctx, other); err != nil {
		t.Fatal(err)
	}
	if err := r.svc.DeleteAll(ctx, uid); err != nil {
		t.Fatal(err)
	}
	if len(r.oauth.revoked) != 2 {
		t.Fatalf("revoked %d of 2", len(r.oauth.revoked))
	}
	if left, _ := r.store.List(ctx, uid); len(left) != 0 {
		t.Fatalf("left %d records", len(left))
	}
}

func TestUseCalendarMakesOneWriterAndSyncWritesServerSide(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	if _, err := r.svc.Connect(ctx, uid, code); err != nil {
		t.Fatal(err)
	}
	if ok, _ := r.svc.HasCalendar(ctx, uid); ok {
		t.Fatal("no writer before Use calendar")
	}
	c, err := r.svc.UseCalendar(ctx, uid, sub)
	if err != nil {
		t.Fatal(err)
	}
	if !c.CalendarWriter || c.CalendarID == "" {
		t.Fatalf("connection = %+v", c)
	}
	if ok, _ := r.svc.HasCalendar(ctx, uid); !ok {
		t.Fatal("HasCalendar false after Use calendar")
	}
	// Use calendar syncs at once; a second sync has nothing left to write.
	if len(r.cal.upserts) != 1 || r.cal.upserts[0].Kind != mail.KindInterview {
		t.Fatalf("upserts %+v", r.cal.upserts)
	}
	if res, err := r.svc.Sync(ctx, uid); err != nil || res.Written != 0 {
		t.Fatalf("second sync = %+v, %v", res, err)
	}
	if len(r.apps.acks) != 1 || r.apps.acks[0] != uid+"|google:"+sub+"|"+uid+"__e1|interview|ev-interview" {
		t.Fatalf("acks = %v", r.apps.acks)
	}
	for _, tok := range r.cal.tokens {
		if tok != refresh {
			t.Fatal("calendar was not called with the opened token")
		}
	}
}

func TestTemplateMustBeAGoogleDoc(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	if _, err := r.svc.Connect(ctx, uid, code); err != nil {
		t.Fatal(err)
	}
	c, err := r.svc.SetTemplate(ctx, uid, sub, "1TmplDocAbCdEfGh_-9")
	if err != nil || c.Template == nil || c.Template.ID != "1TmplDocAbCdEfGh_-9" || c.Template.Name != "CV template" {
		t.Fatalf("template = %+v, %v", c.Template, err)
	}
	r.svc.Drive = drive{mime: "application/pdf"}
	if _, err := r.svc.SetTemplate(ctx, uid, sub, "1TmplDocAbCdEfGh_-9"); err == nil {
		t.Fatal("a PDF is not a Docs template")
	}
}
