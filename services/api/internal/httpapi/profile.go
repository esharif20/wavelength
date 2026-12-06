package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/core"
	"github.com/esharif20/wavelength/services/api/internal/search"
	"github.com/esharif20/wavelength/services/api/internal/store"
	"github.com/esharif20/wavelength/services/api/internal/tailor"
)

// owner admits a signed-in, allowlisted user and never a sandbox token: the
// CV and everything derived from it are the owner's alone.
func (s *Server) owner(w http.ResponseWriter, r *http.Request) (string, bool) {
	if id, err := s.Auth.Identify(r); err == nil && !id.User() && id.SandboxSub != "" {
		fail(w, "forbidden", "sandbox tokens cannot use the Job Radar")
		return "", false
	}
	id, ok := s.allowlisted(w, r)
	return id.UID, ok
}

func (s *Server) uploadCV(w http.ResponseWriter, r *http.Request) {
	uid, ok := s.owner(w, r)
	if !ok {
		return
	}
	var body struct {
		Tex string `json:"tex"`
	}
	if !decode(w, r, &body) {
		return
	}
	p, err := s.Core.UploadCV(r.Context(), uid, body.Tex)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	if s.AfterCV != nil {
		if st, err := s.AfterCV(r.Context(), uid); err != nil {
			slog.Error("inbox fill failed", "path", logPath(r.URL.Path), "err", err)
		} else {
			p.FillStats = st
		}
	}
	writeJSON(w, 200, p)
}

func (s *Server) getProfile(w http.ResponseWriter, r *http.Request) {
	uid, ok := s.owner(w, r)
	if !ok {
		return
	}
	p, err := s.Core.GetProfile(r.Context(), uid)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, 200, p)
}

func (s *Server) patchProfile(w http.ResponseWriter, r *http.Request) {
	uid, ok := s.owner(w, r)
	if !ok {
		return
	}
	var in core.ProfileInput
	if !decode(w, r, &in) {
		return
	}
	p, v, err := s.Core.PatchProfile(r.Context(), uid, in)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	// "Graduate only" must refill the inbox, not empty it (e2e F2). A
	// weight-only PATCH (a dial drag) re-ranks in place and does not.
	if in.Rules != nil || in.Threshold != nil || in.TargetRole != nil || in.Stretch != nil || in.DailyCap != nil {
		s.refill(r, uid)
	}
	writeJSON(w, 200, map[string]any{"profile": p, "index_version": v})
}

func (s *Server) deleteProfile(w http.ResponseWriter, r *http.Request) {
	uid, ok := s.owner(w, r)
	if !ok {
		return
	}
	if err := s.Core.DeleteProfile(r.Context(), uid); err != nil {
		writeErr(w, r, err)
		return
	}
	w.WriteHeader(204)
}

// adminExpire is called by Cloud Scheduler with an OIDC token (checked like
// a Pub/Sub push); an allowlisted user may also run it by hand. Without a
// push audience (dev) the verifier accepts anything, so only users pass.
func (s *Server) adminExpire(w http.ResponseWriter, r *http.Request) {
	scheduler := s.Push.Audience != "" && s.Push.Check(r) == nil
	if !scheduler {
		if _, ok := s.owner(w, r); !ok {
			return
		}
	}
	n, err := s.Core.ExpireProfiles(r.Context())
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, 200, map[string]int{"deleted": n})
}

func (s *Server) getCV(w http.ResponseWriter, r *http.Request) {
	uid, ok := s.owner(w, r)
	if !ok {
		return
	}
	tex, err := s.Core.CV(r.Context(), uid)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, 200, map[string]string{"tex": tex})
}

// bulletDials is each CV bullet's nearest radar dial, by vector (Profile's
// "What we read" tags; core.BulletDials).
func (s *Server) bulletDials(w http.ResponseWriter, r *http.Request) {
	uid, ok := s.owner(w, r)
	if !ok {
		return
	}
	tags, err := s.Core.BulletDials(r.Context(), uid)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, 200, map[string]any{"bullets": tags})
}

// cvPDF compiles the owner's own .tex and returns a short-lived link (JR-42).
func (s *Server) cvPDF(w http.ResponseWriter, r *http.Request) {
	uid, ok := s.owner(w, r)
	if !ok {
		return
	}
	res, err := s.Core.RenderCV(r.Context(), uid)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, 200, res)
}

