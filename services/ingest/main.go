// Command ingest publishes Events to events.raw: POST /replay for demos,
// POST /push/lab-run (Pub/Sub lab.runs) for Lab runs, and POST /tick (Cloud
// Scheduler every 15 min) for the Job Radar poll.
package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"os"
	"strconv"
	"sync"
	"time"

	"cloud.google.com/go/firestore"
	"cloud.google.com/go/pubsub/v2"
	"cloud.google.com/go/storage"

	"github.com/esharif20/wavelength/libs/go/skills"
	"github.com/esharif20/wavelength/services/ingest/internal/discover"
	"github.com/esharif20/wavelength/services/ingest/internal/fetch"
	"github.com/esharif20/wavelength/services/ingest/internal/jobs"
	"github.com/esharif20/wavelength/services/ingest/internal/pipeline"
	"github.com/esharif20/wavelength/services/ingest/internal/radar"
	"github.com/esharif20/wavelength/services/ingest/internal/replay"
	"github.com/esharif20/wavelength/services/ingest/internal/signals"
	"github.com/esharif20/wavelength/services/ingest/internal/store"
)

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

type psPublisher struct{ p *pubsub.Publisher }

func (p psPublisher) Publish(ctx context.Context, data []byte) error {
	_, err := p.p.Publish(ctx, &pubsub.Message{Data: data}).Get(ctx)
	return err
}

// indexPublisher sends job.upserted and job.closed with ordering keys.
type indexPublisher map[string]*pubsub.Publisher

func (ix indexPublisher) PublishOrdered(ctx context.Context, topic, key string, data []byte) error {
	p := ix[topic]
	if p == nil {
		return nil
	}
	_, err := p.Publish(ctx, &pubsub.Message{Data: data, OrderingKey: key}).Get(ctx)
	if err != nil {
		// A failed ordered publish pauses its key; resume so the next poll
		// can send it again.
		p.ResumePublish(key)
	}
	return err
}

type server struct {
	pub     replay.Publisher
	events  []replay.Event
	loadErr error

	mu   sync.Mutex
	runs map[string]bool // Lab run ids already started, so a redelivered lab.runs message does not replay twice

	ticker *radar.Ticker
	// raw is the GCS store of polled postings (nil when RAW_BUCKET is unset).
	raw *store.Raw
	// dlqSub pulls ingest.dlq for POST /dlq/replay ("" turns it off).
	dlq    *pubsub.Client
	dlqSub string
	// learner probes ATS boards for companies the baselines showed (JR-39).
	learner *discover.Learner
	// seeker finds a company by name for a search or the owner (coverage).
	seeker *discover.Seeker
	// signals polls company signal sources after the boards (JR-22).
	signals *signals.Ticker
	// ticking drops a tick that overlaps a running one: two polls of one
	// board at once would race on its stored validators.
	ticking sync.Mutex
	// lease does the same across instances: ingest runs up to two so a
	// Lab replay never waits behind a tick that pins one instance's CPU.
	lease interface {
		Acquire(ctx context.Context, holder string, ttl time.Duration) (bool, error)
		Release(ctx context.Context, holder string) error
	}
}

