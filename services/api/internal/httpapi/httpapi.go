// Package httpapi is the api's REST surface (plan "api REST"). Handlers
// authenticate, check ownership, then call one core or lab function.
package httpapi

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"github.com/esharif20/wavelength/services/api/internal/notify"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/auth"
	"github.com/esharif20/wavelength/services/api/internal/core"
	"github.com/esharif20/wavelength/services/api/internal/lab"
	"github.com/esharif20/wavelength/services/api/internal/store"
)

const (
	sandboxPatchPerMin = 10
	sandboxPerIPWindow = 10 * time.Minute
	maxBody            = 1 << 20
	wakeWindow         = time.Minute
)

type Server struct {
	Core         *core.Service
	Lab          *lab.Lab
	Faults       lab.Faults
	Auth         *auth.Authenticator
	Push         auth.PushVerifier
	Limits       *auth.Limiter
	Sandbox      *auth.Signer
	SyntheticDir string
	Origins      []string // CORS allowlist; "*" allows any
	Wake         func(ctx context.Context)
	// Notify runs the scheduled push triggers (JR-32); nil turns the tick off.
	Notify *notify.Notifier
	// AfterCV runs after a successful CV upload, before the reply: the inbox
	// fill (JR-41). Its stats go on the reply; an error is logged and the
	// upload still succeeds (the owner can POST /profile/fill again).
	AfterCV func(ctx context.Context, uid string) (*store.FillStats, error)
	// Refill queues the inbox fill again after a change to what it would
	// pick (rules, bar, target, stretch, own spokes); nil does nothing. The
	// queued fills run one at a time and skip a state already filled, so a
	// burst of changes costs one pass.
	Refill func(ctx context.Context, uid string) error
	// Extra registers routes that live outside this file's list (lane jobs'
	// jobs_routes.go). Each runs once, after the core routes, on the same
	// mux, so it gets CORS and the body limit; a pattern that clashes with a
	// core route panics at startup rather than silently shadowing it.
	Extra []func(s *Server, m *http.ServeMux)
	// InboxDots adds the re-rank dots to GET /inbox (JR-49); nil leaves
	// them out. A failure is logged and the inbox still returns.
	InboxDots func(ctx context.Context, uid string, in *core.Inbox) error
}

