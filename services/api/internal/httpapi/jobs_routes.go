package httpapi

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/esharif20/wavelength/services/api/internal/companysig"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/core"
	"github.com/esharif20/wavelength/services/api/internal/coverage"
	"github.com/esharif20/wavelength/services/api/internal/families"
	"github.com/esharif20/wavelength/services/api/internal/fill"

	"github.com/esharif20/wavelength/services/api/internal/activity"
	"github.com/esharif20/wavelength/services/api/internal/hiring"
	"github.com/esharif20/wavelength/services/api/internal/market"
	"github.com/esharif20/wavelength/services/api/internal/search"
	"github.com/esharif20/wavelength/services/api/internal/spokes"
)

// JobsRoutes are the Job Radar read endpoints (lane jobs, JR-20). They are
// profile-scoped and owner-only; sandbox tokens are refused.
type JobsRoutes struct {
	Search   *search.Service
	Activity *activity.Service
	Market   *market.Service
	Archive  *search.Archive
	Hiring   *hiring.Service
	// Fill is the inbox fill (JR-41); nil leaves POST /profile/fill out.
	Fill *fill.Filler
	// Spokes are the owner's own steering spokes (JR-49); nil leaves
	// /profile/spokes out and the inbox without dots.
	Spokes *spokes.Service
	// Discover finds a company no source covers (coverage); nil leaves
	// POST /discover out.
	Discover interface {
		Names(ctx context.Context, names []string) ([]coverage.Seek, error)
	}
	// Families builds the role families each night (with /admin/calibrate);
	// nil leaves GET /market/families out.
	Families *families.Builder
	// Companies serves GET /companies/signals (size band, hiring growth,
	// boards); nil leaves it out.
	Companies *companysig.Service
}

