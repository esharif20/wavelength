package cvedit_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/auth"
	"github.com/esharif20/wavelength/services/api/internal/cvedit"
	"github.com/esharif20/wavelength/services/api/internal/httpapi"
	"github.com/esharif20/wavelength/services/api/internal/store"
	"github.com/esharif20/wavelength/services/api/internal/tailor"
	"github.com/esharif20/wavelength/services/api/internal/testutil"
)

type fakeLatex struct {
	mu     sync.Mutex
	err    error
	ms     int
	texts  []string
	warmed chan struct{}
}

func (f *fakeLatex) Compile(_ context.Context, tex string) ([]byte, int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.texts = append(f.texts, tex)
	if f.err != nil {
		return nil, 0, f.err
	}
	return []byte("%PDF-1.5 preview"), f.ms, nil
}

func (f *fakeLatex) Warm(context.Context) error {
	select {
	case f.warmed <- struct{}{}:
	default:
	}
	return nil
}

type h struct {
	t     *testing.T
	e     *testutil.Env
	latex *fakeLatex
	srv   http.Handler
	sbx   string
}

func newH(t *testing.T) *h {
	e := testutil.New()
	signer := &auth.Signer{Key: []byte("0123456789abcdef0123456789abcdef")}
	a := &auth.Authenticator{Mode: "dev", Users: e.Store, Sandbox: signer, Now: e.Clock.Now}
	lx := &fakeLatex{ms: 412, warmed: make(chan struct{}, 1)}
	rt := &cvedit.Routes{Latex: lx, CV: e.Core, Versions: &cvedit.Versions{Blob: e.Blob, Now: e.Clock.Now}}
	srv := &httpapi.Server{Core: e.Core, Lab: e.Lab, Faults: e.Faults, Auth: a, Sandbox: signer,
		Limits: &auth.Limiter{Now: e.Clock.Now}, Origins: []string{"*"}, Extra: []func(*httpapi.Server, *http.ServeMux){rt.Register}}
	_ = e.Store.PutUser(context.Background(), "alice", store.User{Allowlisted: true})
	_ = e.Store.PutUser(context.Background(), "eve", store.User{Allowlisted: false})
	tok := signer.Sign("sbx-1", e.Clock.Now().Add(time.Hour))
	return &h{t: t, e: e, latex: lx, srv: srv.Handler(), sbx: tok}
}

func (x *h) do(method, path string, body any, user string) *httptest.ResponseRecorder {
	var b []byte
	if body != nil {
		b, _ = json.Marshal(body)
	}
	r := httptest.NewRequest(method, path, bytes.NewReader(b))
	r.Header.Set("Origin", "https://app.example")
	switch {
	case strings.HasPrefix(user, "sbx:"):
		r.Header.Set("X-Sandbox-Token", x.sbx)
	case user != "":
		r.Header.Set("X-Dev-User", user)
	}
	w := httptest.NewRecorder()
	x.srv.ServeHTTP(w, r)
	return w
}

func (x *h) json(w *httptest.ResponseRecorder, code int, v any) {
	x.t.Helper()
	if w.Code != code {
		x.t.Fatalf("status %d, want %d: %s", w.Code, code, w.Body.String())
	}
	if v != nil {
		if err := json.Unmarshal(w.Body.Bytes(), v); err != nil {
			x.t.Fatal(err)
		}
	}
}

const tex1 = "\\documentclass{article}\\begin{document}one\\end{document}"
const tex2 = "\\documentclass{article}\\begin{document}two\\end{document}"

func TestPreviewReturnsPDFBytes(t *testing.T) {
	x := newH(t)
	w := x.do("POST", "/profile/cv/preview", map[string]string{"tex": tex1}, "alice")
	if w.Code != 200 || w.Header().Get("Content-Type") != "application/pdf" || !strings.HasPrefix(w.Body.String(), "%PDF") {
		t.Fatalf("%d %q %q", w.Code, w.Header().Get("Content-Type"), w.Body.String())
	}
	if w.Header().Get("X-Compile-Ms") != "412" || !strings.Contains(w.Header().Get("Server-Timing"), "latex;dur=412") {
		t.Fatalf("timing headers: %v", w.Header())
	}
	if !strings.Contains(w.Header().Get("Access-Control-Expose-Headers"), "X-Compile-Ms") {
		t.Fatalf("the browser cannot read the timing: %v", w.Header())
	}
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("a CV PDF must not be cached: %v", w.Header())
	}
	if len(x.latex.texts) != 1 || x.latex.texts[0] != tex1 {
		t.Fatalf("compiled %v", x.latex.texts)
	}
}