func (s *Server) Handler() http.Handler {
	m := http.NewServeMux()
	// Cloud Run's front end reserves paths ending in "z", so /healthz never reaches the container there.
	health := func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, 200, map[string]bool{"ok": true}) }
	m.HandleFunc("GET /healthz", health)
	m.HandleFunc("GET /health", health)
	m.HandleFunc("POST /wake", s.wake)
	m.HandleFunc("GET /concepts", s.concepts)
	m.HandleFunc("GET /subscriptions", s.listSubs)
	m.HandleFunc("POST /subscriptions", s.createSub)
	m.HandleFunc("GET /subscriptions/{id}", s.getSub)
	m.HandleFunc("PATCH /subscriptions/{id}", s.patchSub)
	m.HandleFunc("DELETE /subscriptions/{id}", s.deleteSub)
	m.HandleFunc("POST /subscriptions/{id}/replay", s.replay)
	m.HandleFunc("GET /subscriptions/{id}/deliveries", s.deliveries)
	m.HandleFunc("POST /deliveries/{id}/feedback", s.feedback)
	m.HandleFunc("POST /sandbox", s.sandbox)
	m.HandleFunc("POST /lab/runs", s.createRun)
	m.HandleFunc("GET /lab/runs", s.listRuns)
	m.HandleFunc("GET /lab/runs/{id}", s.getRun)
	m.HandleFunc("POST /admin/faults", s.adminFaults)
	m.HandleFunc("POST /admin/load-synthetic", s.loadSynthetic)
	m.HandleFunc("POST /push/matches", s.pushMatches)
	m.HandleFunc("POST /profile/cv", s.uploadCV)
	m.HandleFunc("GET /profile", s.getProfile)
	m.HandleFunc("PATCH /profile", s.patchProfile)
	m.HandleFunc("DELETE /profile", s.deleteProfile)
	m.HandleFunc("POST /admin/expire", s.adminExpire)
	m.HandleFunc("GET /profile/cv", s.getCV)
	m.HandleFunc("GET /profile/bullet-dials", s.bulletDials)
	m.HandleFunc("POST /profile/cv/pdf", s.cvPDF)
	m.HandleFunc("GET /inbox", s.inbox)
	m.HandleFunc("POST /applications/{event_id}", s.setApplication)
	m.HandleFunc("GET /applications", s.listApplications)
	m.HandleFunc("POST /jobs/paste", s.pasteJob)
	m.HandleFunc("POST /jobs/capture", s.captureJob)
	m.HandleFunc("GET /tailorings/{event_id}", s.getTailoring)
	m.HandleFunc("POST /tailorings/{event_id}/render", s.renderTailoring)
	m.HandleFunc("POST /tailorings/{event_id}/steer", s.steerBullet)
	m.HandleFunc("GET /companies/watched", s.watchedCompanies)
	m.HandleFunc("POST /push/devices", s.device(true))
	m.HandleFunc("DELETE /push/devices", s.device(false))
	m.HandleFunc("POST /admin/push-tick", s.pushTick)
	m.HandleFunc("POST /companies/{id}/watch", s.watchCompany(true))
	m.HandleFunc("DELETE /companies/{id}/watch", s.watchCompany(false))
	m.HandleFunc("POST /calendar/token", s.newCalendarToken)
	m.HandleFunc("DELETE /calendar/token", s.dropCalendarToken)
	m.HandleFunc("GET /calendar/{file}", s.calendarFeed)
	m.HandleFunc("GET /cover/{event_id}/stream", s.coverStream)
	m.HandleFunc("POST /cover/{event_id}/stream", s.coverStream)
	m.HandleFunc("POST /cover/{event_id}/check", s.coverCheck)
	m.HandleFunc("POST /cover/{event_id}/axes", s.coverAxes)
	for _, route := range []string{"lookahead", "links", "relevance", "realize"} {
		m.HandleFunc("POST /cover/{event_id}/"+route, s.coverParity(route))
	}
	m.HandleFunc("POST /cover/warm", s.coverWarm)
	m.HandleFunc("POST /cover/{event_id}/research", s.coverResearch)
	m.HandleFunc("GET /profile/cover", s.getCoverKit)
	m.HandleFunc("PUT /profile/cover", s.putCoverKit)
	m.HandleFunc("PUT /profile/cover/example", s.putCoverExample)
	m.HandleFunc("DELETE /profile/cover/example", s.deleteCoverExample)
	m.HandleFunc("GET /profile/facts", s.getFacts)
	m.HandleFunc("PUT /profile/facts", s.putFacts)
	m.HandleFunc("PUT /profile/learn", s.putLearn)
	m.HandleFunc("GET /profile/evidence", s.getEvidence)
	m.HandleFunc("PUT /profile/evidence", s.putEvidence)
	m.HandleFunc("DELETE /profile/evidence", s.deleteEvidence)
	for _, register := range s.Extra {
		register(s, m)
	}
	return s.cors(m)
}

func (s *Server) cors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if o := r.Header.Get("Origin"); o != "" {
			for _, allowed := range s.Origins {
				if allowed == "*" || allowed == o {
					h := w.Header()
					h.Set("Access-Control-Allow-Origin", o)
					h.Set("Vary", "Origin")
					h.Set("Access-Control-Allow-Headers", "Authorization, Content-Type, X-Dev-User, X-Sandbox-Token")
					h.Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
					h.Set("Access-Control-Max-Age", "3600")
					break
				}
			}
			if r.Method == http.MethodOptions {
				w.WriteHeader(204)
				return
			}
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxBody)
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

var statusOf = map[string]int{"not_found": 404, "forbidden": 403, "unauthenticated": 401, "invalid": 400, "rate_limited": 429, "stale_index": 409, "budget_exhausted": 429, "letters": 429, "model_unavailable": 503, "bad_label": 400, "too_many_spokes": 409, "steer_off": 404, "fast_spent": 429}

func fail(w http.ResponseWriter, code, msg string) {
	st, ok := statusOf[code]
	if !ok {
		st = 500
	}
	writeJSON(w, st, map[string]string{"code": code, "message": msg})
}

func writeErr(w http.ResponseWriter, r *http.Request, err error) {
	var ce *core.Error
	switch {
	case errors.As(err, &ce):
		fail(w, ce.Code, ce.Message)
	case errors.Is(err, auth.ErrUnauthenticated):
		fail(w, "unauthenticated", err.Error())
	default:
		slog.Error("request failed", "method", r.Method, "path", logPath(r.URL.Path), "err", err)
		fail(w, "internal", "internal error")
	}
}

// logPath hides the calendar feed token, which is the feed's only
// credential (only its sha256 is stored).
func logPath(p string) string {
	if strings.HasPrefix(p, "/calendar/") && p != "/calendar/token" {
		return "/calendar/{token}"
	}
	return p
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		fail(w, "invalid", "bad JSON body: "+err.Error())
		return false
	}
	return true
}