// Register is appended to Server.Extra.
func (j *JobsRoutes) Register(s *Server, m *http.ServeMux) {
	if j.Spokes != nil {
		s.InboxDots = j.Spokes.Dots
		m.HandleFunc("POST /profile/spokes", func(w http.ResponseWriter, r *http.Request) {
			uid, ok := s.owner(w, r)
			if !ok {
				return
			}
			// text, when given, is what is embedded (an acronym spelled
			// out, or an aim expansion); the chip keeps label.
			var b struct {
				Label string `json:"label"`
				Text  string `json:"text"`
			}
			if !decode(w, r, &b) {
				return
			}
			res, err := j.Spokes.Add(r.Context(), uid, b.Label, b.Text)
			if err != nil {
				writeErr(w, r, err)
				return
			}
			s.refill(r, uid) // a new spoke can open the gate to more jobs
			writeJSON(w, 201, res)
		})
		// GET /profile/spokes/preview?label= is the live preview while a
		// phrase is typed (JR-58): how many open jobs the phrase would let
		// through the gate under the owner's rules, and the closest three.
		m.HandleFunc("GET /profile/spokes/preview", func(w http.ResponseWriter, r *http.Request) {
			uid, ok := s.owner(w, r)
			if !ok {
				return
			}
			res, err := j.Spokes.Preview(r.Context(), uid, r.URL.Query().Get("label"))
			if err != nil {
				writeErr(w, r, err)
				return
			}
			writeJSON(w, 200, res)
		})
		// POST /profile/aim/propose {text} reads a sentence about what the
		// owner is open to into proposed phrases (tier, weight, preview)
		// and role types. It writes nothing: each is saved only when the
		// owner confirms it.
		m.HandleFunc("POST /profile/aim/propose", func(w http.ResponseWriter, r *http.Request) {
			uid, ok := s.owner(w, r)
			if !ok {
				return
			}
			var b struct {
				Text string `json:"text"`
			}
			if !decode(w, r, &b) {
				return
			}
			res, err := j.Spokes.Propose(r.Context(), uid, b.Text)
			if err != nil {
				writeErr(w, r, err)
				return
			}
			writeJSON(w, 200, res)
		})
		m.HandleFunc("DELETE /profile/spokes/{id}", func(w http.ResponseWriter, r *http.Request) {
			uid, ok := s.owner(w, r)
			if !ok {
				return
			}
			if err := j.Spokes.Delete(r.Context(), uid, r.PathValue("id")); err != nil {
				writeErr(w, r, err)
				return
			}
			s.refill(r, uid)
			w.WriteHeader(204)
		})
	}
	if j.Spokes != nil {
		// The avoid list (JR-59): phrases of jobs the owner does not want.
		m.HandleFunc("POST /profile/avoid", func(w http.ResponseWriter, r *http.Request) {
			uid, ok := s.owner(w, r)
			if !ok {
				return
			}
			var b struct {
				Label string `json:"label"`
			}
			if !decode(w, r, &b) {
				return
			}
			a, err := j.Spokes.AddAvoid(r.Context(), uid, b.Label)
			if err != nil {
				writeErr(w, r, err)
				return
			}
			s.refill(r, uid)
			writeJSON(w, 201, a)
		})
		m.HandleFunc("DELETE /profile/avoid/{id}", func(w http.ResponseWriter, r *http.Request) {
			uid, ok := s.owner(w, r)
			if !ok {
				return
			}
			if err := s.Core.DeleteAvoid(r.Context(), uid, r.PathValue("id")); err != nil {
				writeErr(w, r, err)
				return
			}
			s.refill(r, uid)
			w.WriteHeader(204)
		})
	}
	if j.Fill != nil {
		// POST /profile/fill re-runs the inbox fill; ?dry_run=1 only lists
		// the top picks (titles and scores) and delivers nothing.
		m.HandleFunc("POST /profile/fill", func(w http.ResponseWriter, r *http.Request) {
			uid, ok := s.owner(w, r)
			if !ok {
				return
			}
			res, err := j.Fill.Run(r.Context(), uid, r.URL.Query().Get("dry_run") != "1")
			if err != nil {
				writeErr(w, r, err)
				return
			}
			writeJSON(w, 200, res)
		})
	}
	// POST /discover {q} after a search that named no covered company, or
	// {company} from Profile's "Watch a company": ingest probes the public
	// boards for the names, follows a verified board and polls it once.
	if j.Discover != nil {
		m.HandleFunc("POST /discover", func(w http.ResponseWriter, r *http.Request) {
			if _, ok := s.owner(w, r); !ok {
				return
			}
			var b struct {
				Q       string `json:"q"`
				Company string `json:"company"`
			}
			if !decode(w, r, &b) {
				return
			}
			names := []string{}
			switch {
			case len(b.Company) > 80 || len(b.Q) > 200:
				writeErr(w, r, &core.Error{Code: "invalid", Message: "q is at most 200 characters, company 80"})
				return
			case b.Company != "":
				names = []string{b.Company}
			case b.Q != "":
				c, err := j.Search.Candidates(r.Context(), b.Q)
				if err != nil {
					writeErr(w, r, err)
					return
				}
				names = append(names, c...)
			default:
				writeErr(w, r, &core.Error{Code: "invalid", Message: "q or company is required"})
				return
			}
			results := []coverage.Seek{}
			if len(names) > 0 {
				var err error
				if results, err = j.Discover.Names(r.Context(), names); err != nil {
					slog.ErrorContext(r.Context(), "discover", "err", err)
					writeJSON(w, 503, map[string]string{"code": "unavailable", "message": "could not look for the company; try again"})
					return
				}
			}
			writeJSON(w, 200, map[string]any{"names": names, "results": results})
		})
	}
	m.HandleFunc("POST /search", func(w http.ResponseWriter, r *http.Request) {
		uid, ok := s.owner(w, r)
		if !ok {
			return
		}
		var q search.Query
		if !decode(w, r, &q) {
			return
		}
		res, err := j.Search.Search(r.Context(), uid, q)
		if err != nil {
			writeErr(w, r, err)
			return
		}
		// Server-Timing: each stage of the search, then the JSON encode,
		// so a slow search says where its time went.
		t := time.Now()
		body, err := json.Marshal(res)
		if err != nil {
			writeErr(w, r, err)
			return
		}
		var st []string
		for _, s := range res.Stages {
			st = append(st, fmt.Sprintf("%s;dur=%.1f", s.Name, s.Ms))
		}
		st = append(st, fmt.Sprintf("encode;dur=%.1f", float64(time.Since(t).Microseconds())/1000))
		w.Header().Set("Server-Timing", strings.Join(st, ", "))
		w.Header().Set("Access-Control-Expose-Headers", "Server-Timing")
		w.Header().Set("Content-Type", "application/json")
		writeGzip(w, r, append(body, '\n'))
	})
	// GET /search/read?q=: how the query would be read (chips) and up to 5
	// completions from the archive, for the box as the owner types. No
	// embedding, so it is cheap.
	m.HandleFunc("GET /search/read", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := s.owner(w, r); !ok {
			return
		}
		res, err := j.Search.ReadQuery(r.Context(), r.URL.Query().Get("q"))
		if err != nil {
			writeErr(w, r, err)
			return
		}
		writeJSON(w, 200, res)
	})
	// GET /search/{id}/new: jobs delivered to a recent search (JR-66) since
	// the owner last looked; reading marks them seen.
	m.HandleFunc("GET /search/{id}/new", func(w http.ResponseWriter, r *http.Request) {
		uid, ok := s.owner(w, r)
		if !ok {
			return
		}
		res, err := s.Core.NewForSearch(r.Context(), uid, r.PathValue("id"))
		if err != nil {
			writeErr(w, r, err)
			return
		}
		writeJSON(w, 200, res)
	})
	// GET /activity/summary: today's uncapped funnel (JR-69).
	m.HandleFunc("GET /activity/summary", func(w http.ResponseWriter, r *http.Request) {
		uid, ok := s.owner(w, r)
		if !ok {
			return
		}
		res, err := j.Activity.Summary(r.Context(), uid)
		if err != nil {
			writeErr(w, r, err)
			return
		}
		writeJSON(w, 200, res)
	})
	// POST /labels {event_id, verdict}: the owner's verdict on a job, e.g.
	// "show anyway" on a hidden one (JR-69); GET /labels lists them.
	m.HandleFunc("POST /labels", func(w http.ResponseWriter, r *http.Request) {
		uid, ok := s.owner(w, r)
		if !ok {
			return
		}
		var b struct {
			EventID string `json:"event_id"`
			Verdict string `json:"verdict"`
		}
		if !decode(w, r, &b) {
			return
		}
		l, err := s.Core.PutLabel(r.Context(), uid, b.EventID, b.Verdict)
		if err != nil {
			writeErr(w, r, err)
			return
		}
		writeJSON(w, 200, l)
	})
	m.HandleFunc("GET /labels", func(w http.ResponseWriter, r *http.Request) {
		uid, ok := s.owner(w, r)
		if !ok {
			return
		}
		ls, err := s.Core.Store.ListLabels(r.Context(), uid)
		if err != nil {
			writeErr(w, r, err)
			return
		}
		writeJSON(w, 200, map[string]any{"labels": ls})
	})
	m.HandleFunc("GET /activity", func(w http.ResponseWriter, r *http.Request) {
		uid, ok := s.owner(w, r)
		if !ok {
			return
		}
		res, err := j.Activity.Activity(r.Context(), uid)
		if err != nil {
			writeErr(w, r, err)
			return
		}
		writeJSON(w, 200, res)
	})
	// Per-source health for the page and for ops: freshness, breakers and
	// today's opened/closed counts, computed from the same source docs.
	m.HandleFunc("GET /sources/health", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := s.owner(w, r); !ok {
			return
		}
		res, err := j.Activity.SourcesHealth(r.Context())
		if err != nil {
			writeErr(w, r, err)
			return
		}
		writeJSON(w, 200, res)
	})
	if j.Companies != nil {
		// Every archived company's facts, by company id: the page loads it
		// once and puts a size and growth chip on each job row.
		m.HandleFunc("GET /companies/signals", func(w http.ResponseWriter, r *http.Request) {
			if _, ok := s.owner(w, r); !ok {
				return
			}
			sigs, err := j.Companies.Signals(r.Context())
			if err != nil {
				writeErr(w, r, err)
				return
			}
			writeJSON(w, 200, map[string]any{"signals": sigs})
		})
	}
	m.HandleFunc("GET /market", func(w http.ResponseWriter, r *http.Request) {
		uid, ok := s.owner(w, r)
		if !ok {
			return
		}
		res, err := j.Market.Market(r.Context(), uid, r.URL.Query().Get("scope"))
		if err != nil {
			writeErr(w, r, err)
			return
		}
		writeJSON(w, 200, res)
	})
	m.HandleFunc("GET /market/next", func(w http.ResponseWriter, r *http.Request) {
		uid, ok := s.owner(w, r)
		if !ok {
			return
		}
		res, err := j.Market.Next(r.Context(), uid)
		if err != nil {
			writeErr(w, r, err)
			return
		}
		writeJSON(w, 200, res)
	})
	if j.Families != nil {
		m.HandleFunc("GET /market/families", func(w http.ResponseWriter, r *http.Request) {
			uid, ok := s.owner(w, r)
			if !ok {
				return
			}
			// Before the first night's build the first open builds it (inside
			// the same daily call cap).
			set, _, err := j.Families.Daily(r.Context(), false)
			if err != nil {
				writeErr(w, r, err)
				return
			}
			res, err := j.Market.Mine(r.Context(), uid, set)
			if err != nil {
				writeErr(w, r, err)
				return
			}
			writeJSON(w, 200, res)
		})
	}
	m.HandleFunc("POST /check-now", func(w http.ResponseWriter, r *http.Request) {
		uid, ok := s.owner(w, r)
		if !ok {
			return
		}
		if err := j.Activity.CheckNow(r.Context(), uid); err != nil {
			writeErr(w, r, err)
			return
		}
		writeJSON(w, 202, map[string]bool{"started": true})
	})
	m.HandleFunc("POST /push/job-vectors", j.pushJobVector(s))
	m.HandleFunc("POST /push/signals", j.pushSignals(s))
	if j.Fill != nil {
		m.HandleFunc("POST /push/fill", j.pushFill(s))
	}
	// Nightly (Cloud Scheduler as PUSH_SA, or the owner): every job
	// subscription's bar is recalibrated to its k-th best job of the month
	// as the archive now is. The scan is warmed first: calibration on a
	// profile save never waits for a cold scan, it keeps the bar until here.
	m.HandleFunc("POST /admin/calibrate", func(w http.ResponseWriter, r *http.Request) {
		if !(s.Push.Audience != "" && s.Push.Check(r) == nil) {
			if _, ok := s.owner(w, r); !ok {
				return
			}
		}
		if _, err := j.Archive.Recent(r.Context(), search.RecentDays); err != nil {
			writeErr(w, r, err)
			return
		}
		n, err := s.Core.Recalibrate(r.Context())
		if err != nil {
			writeErr(w, r, err)
			return
		}
		out := map[string]int{"recalibrated": n}
		// The role families ride the same nightly call: the archive scan is
		// warm. A failed build keeps yesterday's and does not fail the bars.
		if j.Families != nil {
			if set, built, err := j.Families.Daily(r.Context(), false); err != nil {
				slog.Warn("families build", "err", err)
			} else if built {
				out["families"], out["family_calls"] = len(set.Families), set.Calls
			}
		}
		writeJSON(w, 200, out)
	})
	// Cloud Scheduler calls this after each ingest tick slot (as PUSH_SA,
	// the /admin/expire check); the owner may call it too.
	m.HandleFunc("POST /admin/pack-jobs", func(w http.ResponseWriter, r *http.Request) {
		if !(s.Push.Audience != "" && s.Push.Check(r) == nil) {
			if _, ok := s.owner(w, r); !ok {
				return
			}
		}
		days, err := j.Archive.Pack(r.Context(), search.MaxDays)
		if err != nil {
			writeErr(w, r, err)
			return
		}
		if days == nil {
			days = []string{}
		}
		writeJSON(w, 200, map[string][]string{"packed": days})
	})
}