func (s *Server) inbox(w http.ResponseWriter, r *http.Request) {
	uid, ok := s.owner(w, r)
	if !ok {
		return
	}
	// One profile view for the whole request (verdicts, scores, dots).
	r = r.WithContext(search.WithViewCache(r.Context()))
	// keep: the picks the page shows, held unless beaten (core.SelectPicks).
	var keep []string
	if k := r.URL.Query().Get("keep"); k != "" {
		keep = strings.Split(k, ",")
		keep = keep[:min(len(keep), 50)]
	}
	in, err := s.Core.Inbox(r.Context(), uid, r.URL.Query().Get("within"), keep...)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	if s.InboxDots != nil {
		// Without dots the client keeps the server's order and scores.
		if err := s.InboxDots(r.Context(), uid, &in); err != nil {
			slog.WarnContext(r.Context(), "inbox dots", "err", err)
		}
	}
	writeJSON(w, 200, in)
}

func (s *Server) setApplication(w http.ResponseWriter, r *http.Request) {
	uid, ok := s.owner(w, r)
	if !ok {
		return
	}
	var body struct {
		State      string  `json:"state"`
		SkipReason *string `json:"skip_reason"`
	}
	if !decode(w, r, &body) {
		return
	}
	a, err := s.Core.SetApplication(r.Context(), uid, r.PathValue("event_id"), body.State, body.SkipReason)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, 200, a)
}

func (s *Server) listApplications(w http.ResponseWriter, r *http.Request) {
	uid, ok := s.owner(w, r)
	if !ok {
		return
	}
	as, err := s.Core.ListApplications(r.Context(), uid)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, 200, as)
}

func (s *Server) pasteJob(w http.ResponseWriter, r *http.Request) {
	uid, ok := s.owner(w, r)
	if !ok {
		return
	}
	var in core.PasteInput
	if !decode(w, r, &in) {
		return
	}
	id, err := s.Core.PasteJob(r.Context(), uid, in)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, 201, map[string]string{"event_id": id})
}

func (s *Server) captureJob(w http.ResponseWriter, r *http.Request) {
	uid, ok := s.owner(w, r)
	if !ok {
		return
	}
	var in core.CaptureInput
	if !decode(w, r, &in) {
		return
	}
	res, err := s.Core.CaptureJob(r.Context(), uid, in)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, 201, res)
}

func (s *Server) getTailoring(w http.ResponseWriter, r *http.Request) {
	uid, ok := s.owner(w, r)
	if !ok {
		return
	}
	t, err := s.Core.GetTailoring(r.Context(), uid, r.PathValue("event_id"))
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, 200, t)
}

func (s *Server) renderTailoring(w http.ResponseWriter, r *http.Request) {
	uid, ok := s.owner(w, r)
	if !ok {
		return
	}
	var body struct {
		Choices map[string]int `json:"choices"`
		Alts    map[string]int `json:"alts"`
	}
	if !decode(w, r, &body) {
		return
	}
	res, err := s.Core.RenderTailoring(r.Context(), uid, r.PathValue("event_id"), body.Choices, body.Alts)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, 200, res)
}

// steerBullet is tailor v2's live row on the fast model. At most 30 a minute per user: each is a Cerebras call and
// a Gemini claim check, and the money share is the real bound.
func (s *Server) steerBullet(w http.ResponseWriter, r *http.Request) {
	uid, ok := s.owner(w, r)
	if !ok {
		return
	}
	var in struct {
		BulletID    string `json:"bullet_id"`
		Requirement int    `json:"requirement"`
		Mode        string `json:"mode"`
	}
	if !decode(w, r, &in) {
		return
	}
	if !s.Limits.Allow("steer:"+uid, 30, time.Minute) {
		fail(w, "rate_limited", "at most 30 live rewrites a minute")
		return
	}
	if in.Mode == "" {
		in.Mode = "steer"
	}
	raw, err := s.Core.SteerBullet(r.Context(), uid, r.PathValue("event_id"), in.BulletID, in.Requirement, in.Mode)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(raw)
}

// coverStream relays tailor's cover note events as server-sent events.
// coverWarm starts the tailor's warm-up when the Cover tab opens: answered at once, at most once a minute per
// user, the warm-up itself in the background (it never fails the page).
func (s *Server) coverWarm(w http.ResponseWriter, r *http.Request) {
	uid, ok := s.owner(w, r)
	if !ok {
		return
	}
	warm, can := s.Core.Cover.(interface{ WarmCover(context.Context) error })
	if can && s.Limits.Allow("coverwarm:"+uid, 1, wakeWindow) {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			if err := warm.WarmCover(ctx); err != nil {
				slog.Warn("cover warm", "err", err)
			}
		}()
	}
	w.WriteHeader(http.StatusNoContent)
}