func (s *Server) ident(w http.ResponseWriter, r *http.Request) (auth.Identity, bool) {
	id, err := s.Auth.Identify(r)
	if err != nil {
		writeErr(w, r, err)
		return id, false
	}
	return id, true
}

// allowlisted admits signed-in, allowlisted users only: 401 without a user,
// 403 for a user not on the allowlist.
func (s *Server) allowlisted(w http.ResponseWriter, r *http.Request) (auth.Identity, bool) {
	id, ok := s.ident(w, r)
	if !ok {
		return id, false
	}
	if !id.User() {
		fail(w, "unauthenticated", "sign in required")
		return id, false
	}
	if !id.Allowlisted {
		fail(w, "forbidden", "this account is not on the allowlist")
		return id, false
	}
	return id, true
}

// subFor loads subscription {id} if the caller may use it: its allowlisted
// owner, or (when sandboxOK) the holder of the sandbox token bound to it.
func (s *Server) subFor(w http.ResponseWriter, r *http.Request, sandboxOK bool) (store.Subscription, auth.Identity, bool) {
	subID := r.PathValue("id")
	id, ok := s.ident(w, r)
	if !ok {
		return store.Subscription{}, id, false
	}
	if id.SandboxSub != "" && id.SandboxSub == subID {
		if !sandboxOK {
			fail(w, "forbidden", "sandbox tokens cannot do this")
			return store.Subscription{}, id, false
		}
		sub, err := s.Core.GetSubscription(r.Context(), subID)
		if err != nil {
			writeErr(w, r, err)
			return sub, id, false
		}
		return sub, id, true
	}
	if !id.User() {
		if id.SandboxSub != "" {
			fail(w, "forbidden", "sandbox token is for another subscription")
		} else {
			fail(w, "unauthenticated", "sign in or use a sandbox token")
		}
		return store.Subscription{}, id, false
	}
	if !id.Allowlisted {
		fail(w, "forbidden", "this account is not on the allowlist")
		return store.Subscription{}, id, false
	}
	if core.IsSandbox(subID) {
		fail(w, "forbidden", "not your subscription")
		return store.Subscription{}, id, false
	}
	sub, err := s.Core.GetSubscription(r.Context(), subID)
	if err != nil {
		writeErr(w, r, err)
		return sub, id, false
	}
	if sub.OwnerUID != id.UID {
		fail(w, "forbidden", "not your subscription")
		return sub, id, false
	}
	return sub, id, true
}

// wake is public, so it is throttled twice: each client once a minute, and
// ScriptLimit is the cap on the Gmail script routes per client address
// (/jobs/email, /mail/*, /email-ingest/pair): they take no sign-in, so a
// flood of bad credentials stops here before any key or Firestore work.
// Apps Script calls leave from Google's shared addresses, so it is loose.
const ScriptLimit = 300

// Script wraps a Gmail script route in ScriptLimit per minute per client.
func (s *Server) Script(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.Limits != nil && !s.Limits.Allow("script:"+auth.ClientKey(r), ScriptLimit, time.Minute) {
			fail(w, "rate_limited", "too many requests; try again in a minute")
			return
		}
		h(w, r)
	}
}

// the pings themselves at most once a minute overall (services woken a
// moment ago are still warm, so a second ping would only cost money).
func (s *Server) wake(w http.ResponseWriter, r *http.Request) {
	if !s.Limits.Allow("wake:"+auth.ClientKey(r), 1, wakeWindow) {
		fail(w, "rate_limited", "wake at most once a minute")
		return
	}
	if s.Wake != nil && s.Limits.Allow("wake:all", 1, wakeWindow) {
		s.Wake(r.Context())
	}
	w.WriteHeader(204)
}

// concepts lists the research radar's concepts, or with ?radar=job the Job
// radar's dials (radars/tech.json), whose ids the web must send in profile
// weights: unknown ids are dropped (e2e F1).
func (s *Server) concepts(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Query().Get("radar") {
	case "", "research":
		writeJSON(w, 200, s.Core.Concepts.List())
	case "job":
		if s.Core.JobConcepts == nil {
			writeErr(w, r, &core.Error{Code: "not_found", Message: "no job radar loaded"})
			return
		}
		writeJSON(w, 200, s.Core.JobConcepts.List())
	default:
		writeErr(w, r, &core.Error{Code: "invalid", Message: "radar must be research or job"})
	}
}