// pushJobVector archives one events.embedded job Event. The object is
// written before the push is acked; a failed write returns 503 so Pub/Sub
// retries, and a redelivery overwrites the same object.
func (j *JobsRoutes) pushJobVector(s *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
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
		var raw rawJSON
		if err := decodePush(r, &env.Message.Data, &env, &raw); err != nil {
			slog.Error("dropping malformed job-vectors message", "message_id", env.Message.MessageID, "err", err)
			w.WriteHeader(204)
			return
		}
		job, ok, err := search.JobFromEvent(raw)
		if err != nil {
			slog.Error("dropping malformed job event", "message_id", env.Message.MessageID, "err", err)
			w.WriteHeader(204)
			return
		}
		if !ok {
			w.WriteHeader(204)
			return
		}
		// A re-keyed posting (core.Rekey) is a refresh of its live twin, and
		// a closing of an id still open under another is ignored.
		id, life, drop, err := s.Core.Rekey(r.Context(), job.EventID, job.Lifecycle, job.URL)
		if err != nil {
			slog.Warn("job vector re-key check failed, will retry", "event_id", job.EventID, "err", err)
			fail(w, "unavailable", "re-key check failed")
			return
		}
		if drop {
			w.WriteHeader(204)
			return
		}
		job.EventID, job.Lifecycle = id, life
		if err := j.Archive.Put(r.Context(), job); err != nil {
			slog.Warn("archive job vector failed, will retry", "event_id", job.EventID, "err", err)
			fail(w, "unavailable", "archive write failed")
			return
		}
		w.WriteHeader(204)
	}
}