// tick runs one Job Radar poll. It answers 200 even when single sources
// failed (they retry on their interval) so the scheduler does not retry the
// whole tick; 409 means a tick is already running.
func (s *server) tick(w http.ResponseWriter, r *http.Request) {
	if !s.ticking.TryLock() {
		errJSON(w, 409, "invalid", "a tick is already running")
		return
	}
	defer s.ticking.Unlock()
	// The tick outlives a caller that hangs up (a restarted api locally);
	// otherwise half-polled sources are never recorded. tickLimit matches
	// the Scheduler attempt deadline.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), tickLimit)
	defer cancel()
	r = r.WithContext(ctx)
	if s.lease != nil {
		holder := fmt.Sprintf("%x", rand.Uint64())
		ok, err := s.lease.Acquire(ctx, holder, tickLimit)
		if err != nil {
			errJSON(w, 503, "unavailable", "tick lease: "+err.Error())
			return
		}
		if !ok {
			errJSON(w, 409, "invalid", "a tick is already running")
			return
		}
		defer func() {
			if err := s.lease.Release(context.WithoutCancel(ctx), holder); err != nil {
				slog.Error("release tick lease", "err", err)
			}
		}()
	}
	res, err := s.ticker.Tick(ctx)
	slog.Info("tick", "result", res, "err", err)
	if err != nil {
		errJSON(w, 503, "invalid", err.Error())
		return
	}
	// Signals are few small fetches; they get what is left of a short
	// window after the boards, so a tick stays inside its request timeout.
	out := struct {
		radar.Result
		Signals signals.Result `json:"signals"`
	}{Result: res}
	if s.signals != nil {
		sr, err := s.signals.Tick(r.Context(), time.Now().Add(signalBudget))
		slog.Info("signal tick", "result", sr, "err", err)
		if err != nil {
			sr.Errors = append(sr.Errors, err.Error())
		}
		out.Signals = sr
	}
	writeJSON(w, 200, out)
}

// tickLimit bounds a whole tick, boards and signals.
const tickLimit = 14 * time.Minute

// signalBudget bounds the signal sources' share of a tick.
const signalBudget = 2 * time.Minute

// discover probes public ATS boards (JR-39). An empty body runs over the
// baselines' missed and captured companies; {"companies":[{"id","name"}]}
// probes those now (the 'Follow this company' action).
func (s *server) discover(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Companies []discover.Target `json:"companies"`
	}
	if r.ContentLength != 0 {
		if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&in); err != nil {
			errJSON(w, 400, "invalid", "body must be {\"companies\":[{\"id\",\"name\"}]}")
			return
		}
		if len(in.Companies) > 50 {
			errJSON(w, 400, "invalid", "at most 50 companies")
			return
		}
	}
	rep, err := s.learner.Run(r.Context(), in.Companies)
	if err != nil {
		slog.Error("discover", "err", err, "probed", rep.Probed)
		errJSON(w, 500, "internal", "discover failed")
		return
	}
	slog.Info("discover", "targets", rep.Targets, "probed", rep.Probed, "learned", len(rep.Learned))
	writeJSON(w, 200, rep)
}

// discoverNames looks for companies by name: {"names":[...]} from the api,
// for a search that named a company no source covers, or the owner's
// "Watch a company". At most discover.MaxNames are probed per call and
// discover.DailyProbes a day; a found board is followed and polled now.
func (s *server) discoverNames(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Names []string `json:"names"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(&in); err != nil || len(in.Names) == 0 {
		errJSON(w, 400, "invalid", "body must be {\"names\":[...]}")
		return
	}
	for _, n := range in.Names {
		if len(n) > 80 {
			errJSON(w, 400, "invalid", "a name is at most 80 characters")
			return
		}
	}
	out, err := s.seeker.Seek(r.Context(), in.Names)
	if err != nil {
		slog.Error("discover names", "err", err, "done", len(out))
		errJSON(w, 500, "internal", "discover failed")
		return
	}
	for _, o := range out {
		slog.Info("discover name", "name", o.Name, "status", o.Status, "company", o.ID, "roles", o.Roles, "published", o.Published)
	}
	writeJSON(w, 200, map[string]any{"results": out})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func errJSON(w http.ResponseWriter, code int, c, msg string) {
	writeJSON(w, code, map[string]string{"code": c, "message": msg})
}

func (s *server) replay(w http.ResponseWriter, r *http.Request) {
	var req struct {
		RatePerS float64 `json:"rate_per_s"`
		Count    int     `json:"count"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.RatePerS <= 0 || req.Count <= 0 {
		errJSON(w, 400, "invalid", "body must be {rate_per_s>0, count>0}")
		return
	}
	if s.loadErr != nil {
		errJSON(w, 503, "invalid", "snapshot not loaded: "+s.loadErr.Error())
		return
	}
	res, err := replay.Replay(r.Context(), s.events, s.pub, replay.Config{RatePerS: req.RatePerS, Count: req.Count}, time.Now)
	if err != nil {
		errJSON(w, 500, "invalid", err.Error())
		return
	}
	writeJSON(w, 200, res)
}

