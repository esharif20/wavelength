// Command api serves subscriptions, deliveries, the Lab and the matches push
// endpoint. Configuration is env only (plan "Ports and env").
package main

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"errors"
	"github.com/esharif20/wavelength/libs/go/skills"
	"github.com/esharif20/wavelength/services/api/internal/companysig"
	"github.com/esharif20/wavelength/services/api/internal/fill"
	"github.com/esharif20/wavelength/services/api/internal/notify"
	"golang.org/x/oauth2/google"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"cloud.google.com/go/firestore"
	"cloud.google.com/go/pubsub/v2"
	"cloud.google.com/go/storage"
	firebase "firebase.google.com/go/v4"
	"google.golang.org/api/cloudkms/v1"
	"google.golang.org/api/idtoken"
	"google.golang.org/api/option"
	htransport "google.golang.org/api/transport/http"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/credentials/oauth"

	wavelengthv1 "github.com/esharif20/wavelength/gen/go/wavelength/v1"
	"github.com/esharif20/wavelength/services/api/internal/activity"
	"github.com/esharif20/wavelength/services/api/internal/auth"
	"github.com/esharif20/wavelength/services/api/internal/baselines"
	"github.com/esharif20/wavelength/services/api/internal/blob"
	"github.com/esharif20/wavelength/services/api/internal/capture"
	"github.com/esharif20/wavelength/services/api/internal/core"
	"github.com/esharif20/wavelength/services/api/internal/coverage"
	"github.com/esharif20/wavelength/services/api/internal/cvedit"
	"github.com/esharif20/wavelength/services/api/internal/emailingest"
	"github.com/esharif20/wavelength/services/api/internal/embed"
	"github.com/esharif20/wavelength/services/api/internal/families"
	"github.com/esharif20/wavelength/services/api/internal/gconnect"
	"github.com/esharif20/wavelength/services/api/internal/googleid"
	"github.com/esharif20/wavelength/services/api/internal/hiring"
	"github.com/esharif20/wavelength/services/api/internal/httpapi"
	"github.com/esharif20/wavelength/services/api/internal/index"
	"github.com/esharif20/wavelength/services/api/internal/lab"
	"github.com/esharif20/wavelength/services/api/internal/loops"
	"github.com/esharif20/wavelength/services/api/internal/mail"
	"github.com/esharif20/wavelength/services/api/internal/market"
	"github.com/esharif20/wavelength/services/api/internal/search"
	"github.com/esharif20/wavelength/services/api/internal/spokes"
	"github.com/esharif20/wavelength/services/api/internal/steer"
	"github.com/esharif20/wavelength/services/api/internal/store"
	"github.com/esharif20/wavelength/services/api/internal/tailor"
	"github.com/esharif20/wavelength/services/api/internal/vec"
	"github.com/esharif20/wavelength/services/api/internal/verdict"
	"github.com/esharif20/wavelength/services/api/internal/whatif"
)

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func fatal(msg string, err error) {
	slog.Error(msg, "err", err)
	os.Exit(1)
}

// matchers parses MATCHERS="matcher-0=host:9000,...".
func matchers() (names []string, addrs map[string]string) {
	addrs = map[string]string{}
	for _, kv := range strings.Split(env("MATCHERS", "matcher-0=matcher-0:9000,matcher-1=matcher-1:9000,matcher-2=matcher-2:9000"), ",") {
		name, addr, ok := strings.Cut(strings.TrimSpace(kv), "=")
		if ok {
			names = append(names, name)
			addrs[name] = addr
		}
	}
	return names, addrs
}

type psPublisher struct{ p *pubsub.Publisher }

func (p psPublisher) Publish(ctx context.Context, data []byte) error {
	_, err := p.p.Publish(ctx, &pubsub.Message{Data: data}).Get(ctx)
	return err
}