// pushSignals takes the signals topic: hiring_soon Events become a
// Delivery for each watcher. A storage error returns 503 so Pub/Sub
// retries; Delivery ids make the retry harmless.
func (j *JobsRoutes) pushSignals(s *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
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
		var raw rawJSON
		if err := decodePush(r, &env.Message.Data, &env, &raw); err != nil {
			slog.Error("dropping malformed signals message", "message_id", env.Message.MessageID, "err", err)
			w.WriteHeader(204)
			return
		}
		n, err := j.Hiring.Handle(r.Context(), raw)
		switch {
		case errors.Is(err, hiring.ErrMalformed):
			slog.Error("dropping malformed signals event", "message_id", env.Message.MessageID)
		case err != nil:
			slog.Warn("hiring_soon delivery failed, will retry", "message_id", env.Message.MessageID, "err", err)
			fail(w, "unavailable", "delivery write failed")
			return
		case n > 0:
			slog.Info("hiring_soon delivered", "deliveries", n)
		}
		w.WriteHeader(204)
	}
}

// rawJSON keeps the decoded push data as bytes.
type rawJSON []byte

func (r *rawJSON) UnmarshalJSON(b []byte) error {
	*r = append((*r)[:0], b...)
	return nil
}

// Publisher sends one Pub/Sub message.
type Publisher interface {
	Publish(ctx context.Context, data []byte) error
}