// labRun handles a lab.runs push. It replays synchronously because Cloud Run
// throttles CPU after the response; the push subscription's ack deadline must
// cover count/rate_per_s.
func (s *server) labRun(w http.ResponseWriter, r *http.Request) {
	var push struct {
		Message struct {
			Data string `json:"data"`
		} `json:"message"`
	}
	var cfg struct {
		RunID    string  `json:"run_id"`
		Mode     string  `json:"mode"`
		K        int     `json:"k"`
		RatePerS float64 `json:"rate_per_s"`
		Count    int     `json:"count"`
	}
	raw, err := func() ([]byte, error) {
		if err := json.NewDecoder(r.Body).Decode(&push); err != nil {
			return nil, err
		}
		return base64.StdEncoding.DecodeString(push.Message.Data)
	}()
	if err == nil {
		err = json.Unmarshal(raw, &cfg)
	}
	if err != nil || cfg.RunID == "" || cfg.RatePerS <= 0 || cfg.Count <= 0 {
		// Permanent: ack so a malformed message is not retried forever.
		slog.Error("bad lab.runs message", "err", err, "cfg", cfg)
		w.WriteHeader(204)
		return
	}
	if s.loadErr != nil {
		slog.Error("snapshot not loaded", "err", s.loadErr)
		w.WriteHeader(503)
		return
	}
	s.mu.Lock()
	started := s.runs[cfg.RunID]
	s.runs[cfg.RunID] = true
	s.mu.Unlock()
	if started {
		w.WriteHeader(204)
		return
	}
	res, err := replay.Replay(r.Context(), s.events, s.pub, replay.Config{
		RatePerS: cfg.RatePerS, Count: cfg.Count,
		Run: &replay.RunInfo{RunID: cfg.RunID, Mode: cfg.Mode, K: cfg.K},
	}, time.Now)
	slog.Info("lab run replayed", "run_id", cfg.RunID, "published", res.Published, "skipped", res.Skipped, "err", err)
	// Ack even a partial replay: events already published carry the run id,
	// and a retry would publish them again.
	w.WriteHeader(204)
}