func (s *Server) listSubs(w http.ResponseWriter, r *http.Request) {
	id, ok := s.allowlisted(w, r)
	if !ok {
		return
	}
	subs, err := s.Core.ListSubscriptions(r.Context(), id.UID)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, 200, subs)
}

func (s *Server) createSub(w http.ResponseWriter, r *http.Request) {
	id, ok := s.allowlisted(w, r)
	if !ok {
		return
	}
	var in core.Input
	if !decode(w, r, &in) {
		return
	}
	sub, err := s.Core.CreateSubscription(r.Context(), id.UID, in)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, 201, sub)
}

func (s *Server) getSub(w http.ResponseWriter, r *http.Request) {
	if sub, _, ok := s.subFor(w, r, true); ok {
		writeJSON(w, 200, sub)
	}
}

func (s *Server) patchSub(w http.ResponseWriter, r *http.Request) {
	sub, id, ok := s.subFor(w, r, true)
	if !ok {
		return
	}
	if id.SandboxSub == sub.ID && !s.Limits.Allow("patch:"+sub.ID, sandboxPatchPerMin, time.Minute) {
		fail(w, "rate_limited", "sandbox subscriptions allow 10 changes a minute")
		return
	}
	if sub.Kind == store.KindProfile {
		fail(w, "invalid", "change the profile subscription with PATCH /profile")
		return
	}
	var in core.Input
	if !decode(w, r, &in) {
		return
	}
	sub, err := s.Core.PatchSubscription(r.Context(), sub, in)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, 200, map[string]any{"subscription": sub, "index_version": sub.IndexVersion})
}

// deleteSub is retryable: if the document is already gone (an earlier DELETE
// failed after removing it, or succeeded but the response was lost), it
// still runs the cleanup, limited to the caller's own deliveries.
func (s *Server) deleteSub(w http.ResponseWriter, r *http.Request) {
	subID := r.PathValue("id")
	if id, err := s.Auth.Identify(r); err == nil && !id.User() && id.SandboxSub != "" {
		fail(w, "forbidden", "sandbox tokens cannot delete")
		return
	}
	id, ok := s.allowlisted(w, r)
	if !ok {
		return
	}
	if core.IsSandbox(subID) {
		fail(w, "forbidden", "sandbox subscriptions expire on their own")
		return
	}
	sub, err := s.Core.GetSubscription(r.Context(), subID)
	var ce *core.Error
	switch {
	case errors.As(err, &ce) && ce.Code == "not_found":
	case err != nil:
		writeErr(w, r, err)
		return
	case sub.OwnerUID != id.UID:
		fail(w, "forbidden", "not your subscription")
		return
	case sub.Kind == store.KindProfile:
		fail(w, "forbidden", "delete the profile subscription with DELETE /profile")
		return
	}
	if err := s.Core.DeleteSubscription(r.Context(), subID, id.UID); err != nil {
		writeErr(w, r, err)
		return
	}
	w.WriteHeader(204)
}

func (s *Server) replay(w http.ResponseWriter, r *http.Request) {
	sub, _, ok := s.subFor(w, r, true)
	if !ok {
		return
	}
	days := 7
	if d := r.URL.Query().Get("days"); d != "" {
		n, err := strconv.Atoi(d)
		if err != nil {
			fail(w, "invalid", "days must be an integer")
			return
		}
		days = n
	}
	ms, err := s.Core.Replay(r.Context(), sub, days)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, 200, map[string]any{"matches": ms})
}

func (s *Server) deliveries(w http.ResponseWriter, r *http.Request) {
	sub, _, ok := s.subFor(w, r, true)
	if !ok {
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	ds, err := s.Core.Deliveries(r.Context(), sub.ID, limit)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, 200, ds)
}

func (s *Server) feedback(w http.ResponseWriter, r *http.Request) {
	id, ok := s.ident(w, r)
	if !ok {
		return
	}
	if !id.User() && id.SandboxSub == "" {
		fail(w, "unauthenticated", "sign in or use a sandbox token")
		return
	}
	d, err := s.Core.GetDelivery(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, r, err)
		return
	}
	owner := id.User() && id.Allowlisted && !d.Sandbox && d.OwnerUID == id.UID
	if !owner && !(id.SandboxSub != "" && id.SandboxSub == d.SubID) {
		fail(w, "forbidden", "not your delivery")
		return
	}
	var body struct {
		Value *int `json:"value"`
	}
	if !decode(w, r, &body) {
		return
	}
	if body.Value == nil {
		fail(w, "invalid", "value is required")
		return
	}
	if err := s.Core.Feedback(r.Context(), d, *body.Value); err != nil {
		writeErr(w, r, err)
		return
	}
	w.WriteHeader(204)
}