// client returns an HTTP client for a service URL. Private Cloud Run services
// (https) need a Google ID token whose audience is the service URL; local
// http services need none.
func client(ctx context.Context, url string, timeout time.Duration) *http.Client {
	if !strings.HasPrefix(url, "https://") {
		return &http.Client{Timeout: timeout}
	}
	c, err := idtoken.NewClient(ctx, url)
	if err != nil {
		fatal("id token client for "+url, err)
	}
	c.Timeout = timeout
	return c
}

// matcherConn dials a matcher. On Cloud Run (port 443) it uses TLS and an ID
// token for https://host, since matchers are private services.
func matcherConn(ctx context.Context, addr string) (*grpc.ClientConn, error) {
	if !strings.HasSuffix(addr, ":443") {
		return grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	}
	ts, err := idtoken.NewTokenSource(ctx, "https://"+strings.TrimSuffix(addr, ":443"))
	if err != nil {
		return nil, err
	}
	return grpc.NewClient(addr, grpc.WithTransportCredentials(credentials.NewTLS(&tls.Config{})),
		grpc.WithPerRPCCredentials(oauth.TokenSource{TokenSource: ts}))
}

// waker pings the services that scale to zero so a demo's first event does
// not pay every cold start in series. Best effort: errors are logged only.
func waker(embedder, router string, embedderHC, routerHC *http.Client, matcherAddrs map[string]string) func(context.Context) {
	return func(ctx context.Context) {
		var wg sync.WaitGroup
		for u, hc := range map[string]*http.Client{embedder + "/health": embedderHC, router + "/health": routerHC} {
			wg.Add(1)
			go func(u string, hc *http.Client) {
				defer wg.Done()
				req, _ := http.NewRequestWithContext(ctx, "GET", u, nil)
				if resp, err := hc.Do(req); err != nil {
					slog.Warn("wake", "url", u, "err", err)
				} else {
					resp.Body.Close()
				}
			}(u, hc)
		}
		for name, addr := range matcherAddrs {
			wg.Add(1)
			go func(name, addr string) {
				defer wg.Done()
				cc, err := matcherConn(ctx, addr)
				if err != nil {
					slog.Warn("wake", "matcher", name, "err", err)
					return
				}
				defer cc.Close()
				cctx, cancel := context.WithTimeout(ctx, 20*time.Second)
				defer cancel()
				if _, err := wavelengthv1.NewMatcherClient(cc).Health(cctx, &wavelengthv1.HealthRequest{}); err != nil {
					slog.Warn("wake", "matcher", name, "err", err)
				}
			}(name, addr)
		}
		wg.Wait()
	}
}