func main() {
	ctx := context.Background()
	client, err := pubsub.NewClient(ctx, env("GOOGLE_CLOUD_PROJECT", "wavelength-local"))
	if err != nil {
		slog.Error("pubsub client", "err", err)
		os.Exit(1)
	}
	p := client.Publisher(env("EVENTS_TOPIC", "events.raw"))
	// Small batching delay: published_at is stamped before Publish, so batching
	// time would show up as published→embedded latency.
	p.PublishSettings.DelayThreshold = time.Millisecond
	defer p.Stop()

	fs, err := firestore.NewClient(ctx, env("GOOGLE_CLOUD_PROJECT", "wavelength-local"))
	if err != nil {
		slog.Error("firestore client", "err", err)
		os.Exit(1)
	}
	defer fs.Close()
	budget, err := time.ParseDuration(env("TICK_BUDGET", "4m"))
	if err != nil {
		slog.Error("TICK_BUDGET", "err", err)
		os.Exit(1)
	}

	// Without the taxonomy jobs still publish, with empty skills; the
	// replay path does not need it.
	tax, err := skills.Load(env("SKILLS_FILE", "/radars/skills/tech.json"))
	if err != nil {
		slog.Error("skills taxonomy not loaded", "err", err)
	}

	// Company signals go on their own topic: they are not matched against
	// subscriptions, the api hands hiring_soon to the company's watchers.
	sp := client.Publisher(env("SIGNALS_TOPIC", "signals"))
	defer sp.Stop()
	emit := &signals.Emitter{Pub: psPublisher{sp}, Windows: store.Windows{C: fs}, Now: time.Now}
	companies := &store.Firestore{C: fs, CompaniesTTL: time.Hour}
	getter := fetch.New(env("INGEST_USER_AGENT", "wavelength-job-radar/1.0"))
	s := &server{pub: psPublisher{p}, runs: map[string]bool{}}
	pl := &pipeline.Pipeline{Pub: psPublisher{p}, Store: store.Events{C: fs}, Skills: tax, Now: time.Now}
	// The search index topics are on only when deploy names them: a poll
	// fails if a publish fails, so a topic that does not exist yet must
	// not be published to.
	if up, cl := os.Getenv("JOB_UPSERTED_TOPIC"), os.Getenv("JOB_CLOSED_TOPIC"); up != "" && cl != "" {
		ix := indexPublisher{}
		for name, t := range map[string]string{pipeline.TopicUpserted: up, pipeline.TopicClosed: cl} {
			ip := client.Publisher(t)
			ip.EnableMessageOrdering = true
			defer ip.Stop()
			ix[name] = ip
		}
		pl.Index = ix
	}
	pl.FirstEng = func(ctx context.Context, e jobs.Event) error {
		_, _, err := emit.Emit(ctx, signals.Signal{Type: signals.FirstEngPost, Source: signals.SrcIngest,
			EvidenceURL: e.URL, At: time.Now(), Title: "First engineering job: " + e.Title, Company: e.Company, Key: e.EventID})
		return err
	}
	s.ticker = &radar.Ticker{Store: companies, Getter: getter, Pipeline: pl, Now: time.Now, Budget: budget}
	// Failed fetches and parses go to the dead-letter topic; POST
	// /dlq/replay polls them again. Raw postings go to GCS for backfill.
	if t := os.Getenv("INGEST_DLQ_TOPIC"); t != "" {
		dp := client.Publisher(t)
		defer dp.Stop()
		s.ticker.DLQ = func(ctx context.Context, d radar.DeadLetter) error {
			b, err := json.Marshal(d)
			if err != nil {
				return err
			}
			return psPublisher{dp}.Publish(ctx, b)
		}
		s.dlq, s.dlqSub = client, env("INGEST_DLQ_SUBSCRIPTION", t+"-pull")
	}
	if b := os.Getenv("RAW_BUCKET"); b != "" {
		gcs, err := storage.NewClient(ctx)
		if err != nil {
			slog.Error("gcs client", "err", err)
			os.Exit(1)
		}
		defer gcs.Close()
		s.raw = &store.Raw{B: gcs.Bucket(b)}
		s.ticker.Raw = s.raw
	}
	s.lease = store.TickLease{C: fs}
	s.signals = &signals.Ticker{Store: companies, Getter: getter, Emit: emit, Now: time.Now}
	s.learner = &discover.Learner{Store: discover.Firestore{C: fs}, Prober: discover.Prober{Get: getter}, Now: time.Now}
	s.seeker = &discover.Seeker{Store: discover.Firestore{C: fs}, Prober: discover.Prober{Get: getter}, Now: time.Now,
		Poll: func(ctx context.Context, id, name string, b discover.Board) (int, int, error) {
			p, err := s.ticker.PollOne(ctx, radar.CompanyRow{ID: id, Name: name, ATSType: b.Type, ATSSlug: b.Slug, Fast: true})
			return p.Roles, p.Published, err
		}}
	if key := os.Getenv("COMPANIES_HOUSE_API_KEY"); key != "" {
		s.signals.CH = &signals.CHClient{Key: key}
	}
	path := env("SNAPSHOT_EVENTS", "/snapshot/events.jsonl")
	s.events, s.loadErr = replay.Load(path)
	slog.Info("snapshot", "path", path, "events", len(s.events), "err", s.loadErr)

	mux := http.NewServeMux()
	// Cloud Run's front end reserves paths ending in "z", so /healthz never reaches the container there.
	health := func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, 200, map[string]bool{"ok": true}) }
	mux.HandleFunc("GET /healthz", health)
	mux.HandleFunc("GET /health", health)
	mux.HandleFunc("POST /replay", s.replay)
	mux.HandleFunc("POST /push/lab-run", s.labRun)
	mux.HandleFunc("POST /tick", s.tick)
	mux.HandleFunc("POST /discover", s.discover)
	mux.HandleFunc("POST /discover/names", s.discoverNames)
	mux.HandleFunc("POST /dlq/replay", s.dlqReplay)
	mux.HandleFunc("POST /backfill", s.backfill)
	addr := ":" + env("PORT", "8003")
	slog.Info("ingest listening", "addr", addr)
	if err := http.ListenAndServe(addr, mux); err != nil {
		slog.Error("serve", "err", err)
		os.Exit(1)
	}
}