type fillRequest struct {
	UID string `json:"uid"`
}

// QueueFill asks for uid's inbox fill (JR-41) on the profile.fill topic.
func QueueFill(ctx context.Context, p Publisher, uid string) error {
	b, _ := json.Marshal(fillRequest{UID: uid})
	return p.Publish(ctx, b)
}

// pushFill runs one queued inbox fill. A malformed message or a profile
// that is gone is acked (retrying cannot help); any other failure is 503 so
// Pub/Sub retries, which is safe as the fill skips jobs already delivered.
func (j *JobsRoutes) pushFill(s *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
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
		var req fillRequest
		if err := decodePush(r, &env.Message.Data, &env, &req); err != nil || req.UID == "" {
			slog.Error("dropping malformed fill message", "message_id", env.Message.MessageID)
			w.WriteHeader(204)
			return
		}
		res, skipped, err := j.Fill.RunQueued(r.Context(), req.UID)
		var ce *core.Error
		switch {
		case errors.As(err, &ce) && ce.Code == "not_found":
			w.WriteHeader(204)
		case err != nil:
			slog.Warn("fill failed, will retry", "message_id", env.Message.MessageID, "err", err)
			w.WriteHeader(503)
		case skipped:
			slog.Info("fill skipped: this profile state was already filled", "message_id", env.Message.MessageID)
			w.WriteHeader(204)
		default:
			slog.Info("fill done", "open", res.Stats.Open, "passed_rules", res.Stats.PassedRules, "above_bar", res.Stats.AboveBar, "picked", res.Stats.Picked, "delivered", res.Delivered)
			w.WriteHeader(204)
		}
	}
}

// writeGzip writes a 200 body, gzipped when the client takes gzip and it
// is worth it. Cloud Run does not compress, and a search answer is
// hundreds of kB of repetitive JSON.
func writeGzip(w http.ResponseWriter, r *http.Request, body []byte) {
	w.Header().Add("Vary", "Accept-Encoding")
	if len(body) < 1024 || !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		w.WriteHeader(200)
		_, _ = w.Write(body)
		return
	}
	w.Header().Set("Content-Encoding", "gzip")
	w.WriteHeader(200)
	zw, _ := gzip.NewWriterLevel(w, gzip.BestSpeed)
	_, _ = zw.Write(body)
	_ = zw.Close()
}