// coverResearch starts the company search for an opened job (the web asks after a short dwell), so the Cover's
// first word does not wait for it. At most 30 an hour per user; the tailor also stops once half the user's cover
// calls today are spent. Its answer is a state only, never facts.
func (s *Server) coverResearch(w http.ResponseWriter, r *http.Request) {
	uid, ok := s.owner(w, r)
	if !ok {
		return
	}
	eid := r.PathValue("event_id")
	if !eventIDOK(eid) {
		writeJSON(w, 400, map[string]string{"error": "invalid", "message": "bad job id"})
		return
	}
	res, can := s.Core.Cover.(interface {
		CoverResearch(context.Context, string, string) (string, error)
	})
	if !can || !s.Limits.Allow("coverresearch:"+uid, 30, time.Hour) {
		writeJSON(w, 200, map[string]string{"state": "skipped"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	state, err := res.CoverResearch(ctx, uid, eid)
	if err != nil {
		slog.Warn("cover research", "err", err)
		state = "error"
	}
	writeJSON(w, 200, map[string]string{"state": state})
}

func eventIDOK(id string) bool {
	if id == "" || len(id) > 64 {
		return false
	}
	for _, c := range id {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

func (s *Server) coverStream(w http.ResponseWriter, r *http.Request) {
	uid, ok := s.owner(w, r)
	if !ok {
		return
	}
	// POST carries the dials and from (the kept letter text) in a JSON body. GET takes the dials only:
	// the letter text never rides in a URL, which request logs keep (e2e-live #9).
	d := store.CoverDials{Warmth: 0.5, Technical: 0.5, Length: 0.5}
	from := ""
	var edit core.CoverEdit
	if r.Method == http.MethodPost {
		var in struct {
			Warmth, Technical, Length *float64
			From                      string `json:"from"`
			// Spaceship batch 2: rewrite one sentence (from = the text before it), restore a text, or prefetch.
			Mode  string `json:"mode"`
			After string `json:"after"`
			// Cover v3: the owner asked for a new draft (Regenerate). Without it a first open serves the stored letter.
			Fresh bool `json:"fresh"`
			// Cover v3 C2+C3 lean: the paragraph to rewrite (between from and after), the axis and the pull.
			Para string  `json:"para"`
			Axis *int    `json:"axis"`
			Pull float64 `json:"pull"`
			// Cover v4 aim: the span is para; the evidence to use instead.
			Evidence string `json:"evidence"`
			// Cover v4, the bar #7: bullet ids the owner chose in earlier letters (a first draft leads with them).
			Prefer []string `json:"prefer"`
			// Cover v4 D1: the outline the owner settled on.
			Plan []core.PlanPara `json:"plan"`
			// Cover v4 F emphasis: the owner's themes.
			Themes []core.Theme `json:"themes"`
			// Cover v5: a first draft on Cerebras once the day's letters are spent.
			Fast bool `json:"fast"`
			// Cover v7 select: the owner's locked sentences.
			Locked []string `json:"locked"`
			// Spaceship parity: key phrases and controls steering a note continuation.
			Leads    []tailor.Lead    `json:"leads"`
			Controls []tailor.Control `json:"controls"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&in); err != nil {
			fail(w, "invalid", "the body must be JSON: warmth, technical, length, from")
			return
		}
		for _, f := range []struct {
			v   *float64
			dst *float64
		}{{in.Warmth, &d.Warmth}, {in.Technical, &d.Technical}, {in.Length, &d.Length}} {
			if f.v != nil {
				*f.dst = *f.v
			}
		}
		from = in.From
		edit.Mode, edit.After, edit.Fresh, edit.Fast, edit.Locked = in.Mode, in.After, in.Fresh, in.Fast, in.Locked
		edit.Leads, edit.Controls = in.Leads, in.Controls
		edit.Para, edit.Axis, edit.Pull, edit.Evidence, edit.Prefer, edit.Plan, edit.Themes = in.Para, -1, in.Pull, in.Evidence, in.Prefer, in.Plan, in.Themes
		if in.Axis != nil {
			edit.Axis = *in.Axis
		}
	} else {
		q := r.URL.Query()
		if q.Has("from") {
			fail(w, "invalid", "send from in a POST body, not the URL")
			return
		}
		for _, f := range []struct {
			name string
			dst  *float64
		}{{"warmth", &d.Warmth}, {"technical", &d.Technical}, {"length", &d.Length}} {
			if v := q.Get(f.name); v != "" {
				x, err := strconv.ParseFloat(v, 64)
				if err != nil {
					fail(w, "invalid", f.name+" must be a number")
					return
				}
				*f.dst = x
			}
		}
	}
	// A generation outlives any server-wide write deadline; core caps it.
	rc := http.NewResponseController(w)
	_ = rc.SetWriteDeadline(time.Time{})
	started := false
	emit := func(event string, data []byte) error {
		if !started {
			started = true
			h := w.Header()
			h.Set("Content-Type", "text/event-stream")
			h.Set("Cache-Control", "no-cache")
			h.Set("X-Accel-Buffering", "no")
			w.WriteHeader(200)
		}
		// Payloads are single-line JSON, but split defensively so a newline
		// cannot end the event early.
		if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, strings.ReplaceAll(string(data), "\n", "\ndata: ")); err != nil {
			return err
		}
		return rc.Flush()
	}
	edit.Prefix = from
	err := s.Core.StreamCoverEdit(r.Context(), uid, r.PathValue("event_id"), d, edit, emit)
	if err != nil {
		if !started {
			writeErr(w, r, err)
			return
		}
		// Headers are gone; the best left is a terminal error event.
		var ce *core.Error
		if errors.As(err, &ce) {
			b, _ := json.Marshal(map[string]string{"code": ce.Code, "message": ce.Message})
			_ = emit("error", b)
		}
	}
}

// --- deadlines calendar (JR-27)

func (s *Server) newCalendarToken(w http.ResponseWriter, r *http.Request) {
	uid, ok := s.owner(w, r)
	if !ok {
		return
	}
	tok, err := s.Core.NewCalendarToken(r.Context(), uid)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, 200, map[string]string{"token": tok, "path": "/calendar/" + tok + ".ics"})
}

func (s *Server) dropCalendarToken(w http.ResponseWriter, r *http.Request) {
	uid, ok := s.owner(w, r)
	if !ok {
		return
	}
	if err := s.Core.DropCalendarToken(r.Context(), uid); err != nil {
		writeErr(w, r, err)
		return
	}
	w.WriteHeader(204)
}

// calendarFeed needs no sign-in: calendar apps cannot send one, so the
// token in the URL is the credential (POST /calendar/token rotates it).
func (s *Server) calendarFeed(w http.ResponseWriter, r *http.Request) {
	tok, ok := strings.CutSuffix(r.PathValue("file"), ".ics")
	if !ok {
		fail(w, "not_found", "no such calendar")
		return
	}
	b, err := s.Core.CalendarFeed(r.Context(), tok)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
	// The URL is a secret: keep it out of shared caches and Referer headers.
	w.Header().Set("Cache-Control", "private, max-age=900")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.WriteHeader(200)
	w.Write(b)
}

// --- company watch (JR-29a)

func (s *Server) watchCompany(on bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		uid, ok := s.owner(w, r)
		if !ok {
			return
		}
		if err := s.Core.WatchCompany(r.Context(), uid, r.PathValue("id"), on); err != nil {
			writeErr(w, r, err)
			return
		}
		w.WriteHeader(204)
	}
}

func (s *Server) watchedCompanies(w http.ResponseWriter, r *http.Request) {
	uid, ok := s.owner(w, r)
	if !ok {
		return
	}
	ids, err := s.Core.WatchedCompanies(r.Context(), uid)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, 200, map[string][]string{"ids": ids})
}

func (s *Server) device(add bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		uid, ok := s.owner(w, r)
		if !ok {
			return
		}
		var in struct {
			Token string `json:"fcm_token"`
		}
		if !decode(w, r, &in) {
			return
		}
		var err error
		if add {
			err = s.Core.RegisterDevice(r.Context(), uid, in.Token)
		} else {
			err = s.Core.DropDevice(r.Context(), uid, in.Token)
		}
		if err != nil {
			writeErr(w, r, err)
			return
		}
		w.WriteHeader(204)
	}
}

// pushTick is the scheduler's: ladder-ready and closing-soon pushes. Like
// /admin/expire it takes the scheduler's OIDC token or the owner.
func (s *Server) pushTick(w http.ResponseWriter, r *http.Request) {
	scheduler := s.Push.Audience != "" && s.Push.Check(r) == nil
	if !scheduler {
		if _, ok := s.owner(w, r); !ok {
			return
		}
	}
	if s.Notify == nil {
		writeJSON(w, 200, map[string]int{"ladder": 0, "closing": 0})
		return
	}
	ladder, closing, err := s.Notify.Tick(r.Context())
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, 200, map[string]int{"ladder": ladder, "closing": closing})
}

// refill queues the inbox fill; a failure is logged and the change stands.
func (s *Server) refill(r *http.Request, uid string) {
	if s.Refill == nil {
		return
	}
	if err := s.Refill(r.Context(), uid); err != nil {
		slog.Error("queue refill failed", "path", logPath(r.URL.Path), "err", err)
	}
}