// dlqReplay pulls up to ?max= (default 50) dead letters from ingest.dlq and
// polls each named source again once. A message is acked when its source
// polled cleanly or is no longer pollable; a failing one is nacked, stays
// on the subscription and goes back to the DLQ topic via the next tick.
func (s *server) dlqReplay(w http.ResponseWriter, r *http.Request) {
	if s.dlq == nil {
		http.Error(w, "INGEST_DLQ_TOPIC not set", http.StatusNotImplemented)
		return
	}
	max := 50
	if v, err := strconv.Atoi(r.URL.Query().Get("max")); err == nil && v > 0 {
		max = v
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Minute)
	defer cancel()
	sub := s.dlq.Subscriber(s.dlqSub)
	sub.ReceiveSettings.MaxOutstandingMessages = 1
	var mu sync.Mutex
	seen := map[string]bool{}
	type row struct {
		Source  string `json:"source"`
		Outcome string `json:"outcome"`
		Error   string `json:"error,omitempty"`
	}
	var out []row
	n := 0
	// Receive returns when ctx ends; it is cancelled after max messages or
	// 20 s with nothing new.
	idle := time.AfterFunc(20*time.Second, cancel)
	err := sub.Receive(ctx, func(mctx context.Context, m *pubsub.Message) {
		idle.Reset(20 * time.Second)
		var d radar.DeadLetter
		if err := json.Unmarshal(m.Data, &d); err != nil {
			m.Ack() // not a dead letter we can act on
			return
		}
		mu.Lock()
		dup := seen[d.SourceID]
		seen[d.SourceID] = true
		n++
		if n >= max {
			cancel()
		}
		mu.Unlock()
		if dup {
			m.Ack()
			return
		}
		p, err := s.ticker.Repoll(mctx, d.SourceID)
		rw := row{Source: d.SourceID, Outcome: p.Outcome}
		if err != nil {
			rw.Error = err.Error()
			m.Nack()
		} else {
			m.Ack()
		}
		mu.Lock()
		out = append(out, rw)
		mu.Unlock()
	})
	if err != nil && ctx.Err() == nil {
		writeJSON(w, 500, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, 200, map[string]any{"replayed": out})
}

// backfill republishes a source's stored raw postings from ?since= (UTC
// date, default today) through the pipeline: ?source=greenhouse:monzo.
func (s *server) backfill(w http.ResponseWriter, r *http.Request) {
	if s.raw == nil {
		http.Error(w, "RAW_BUCKET not set", http.StatusNotImplemented)
		return
	}
	src := r.URL.Query().Get("source")
	since := r.URL.Query().Get("since")
	if since == "" {
		since = time.Now().UTC().Format("2006-01-02")
	}
	if src == "" {
		http.Error(w, "source required", http.StatusBadRequest)
		return
	}
	polls, err := s.raw.Since(r.Context(), src, since)
	if err != nil {
		writeJSON(w, 500, map[string]string{"error": err.Error()})
		return
	}
	published := 0
	for _, ps := range polls {
		n, err := s.ticker.Backfill(r.Context(), src, ps)
		published += n
		if err != nil {
			writeJSON(w, 500, map[string]any{"error": err.Error(), "published": published})
			return
		}
	}
	writeJSON(w, 200, map[string]int{"polls": len(polls), "published": published})
}