func TestPreviewRefusesStrangers(t *testing.T) {
	x := newH(t)
	for user, code := range map[string]int{"": 401, "eve": 403, "sbx:1": 403} {
		if w := x.do("POST", "/profile/cv/preview", map[string]string{"tex": tex1}, user); w.Code != code {
			t.Errorf("%q: %d, want %d", user, w.Code, code)
		}
	}
	for _, tex := range []string{"", "  ", strings.Repeat("x", 200*1024+1)} {
		if w := x.do("POST", "/profile/cv/preview", map[string]string{"tex": tex}, "alice"); w.Code != 400 {
			t.Errorf("len %d: %d", len(tex), w.Code)
		}
	}
	if len(x.latex.texts) != 0 {
		t.Fatal("refused requests reached latex")
	}
}

func TestPreviewErrorCarriesTheLineAndLogsNoSource(t *testing.T) {
	x := newH(t)
	var logs bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	defer slog.SetDefault(old)
	line := 4
	x.latex.err = &cvedit.CompileError{Status: 400, Code: "invalid", Message: "the TeX source did not compile (ref ab12cd34)",
		Line: &line, Errors: []string{"! Missing } inserted."}}
	secret := "\\documentclass{article}\\begin{document}SECRET-CV-LINE-77\\end{document}"
	var body struct {
		Code   string   `json:"code"`
		Line   *int     `json:"line"`
		Errors []string `json:"errors"`
	}
	x.json(x.do("POST", "/profile/cv/preview", map[string]string{"tex": secret}, "alice"), 400, &body)
	if body.Code != "invalid" || body.Line == nil || *body.Line != 4 || len(body.Errors) != 1 {
		t.Fatalf("%+v", body)
	}
	x.latex.err = fmt.Errorf("dial tcp: connection refused")
	x.json(x.do("POST", "/profile/cv/preview", map[string]string{"tex": secret}, "alice"), 502, &body)
	if body.Code != "latex_unavailable" {
		t.Fatalf("%+v", body)
	}
	if strings.Contains(logs.String(), "SECRET-CV-LINE") {
		t.Fatalf("CV text reached the log: %s", logs.String())
	}
}

func TestWarmPingsLatex(t *testing.T) {
	x := newH(t)
	if w := x.do("POST", "/profile/cv/warm", nil, "alice"); w.Code != 202 {
		t.Fatalf("%d", w.Code)
	}
	select {
	case <-x.latex.warmed:
	case <-time.After(2 * time.Second):
		t.Fatal("latex was not warmed")
	}
	if w := x.do("POST", "/profile/cv/warm", nil, ""); w.Code != 401 {
		t.Fatalf("anonymous warm: %d", w.Code)
	}
}