func (s *Server) sandbox(w http.ResponseWriter, r *http.Request) {
	// Reserve before any work so requests over the limit never reach the
	// embedder; give the slot back if no sandbox gets created.
	release, ok := s.Limits.Reserve("sandbox:"+auth.ClientKey(r), 1, sandboxPerIPWindow)
	if !ok {
		fail(w, "rate_limited", "one sandbox per visitor every 10 minutes")
		return
	}
	var in core.Input
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		release()
		fail(w, "invalid", "bad JSON body: "+err.Error())
		return
	}
	sub, err := s.Core.CreateSandbox(r.Context(), in)
	if err != nil {
		release()
		writeErr(w, r, err)
		return
	}
	exp, _ := core.SandboxExpiry(sub.ID)
	writeJSON(w, 201, map[string]any{"subscription": sub, "token": s.Sandbox.Sign(sub.ID, exp)})
}

func (s *Server) createRun(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.allowlisted(w, r); !ok {
		return
	}
	var cfg store.RunConfig
	if !decode(w, r, &cfg) {
		return
	}
	run, err := s.Lab.Create(r.Context(), cfg)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, 201, run)
}

// Lab runs are readable by anyone: public visitors see recorded runs.
func (s *Server) listRuns(w http.ResponseWriter, r *http.Request) {
	runs, err := s.Lab.List(r.Context())
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, 200, runs)
}

func (s *Server) getRun(w http.ResponseWriter, r *http.Request) {
	run, err := s.Lab.Get(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, 200, run)
}

func (s *Server) adminFaults(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.allowlisted(w, r); !ok {
		return
	}
	var body struct {
		Worker  string `json:"worker"`
		Kind    string `json:"kind"`
		DelayMS int    `json:"delay_ms"`
	}
	if !decode(w, r, &body) {
		return
	}
	if body.Worker == "" || (body.Kind != "delay" && body.Kind != "unavailable" && body.Kind != "none") {
		fail(w, "invalid", "need worker and kind delay|unavailable|none")
		return
	}
	if err := s.Faults.SetFault(r.Context(), body.Worker, store.Fault{Kind: body.Kind, DelayMS: body.DelayMS}); err != nil {
		writeErr(w, r, err)
		return
	}
	w.WriteHeader(204)
}

func (s *Server) loadSynthetic(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.allowlisted(w, r); !ok {
		return
	}
	var body struct {
		Name string `json:"name"`
	}
	if r.ContentLength != 0 && !decode(w, r, &body) {
		return
	}
	if body.Name == "" {
		body.Name = "synthetic-subs"
	}
	n, v, err := s.Core.LoadSynthetic(r.Context(), s.SyntheticDir, body.Name)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, 200, map[string]any{"loaded": n, "index_version": v})
}

// pushMatches is the matches push endpoint. 2xx acks; 5xx makes Pub/Sub
// retry with backoff and, after 5 attempts, dead-letter to matches.dlq. Only
// transient failures return 5xx: a malformed message would never succeed.
func (s *Server) pushMatches(w http.ResponseWriter, r *http.Request) {
	if err := s.Push.Check(r); err != nil {
		fail(w, "unauthenticated", "push token rejected")
		return
	}
	var env struct {
		Message struct {
			Data      string `json:"data"`
			MessageID string `json:"messageId"`
		} `json:"message"`
	}
	var m core.Matches
	if err := decodePush(r, &env.Message.Data, &env, &m); err != nil {
		slog.Error("dropping malformed matches message", "message_id", env.Message.MessageID, "err", err)
		w.WriteHeader(204)
		return
	}
	err := s.Core.HandleMatches(r.Context(), m)
	var perm core.PermanentError
	switch {
	case err == nil:
		w.WriteHeader(204)
	case errors.As(err, &perm):
		slog.Error("dropping matches message", "message_id", env.Message.MessageID, "err", err)
		w.WriteHeader(204)
	default:
		slog.Warn("matches message failed, will retry", "message_id", env.Message.MessageID, "err", err)
		w.WriteHeader(503)
	}
}

// decodePush reads the push envelope into env and its base64 JSON data into m.
func decodePush(r *http.Request, data *string, env, m any) error {
	if err := json.NewDecoder(r.Body).Decode(env); err != nil {
		return err
	}
	raw, err := base64.StdEncoding.DecodeString(*data)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, m)
}