func main() {
	ctx := context.Background()
	project := env("GOOGLE_CLOUD_PROJECT", "wavelength-local")
	bucket := env("GCS_BUCKET", "wavelength-local")
	authMode, err := auth.ModeFromEnv(os.Getenv)
	if err != nil {
		fatal("auth mode", err)
	}

	// JSON reads: fake-gcs-server only serves XML-API downloads when the Host
	// header matches its -public-host, which differs inside compose.
	gcs, err := storage.NewClient(ctx, storage.WithJSONReads())
	if err != nil {
		fatal("storage client", err)
	}
	if os.Getenv("STORAGE_EMULATOR_HOST") != "" {
		// fake-gcs-server starts empty; real buckets are created by deploy/.
		_ = gcs.Bucket(bucket).Create(ctx, project, nil)
	}
	if os.Getenv("ROLE") == "packer" {
		// jobs-packer: only POST /admin/pack-jobs (see httpapi.PackerHandler).
		st := blob.GCS{Bucket: gcs.Bucket(bucket), Name: bucket}
		a := &search.Archive{Blob: st, Lister: search.GCSLister{Bucket: gcs.Bucket(bucket)}, Now: time.Now}
		addr := ":" + env("PORT", "8000")
		slog.Info("jobs-packer listening", "addr", addr)
		sig := &companysig.Service{Archive: a, Cache: companysig.Cache{Blob: st}, Wiki: companysig.Wikidata{}, Now: time.Now}
		// Titles are embedded on the batch embedder (EMBEDDER_URL is
		// "embedder", never embedder-live), so the backfill never slows a
		// search or a cover note.
		var titles search.Embedder
		if u := os.Getenv("EMBEDDER_URL"); u != "" {
			titles = &embed.Client{URL: u, HTTP: client(ctx, u, 60*time.Second)}
		}
		if err := http.ListenAndServe(addr, httpapi.PackerHandler(a, sig, titles)); err != nil {
			fatal("listen", err)
		}
		return
	}
	fs, err := firestore.NewClient(ctx, project)
	if err != nil {
		fatal("firestore client", err)
	}
	ps, err := pubsub.NewClient(ctx, project)
	if err != nil {
		fatal("pubsub client", err)
	}
	labTopic := ps.Publisher(env("LAB_TOPIC", "lab.runs"))
	defer labTopic.Stop()
	eventsTopic := ps.Publisher(env("EVENTS_TOPIC", "events.raw"))
	defer eventsTopic.Stop()
	tailorTopic := ps.Publisher(env("TAILOR_TOPIC", "tailor.requests"))
	defer tailorTopic.Stop()
	fillTopic := ps.Publisher(env("FILL_TOPIC", "profile.fill"))
	defer fillTopic.Stop()

	concepts, err := steer.Load(env("CONCEPTS_DIR", "/concepts"))
	if err != nil {
		// Concepts come from GH-10; until they exist, subscriptions work unsteered.
		slog.Warn("no concepts loaded; weights will be rejected", "err", err)
		concepts = steer.NewSet(nil)
	}
	// The Job radar dials (startup, research, platform, ...) the web shows
	// on /jobs; profile subscriptions steer with these, not the curated set.
	jobConcepts, err := steer.LoadRadar(env("JOB_RADAR_SPEC", "/radars/tech.json"), env("JOB_RADAR_VECTORS", "/radars/vectors/tech"))
	if err != nil {
		slog.Warn("no job radar concepts loaded; job dials will be dropped", "err", err)
		jobConcepts = steer.NewSet(nil)
	}

	names, addrs := matchers()
	embedderURL := env("EMBEDDER_URL", "http://embedder:8001")
	routerURL := env("ROUTER_URL", "http://router:8002")
	// The embedder scales to zero; a cold start loads the model, so allow it time.
	embedderHC := client(ctx, embedderURL, 60*time.Second)
	routerHC := client(ctx, routerURL, 30*time.Second)
	st := blob.GCS{Bucket: gcs.Bucket(bucket), Name: bucket}
	idx := &index.Writer{Blob: st, Shards: index.DefaultShards, Workers: names}
	svc := &core.Service{Store: store.Firestore{C: fs}, Blob: st, Index: idx, Concepts: concepts, JobConcepts: jobConcepts, Embed: &embed.Client{URL: embedderURL, HTTP: embedderHC},
		// Captured ATS links are read through public APIs only (JR-45).
		Capture: capture.NewClient()}
	idx.Drop = svc.SandboxExpired
	// Keyless Gmail scripts send ScriptApp.getIdentityToken() as Bearer.
	// Each copy's aud differs, so the owner approves one by its pair code
	// and that aud is bound to the account. MAIL_SCRIPT_CLIENT_IDS is an
	// optional extra allowlist of auds (comma-separated); unset, any aud
	// may ask to pair.
	svc.IDTokens = &googleid.Verifier{Audiences: splitList(os.Getenv("MAIL_SCRIPT_CLIENT_IDS")), HTTP: &http.Client{Timeout: 10 * time.Second}}
	// Gmail addresses added before email_addresses claims existed get one,
	// so add's uniqueness check covers them. Off the start-up path.
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		if n, err := svc.BackfillEmailClaims(ctx); err != nil {
			slog.Warn("mail address claim backfill failed; next start retries", "err", err)
		} else if n > 0 {
			slog.Info("mail address claims backfilled", "count", n)
		}
	}()
	// Pasted jobs get skills from the same taxonomy as ingest (QA C2). The
	// image carries it; without it a paste still works, with no skills.
	if tax, err := skills.Load(env("SKILLS_FILE", "/radars/skills/tech.json")); err != nil {
		slog.Warn("skills taxonomy not loaded: pasted jobs get no skills", "err", err)
	} else {
		svc.Skills = tax
	}
	// JR-32a push notifications. Every Delivery writer goes through
	// svc.Store, so wrapping it here buzzes on each doc that was really
	// created; the Notifier itself reads the plain store.
	notifier := &notify.Notifier{Store: svc.Store, Now: time.Now}
	if authMode == "firebase" && os.Getenv("FCM_DISABLED") != "1" {
		hc, err := google.DefaultClient(ctx, "https://www.googleapis.com/auth/firebase.messaging")
		if err != nil {
			fatal("fcm client", err)
		}
		hc.Timeout = 10 * time.Second
		notifier.Sender = notify.FCM{HTTP: hc, Project: env("FCM_PROJECT", project), AppURL: os.Getenv("APP_URL")}
	}
	svc.Store = notify.Store{Store: svc.Store, N: notifier}
	// Gap answers go to Firestore directly: the notify wrapper only knows the store.Store methods.
	svc.Evidence = store.Firestore{C: fs}
	// tailor calls Gemini to read the CV, which can take tens of seconds.
	tailorURL := env("TAILOR_URL", "http://tailor:8005")
	tailorClient := &tailor.Client{URL: tailorURL, HTTP: client(ctx, tailorURL, 90*time.Second)}
	// Streaming has no whole-request timeout; core bounds it with the context.
	tailorClient.Stream = client(ctx, tailorURL, 0)
	svc.Tailor, svc.Render, svc.Cover = tailorClient, tailorClient, tailorClient
	svc.Events, svc.TailorReq = psPublisher{eventsTopic}, psPublisher{tailorTopic}

	// The GCS emulator may still be starting under compose.
	for i := 0; ; i++ {
		v, err := idx.Init(ctx)
		if err == nil {
			slog.Info("index ready", "version", v)
			break
		}
		if i == 10 {
			fatal("index init", err)
		}
		slog.Warn("index init, retrying", "err", err)
		time.Sleep(time.Duration(i+1) * time.Second)
	}

	faults := lab.RouterFaults{URL: routerURL, HTTP: routerHC}
	lb := &lab.Lab{Store: svc.Store, Pub: psPublisher{labTopic}, Faults: faults}
	svc.Lab = lb

	a := &auth.Authenticator{Mode: authMode, Users: svc.Store}
	secret := []byte(os.Getenv("SANDBOX_HMAC_KEY"))
	switch authMode {
	case "firebase":
		app, err := firebase.NewApp(ctx, &firebase.Config{ProjectID: project})
		if err != nil {
			fatal("firebase app", err)
		}
		fa, err := app.Auth(ctx)
		if err != nil {
			fatal("firebase auth", err)
		}
		a.Tokens = auth.Firebase{Client: fa}
		if len(secret) < 32 {
			fatal("SANDBOX_HMAC_KEY must be at least 32 bytes in firebase mode", nil)
		}
	case "dev":
		if len(secret) == 0 {
			// Dev only: sandbox tokens stop working when the process restarts.
			secret = make([]byte, 32)
			_, _ = rand.Read(secret)
		}
	}
	// The api is public, so Cloud Run IAM cannot protect /push/matches: in
	// firebase (cloud) mode it checks the Pub/Sub OIDC token itself. The
	// local emulator sends no token.
	var push auth.PushVerifier
	if authMode == "firebase" {
		push = auth.PushVerifier{Audience: os.Getenv("PUSH_AUDIENCE"), ServiceAccount: os.Getenv("PUSH_SA")}
		if push.Audience == "" || push.ServiceAccount == "" {
			fatal("PUSH_AUDIENCE and PUSH_SA are required in firebase mode", nil)
		}
	}
	signer := &auth.Signer{Key: secret}
	a.Sandbox = signer

	srv := &httpapi.Server{
		Core: svc, Lab: lb, Faults: faults, Auth: a, Sandbox: signer, Limits: &auth.Limiter{},
		Push:         push,
		Notify:       notifier,
		SyntheticDir: env("SYNTHETIC_DIR", "/lab-out"),
		Origins:      strings.Split(env("ALLOWED_ORIGINS", "*"), ","),
		Wake:         waker(embedderURL, routerURL, client(ctx, embedderURL, 20*time.Second), client(ctx, routerURL, 20*time.Second), addrs),
	}
	// JR-20 jobs routes (lane jobs): search, activity, market, check-now and
	// the job-vector archive fed by events.embedded.
	{
		archive := &search.Archive{Blob: st, Lister: search.GCSLister{Bucket: gcs.Bucket(bucket)}, Now: time.Now}
		profiles := &search.Profiles{Store: svc.Store, Blob: st, Concepts: jobConcepts, Skills: svc.Skills}
		// The one verdict (JR-59) on the push path centres on the same
		// archive mean as search and fill. Every archived job moves the
		// mean's generation, so push reuses it for meanTTL: ten minutes of
		// new jobs barely move a 30-day mean.
		hide := verdict.ParseHideKinds(os.Getenv("VERDICT_HIDE_KINDS"))
		svc.Hide = hide
		svc.Mean = cachedMean(archive, 10*time.Minute)
		svc.DialSample = cachedSample(archive, time.Hour)
		// Re-keyed postings (core.Rekey) are matched against this archive,
		// the one the job-vectors push writes.
		svc.LiveTwin = archive.LiveTwin
		svc.OpenByURL = archive.OpenTwin
		// Start the shared scan with the instance: it takes about 100 s
		// cold (e2e-live #6), and the first owner request then joins it
		// rather than starting it. Instances usually start on a push.
		go func() {
			_, err := archive.Recent(context.WithoutCancel(ctx), search.RecentDays)
			if err == nil {
				err = archive.WarmURLs(context.WithoutCancel(ctx))
			}
			slog.Info("archive scan and url index warmed", "err", err)
		}()
		// Own spokes made before steer.OwnDir pulled every job down
		// (e2e-live P0 #4): rewrite them once, in the background.
		go func() {
			n, err := svc.MigrateSpokes(context.WithoutCancel(ctx))
			slog.Info("spokes migrated", "subs", n, "err", err)
		}()
		// In the cloud a manual sweep runs the ingest-tick Scheduler job;
		// locally there is no Scheduler, so it posts ingest /tick directly.
		var trigger activity.Trigger
		if job := os.Getenv("CHECK_NOW_JOB"); job != "" {
			hc, _, err := htransport.NewClient(ctx, option.WithScopes("https://www.googleapis.com/auth/cloud-platform"))
			if err != nil {
				fatal("scheduler client", err)
			}
			trigger = activity.SchedulerTrigger(hc, job)
		} else {
			ingestURL := env("INGEST_URL", "http://ingest:8003")
			trigger = activity.HTTPTrigger(client(ctx, ingestURL, 15*time.Minute), ingestURL)
		}
		spokesSvc := &spokes.Service{Core: svc, Profiles: profiles, Archive: archive, Embed: svc.Embed, Hide: hide}
		// The inbox re-judges listed deliveries with the one verdict.
		svc.Verdicts = spokesSvc.Verdicts
		svc.LiveScore = spokesSvc.Scorer
		searchSvc := &search.Service{Profiles: profiles, Archive: archive, Embed: svc.Embed, Concepts: jobConcepts, Remember: svc.RememberSearch, Hide: hide}
		// Job subscriptions' bars are calibrated to their own month of jobs
		// (core.calibrate; nightly POST /admin/calibrate).
		svc.Calibrate = searchSvc.CalibrateSub
		jobs := &httpapi.JobsRoutes{
			Search:    searchSvc,
			Activity:  &activity.Service{Profiles: profiles, Archive: archive, Store: svc.Store, Sources: activity.FirestoreSources{C: fs}, Trigger: trigger, Now: time.Now},
			Market:    &market.Service{Profiles: profiles, Archive: archive, Store: svc.Store, Embed: svc.Embed, Hide: hide},
			Archive:   archive,
			Hiring:    &hiring.Service{Store: svc.Store, Watchers: hiring.FirestoreWatchers{C: fs}, Now: time.Now},
			Fill:      &fill.Filler{Profiles: profiles, Archive: archive, Core: svc, Now: time.Now, Hide: hide},
			Spokes:    spokesSvc,
			Companies: &companysig.Service{Archive: archive, Cache: companysig.Cache{Blob: archive.Blob}, Now: time.Now},
		}
		// Coverage: a search for a company no source covers asks ingest to
		// find its board. Needs ingest's URL (and the api as its invoker).
		if u := os.Getenv("INGEST_URL"); u != "" {
			jobs.Discover = &coverage.Client{HTTP: client(ctx, u, 90*time.Second), URL: u}
		}
		// Role families: built nightly from the archive (ad text only), one
		// Gemini call per family on Vertex EU, at most families.MaxCalls a
		// day and inside the monthly ceiling shared with mail and tailor.
		{
			fb := &families.Builder{Recent: archive.Recent, Blob: st, Budget: mail.FirestoreBudget{C: fs}, Cost: mail.Cost,
				Ceiling: int64(envInt("GEMINI_MONTHLY_MICRO_USD", 5000000)), MaxOutput: envInt("FAMILIES_MAX_OUTPUT_TOKENS", 1024), Now: time.Now}
			if authMode == "firebase" && os.Getenv("FAMILIES_MODEL_DISABLED") != "1" {
				hc, err := google.DefaultClient(ctx, "https://www.googleapis.com/auth/cloud-platform")
				if err != nil {
					fatal("vertex credentials", err)
				}
				hc.Timeout = 60 * time.Second
				fb.Model = &families.Vertex{HTTP: hc, Project: project, Model: env("GEMINI_MODEL", "gemini-3.1-flash-lite"), MaxOutput: fb.MaxOutput}
			}
			jobs.Families = fb
		}
		// The fill runs as its own push request (POST /push/fill), so the
		// upload replies at once; the inbox polls until the picks land.
		srv.AfterCV = func(ctx context.Context, uid string) (*store.FillStats, error) {
			return nil, httpapi.QueueFill(ctx, psPublisher{fillTopic}, uid)
		}
		srv.Refill = func(ctx context.Context, uid string) error {
			return httpapi.QueueFill(ctx, psPublisher{fillTopic}, uid)
		}
		srv.Extra = append(srv.Extra, jobs.Register)
	}
	// end JR-20
	// JR-26 what-if and taste mirror (lane profile).
	{
		wi := &whatif.Service{
			Profiles: &search.Profiles{Store: svc.Store, Blob: st, Concepts: jobConcepts, Skills: svc.Skills},
			Archive:  &search.Archive{Blob: st, Lister: search.GCSLister{Bucket: gcs.Bucket(bucket)}, Now: time.Now},
			Embed:    svc.Embed, Concepts: jobConcepts, Store: svc.Store, Blob: st,
		}
		srv.Extra = append(srv.Extra, (&httpapi.WhatIfRoutes{Svc: wi}).Register)
	}
	// JR-34 LinkedIn alert emails from the owner's Gmail script (lane gmail).
	{
		ei := &emailingest.Service{Index: emailingest.FirestoreIndex{C: fs}, Events: svc.Events, Now: time.Now, Sightings: store.Firestore{C: fs}}
		if svc.Skills != nil {
			ei.Skills = svc.Skills
		}
		srv.Extra = append(srv.Extra, (&emailingest.Routes{Svc: ei, Tokens: svc}).Register)
	}
	// JR-70 recruiting mail from the owner's Gmail accounts (lane mail).
	{
		mc := &mail.Consumer{Records: mail.FirestoreRecords{C: fs}, Apps: svc, Budget: mail.FirestoreBudget{C: fs}, Now: time.Now,
			DailyCalls: envInt("MAIL_DAILY_CALLS", 20), Ceiling: int64(envInt("GEMINI_MONTHLY_MICRO_USD", 5000000)),
			MaxOutput: envInt("MAIL_MAX_OUTPUT_TOKENS", 1024)}
		// Gemini on Vertex EU reads only the mail the rules cannot settle;
		// without it (the local stack) such mail is kept as unsettled.
		if authMode == "firebase" && os.Getenv("MAIL_MODEL_DISABLED") != "1" {
			hc, err := google.DefaultClient(ctx, "https://www.googleapis.com/auth/cloud-platform")
			if err != nil {
				fatal("vertex credentials", err)
			}
			hc.Timeout = 60 * time.Second
			// Mail goes to the EU multi-region only; any other setting is a
			// deploy mistake, so the api refuses to start.
			if loc := env("VERTEX_LOCATION", mail.Location); loc != mail.Location {
				fatal("VERTEX_LOCATION must be "+mail.Location+" for mail", nil)
			}
			mc.Model = &mail.Vertex{HTTP: hc, Project: project, Location: mail.Location,
				Model: env("GEMINI_MODEL", "gemini-3.1-flash-lite"), MaxOutput: mc.MaxOutput}
		}
		svc.MailDelete = mc.Records.DeleteAll
		mr := &mail.Routes{Accounts: svc, Topic: psPublisher{ps.Publisher(env("MAIL_TOPIC", "mail.events"))}, Consumer: mc, Calendar: svc, Now: time.Now}
		// Connections option B: the owner's Google accounts for the Wavelength
		// calendar and the Docs template. Off until the web OAuth client and
		// the KMS key are configured (deploy/bootstrap.sh prints the steps).
		if gs := googleConnections(ctx, fs, svc); gs != nil {
			mr.Server = gs
			svc.GoogleDelete = gs.DeleteAll
			srv.Extra = append(srv.Extra, (&gconnect.Routes{Svc: gs}).Register)
		} else {
			srv.Extra = append(srv.Extra, gconnect.RegisterOff)
		}
		srv.Extra = append(srv.Extra, mr.Register)
	}
	// JR-38b baselines vs LinkedIn and Trackr (lane baselines).
	// JR-55 the three process-power loops (lane alerts).
	srv.Extra = append(srv.Extra, (&loops.Routes{Svc: &loops.Service{Store: svc.Store, Sightings: loops.FirestoreSightings{C: fs}, Now: time.Now}}).Register)
	srv.Extra = append(srv.Extra, (&baselines.Routes{Svc: &baselines.Service{Source: baselines.FirestoreSource{C: fs}, Now: time.Now}}).Register)
	// Live CV editor: preview compiles go straight to latex (bytes back, no
	// GCS), versions live under private/{uid}/ beside cv.tex.
	{
		latexURL := env("LATEX_URL", "http://latex:8006")
		srv.Extra = append(srv.Extra, (&cvedit.Routes{
			Latex: &cvedit.Latex{URL: latexURL, HTTP: client(ctx, latexURL, 30*time.Second)},
			CV:    svc, Versions: &cvedit.Versions{Blob: st, Now: time.Now},
		}).Register)
	}
	addr := ":" + env("PORT", "8000")
	slog.Info("api listening", "addr", addr, "auth_mode", authMode, "concepts", len(concepts.List()), "job_concepts", len(jobConcepts.List()))
	if err := http.ListenAndServe(addr, srv.Handler()); err != nil {
		fatal("serve", err)
	}
}