type version struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"created_at"`
	SHA256    string    `json:"sha256"`
	Bytes     int       `json:"bytes"`
	Tex       string    `json:"tex"`
}
type list struct {
	Active   string    `json:"active"`
	Versions []version `json:"versions"`
}

func (x *h) list() list {
	var l list
	x.json(x.do("GET", "/profile/cv/versions", nil, "alice"), 200, &l)
	return l
}

func (x *h) save(tex, name string) version {
	x.t.Helper()
	var out struct {
		Version version `json:"version"`
	}
	x.json(x.do("POST", "/profile/cv/versions", map[string]string{"tex": tex, "name": name}, "alice"), 200, &out)
	x.e.Clock.Add(time.Minute)
	return out.Version
}

func (x *h) activeTex() string {
	tex, err := x.e.Core.CV(context.Background(), "alice")
	if err != nil {
		x.t.Fatal(err)
	}
	return tex
}

func TestVersionsSaveListViewRestore(t *testing.T) {
	x := newH(t)
	if l := x.list(); l.Active != "" || len(l.Versions) != 0 {
		t.Fatalf("before any CV: %+v", l)
	}
	v1 := x.save(tex1, "first")
	v2 := x.save(tex2, "")
	if x.activeTex() != tex2 {
		t.Fatal("save did not make the new version the scored CV")
	}
	l := x.list()
	if l.Active != v2.ID || len(l.Versions) != 2 || l.Versions[0].ID != v2.ID || l.Versions[1].Name != "first" {
		t.Fatalf("%+v", l)
	}
	if l.Versions[0].Tex != "" {
		t.Fatal("the list must not carry the sources")
	}
	var one version
	x.json(x.do("GET", "/profile/cv/versions/"+v1.ID, nil, "alice"), 200, &one)
	if one.Tex != tex1 || one.Name != "first" {
		t.Fatalf("%+v", one)
	}
	x.json(x.do("POST", "/profile/cv/versions/"+v1.ID+"/restore", nil, "alice"), 200, nil)
	if x.activeTex() != tex1 {
		t.Fatal("restore did not re-upload the old source")
	}
	if l := x.list(); l.Active != v1.ID || len(l.Versions) != 2 {
		t.Fatalf("restore must not create or change versions: %+v", l)
	}
	x.json(x.do("GET", "/profile/cv/versions/nope", nil, "alice"), 404, nil)
	x.json(x.do("POST", "/profile/cv/versions/nope/restore", nil, "alice"), 404, nil)
	// Another owner cannot reach alice's versions: ids are looked up under the caller's own prefix.
	x.json(x.do("GET", "/profile/cv/versions/"+v1.ID, nil, "bob"), 404, nil)
}

func TestSavingTheSameSourceAddsNoVersion(t *testing.T) {
	x := newH(t)
	v1 := x.save(tex1, "")
	again := x.save(tex1, "")
	if again.ID != v1.ID || len(x.list().Versions) != 1 {
		t.Fatalf("%+v", x.list())
	}
}

func TestAnInvalidSaveStoresNothing(t *testing.T) {
	x := newH(t)
	x.save(tex1, "")
	x.e.Parser.Err = fmt.Errorf("%w: no bullets", tailor.ErrInvalid)
	x.json(x.do("POST", "/profile/cv/versions", map[string]string{"tex": tex2}, "alice"), 400, nil)
	if l := x.list(); len(l.Versions) != 1 || x.activeTex() != tex1 {
		t.Fatalf("%+v", l)
	}
}

func TestAPlainUploadBecomesAVersion(t *testing.T) {
	x := newH(t)
	x.save(tex1, "")
	x.json(x.do("POST", "/profile/cv", map[string]string{"tex": tex2}, "alice"), 200, nil)
	l := x.list()
	if len(l.Versions) != 2 || l.Versions[0].Name != "Upload" || l.Active != l.Versions[0].ID {
		t.Fatalf("%+v", l)
	}
	if again := x.list(); len(again.Versions) != 2 {
		t.Fatalf("listing twice added another: %+v", again)
	}
}

func TestKeepsTheLast50(t *testing.T) {
	x := newH(t)
	first := x.save(tex1, "")
	for i := 0; i < 52; i++ {
		x.save(fmt.Sprintf("\\documentclass{article}\\begin{document}%d\\end{document}", i), "")
	}
	l := x.list()
	if len(l.Versions) != 50 {
		t.Fatalf("%d versions", len(l.Versions))
	}
	x.json(x.do("GET", "/profile/cv/versions/"+first.ID, nil, "alice"), 404, nil)
	if _, _, err := x.e.Blob.Get(context.Background(), "private/alice/cv_versions/"+first.ID+".tex"); err == nil {
		t.Fatal("the pruned source is still stored")
	}
}

func TestDeleteProfileRemovesVersions(t *testing.T) {
	x := newH(t)
	v := x.save(tex1, "")
	if w := x.do("DELETE", "/profile", nil, "alice"); w.Code != 204 {
		t.Fatalf("%d", w.Code)
	}
	if _, _, err := x.e.Blob.Get(context.Background(), "private/alice/cv_versions/"+v.ID+".tex"); err == nil {
		t.Fatal("a version outlived DELETE /profile")
	}
}

func TestTailoredPDFBytes(t *testing.T) {
	x := newH(t)
	ctx := context.Background()
	if err := x.e.Blob.Put(ctx, "private/alice/tailored/ev-1.pdf", []byte("%PDF-1.5 tailored")); err != nil {
		t.Fatal(err)
	}
	w := x.do("GET", "/tailorings/ev-1/pdf", nil, "alice")
	if w.Code != 200 || w.Body.String() != "%PDF-1.5 tailored" || w.Header().Get("Content-Type") != "application/pdf" || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("%d %v %q", w.Code, w.Header(), w.Body.String())
	}
	// Another owner looks under their own prefix and finds nothing.
	x.json(x.do("GET", "/tailorings/ev-1/pdf", nil, "bob"), 404, nil)
	x.json(x.do("GET", "/tailorings/ev-2/pdf", nil, "alice"), 404, nil)
	x.json(x.do("GET", "/tailorings/ev..1/pdf", nil, "alice"), 400, nil)
	x.json(x.do("GET", "/tailorings/ev-1/pdf", nil, ""), 401, nil)
}

func TestProfilePDFIsCachedPerSource(t *testing.T) {
	x := newH(t)
	x.json(x.do("POST", "/profile/cv", map[string]string{"tex": tex1}, "alice"), 200, nil)
	// Nothing compiled yet: the client compiles.
	x.json(x.do("GET", "/profile/cv/pdf/cached", nil, "alice"), 404, nil)
	w := x.do("POST", "/profile/cv/pdf/fresh", nil, "alice")
	if w.Code != 200 || !strings.HasPrefix(w.Body.String(), "%PDF") || w.Header().Get("X-Cv-Pdf") != "fresh" {
		t.Fatalf("fresh: %d %v", w.Code, w.Header())
	}
	n := len(x.latex.texts)
	// The next open reads the cache and compiles nothing.
	w = x.do("GET", "/profile/cv/pdf/cached", nil, "alice")
	if w.Code != 200 || w.Header().Get("X-Cv-Pdf") != "fresh" || !strings.HasPrefix(w.Body.String(), "%PDF") {
		t.Fatalf("cached: %d %v", w.Code, w.Header())
	}
	if !strings.Contains(w.Header().Get("Access-Control-Expose-Headers"), "X-Cv-Pdf") || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("headers: %v", w.Header())
	}
	if len(x.latex.texts) != n {
		t.Fatal("a cached open compiled")
	}
	// A plain upload changes the source: the last paper is served as stale until a fresh compile.
	x.json(x.do("POST", "/profile/cv", map[string]string{"tex": tex2}, "alice"), 200, nil)
	if w := x.do("GET", "/profile/cv/pdf/cached", nil, "alice"); w.Code != 200 || w.Header().Get("X-Cv-Pdf") != "stale" {
		t.Fatalf("after upload: %d %v", w.Code, w.Header())
	}
}

func TestSavingAVersionCachesItsPDF(t *testing.T) {
	x := newH(t)
	x.save(tex1, "")
	// The compile runs after the reply; wait for it.
	deadline := time.Now().Add(3 * time.Second)
	for {
		w := x.do("GET", "/profile/cv/pdf/cached", nil, "alice")
		if w.Code == 200 && w.Header().Get("X-Cv-Pdf") == "fresh" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("save did not cache the PDF: %d %v", w.Code, w.Header())
		}
		time.Sleep(20 * time.Millisecond)
	}
	if w := x.do("DELETE", "/profile", nil, "alice"); w.Code != 204 {
		t.Fatalf("%d", w.Code)
	}
	if _, _, err := x.e.Blob.Get(context.Background(), "private/alice/cv_pdf/latest.json"); err == nil {
		t.Fatal("a cached CV PDF outlived DELETE /profile")
	}
}

func TestCachedPDFRefusesStrangers(t *testing.T) {
	x := newH(t)
	for user, code := range map[string]int{"": 401, "eve": 403, "sbx:1": 403} {
		if w := x.do("GET", "/profile/cv/pdf/cached", nil, user); w.Code != code {
			t.Errorf("%q: %d, want %d", user, w.Code, code)
		}
	}
}