// cachedMean is archive.Mean over search.RecentDays, reused for ttl.
func cachedMean(a *search.Archive, ttl time.Duration) func(context.Context) ([]float64, error) {
	var mu sync.Mutex
	var mean []float64
	var at time.Time
	return func(ctx context.Context) ([]float64, error) {
		mu.Lock()
		defer mu.Unlock()
		if mean != nil && time.Since(at) < ttl {
			return mean, nil
		}
		m, err := a.Mean(ctx, search.RecentDays)
		if err != nil {
			return nil, err
		}
		mean, at = m, time.Now()
		return mean, nil
	}
}

// dialSampleN is how many archive jobs the dials' median and spread are
// measured over (core.JobSet): every k-th recent job, so a stat costs
// about 4000 dot products.
const dialSampleN = 4000

// cachedSample is core.Service.DialSample: an even sample of the recent
// jobs' vectors, the same slice for ttl so the dial stats stay cached.
func cachedSample(a *search.Archive, ttl time.Duration) func(context.Context) ([][]float64, error) {
	var mu sync.Mutex
	var sample [][]float64
	var at time.Time
	return func(ctx context.Context) ([][]float64, error) {
		mu.Lock()
		defer mu.Unlock()
		if sample != nil && time.Since(at) < ttl {
			return sample, nil
		}
		jobs, err := a.Recent(ctx, search.RecentDays)
		if err != nil {
			if sample != nil {
				return sample, nil // an old sample beats none
			}
			return nil, err
		}
		step := max(1, len(jobs)/dialSampleN)
		out := make([][]float64, 0, min(len(jobs), dialSampleN+1))
		for i := 0; i < len(jobs); i += step {
			if len(jobs[i].Vector) == vec.Dim {
				out = append(out, jobs[i].Vector)
			}
		}
		if len(out) == 0 {
			return nil, errors.New("dial sample: no job vectors")
		}
		sample, at = out, time.Now()
		return sample, nil
	}
}

// envInt reads a positive integer from the environment, else def.
// splitList is a comma-separated env value, trimmed, empties dropped.
func splitList(v string) []string {
	var out []string
	for _, x := range strings.Split(v, ",") {
		if x = strings.TrimSpace(x); x != "" {
			out = append(out, x)
		}
	}
	return out
}

// googleConnections builds Connections option B from GOOGLE_OAUTH_CLIENT_ID,
// GOOGLE_OAUTH_CLIENT_SECRET (Secret Manager) and OAUTH_KMS_KEY; nil when
// any is unset. Partial config is a deploy mistake and stops the api.
func googleConnections(ctx context.Context, fs *firestore.Client, svc *core.Service) *gconnect.Service {
	id, secret, key := os.Getenv("GOOGLE_OAUTH_CLIENT_ID"), os.Getenv("GOOGLE_OAUTH_CLIENT_SECRET"), os.Getenv("OAUTH_KMS_KEY")
	if id == "" && secret == "" && key == "" {
		return nil
	}
	if id == "" || secret == "" || key == "" || fs == nil {
		fatal("google connections need GOOGLE_OAUTH_CLIENT_ID, GOOGLE_OAUTH_CLIENT_SECRET and OAUTH_KMS_KEY together", nil)
	}
	kms, err := cloudkms.NewService(ctx)
	if err != nil {
		fatal("kms client", err)
	}
	g := gconnect.NewGoogle(id, secret)
	// Google Picker's app id is the project number, which a project's own
	// OAuth client id starts with ("123456789-abc.apps.googleusercontent.com").
	picker := env("GOOGLE_PICKER_APP_ID", strings.SplitN(id, "-", 2)[0])
	return &gconnect.Service{ClientID: id, PickerAppID: picker, Store: gconnect.FirestoreStore{C: fs},
		Sealer: gconnect.KMS{Key: key, Svc: kms}, OAuth: g, IDs: &googleid.Verifier{Audiences: []string{id}, HTTP: &http.Client{Timeout: 10 * time.Second}},
		Calendar: gconnect.GoogleCalendar{G: g}, Drive: gconnect.GoogleDrive{G: g}, Apps: svc, Now: time.Now}
}

func envInt(k string, def int) int {
	if n, err := strconv.Atoi(os.Getenv(k)); err == nil && n > 0 {
		return n
	}
	return def
}
