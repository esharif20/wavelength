import sys
from lib import *

d = Diagram()
OUT = sys.argv[1]
d.text("title", 40, 22, "Wavelength · 06 GCP deployment", 30, TITLE)
d.text("subtitle", 40, 64, "What deploy/*.sh and .github/workflows/deploy.yml create: one GCP project, Cloud Run services that scale to zero, Firebase for the web.", 16, BODY)

d.zone("gcp", 270, 100, 1620, 960, "GCP project  ·  region europe-west1  ·  every Cloud Run service has min instances 0", color=TITLE, fill="#f8fafc", sw=2, size=16, lcolor=TITLE)
d.zone("z_fb", 290, 140, 380, 290, "Firebase")
d.zone("z_run", 700, 140, 790, 560, "Cloud Run  ·  one service per box, one service account each")
d.zone("z_ps", 1540, 140, 340, 370, "Pub/Sub  ·  push with an OIDC token from wl-push")
d.zone("z_data", 1540, 530, 340, 240, "Data")
d.zone("z_build", 290, 800, 1590, 230, "Build and deploy (no stored keys)")
d.zone("z_match", 1110, 290, 370, 400, "3 matcher services", size=14)

# ---------- outside the project ----------
d.browser("browser", 40, 420, 200, 230, "web app", "React · TS\nSteer · Feed\nInspector · Lab\nBriefing")
d.service("github", 40, 880, 200, 110, "GitHub", "esharif20/wavelength\nActions: plan, test,\nbuild, deploy, web", kind="ext", name_size=18)

# ---------- Firebase ----------
d.service("hosting", 310, 180, 340, 70, "Hosting", "web/dist · SPA rewrite · PR preview channels", kind="edge", name_size=17)
d.service("auth", 310, 265, 340, 70, "Auth", "Google sign-in · allowlist in Firestore", kind="edge", name_size=17)
d.service("rules", 310, 350, 340, 65, "Firestore rules", "clients only read; writes go through api", kind="edge", name_size=17)

# ---------- Cloud Run ----------
d.service("embedder", 720, 180, 360, 90, "embedder", "private · 2 GiB · max 2 · concurrency 4", kind="ml", badge="Py", name_size=17)
d.service("ingest", 720, 290, 360, 90, "ingest", "private · 512 MiB · max 1 · concurrency 10", badge="Go", name_size=17)
d.service("api", 720, 400, 360, 110, "api", "public · 512 MiB · max 2 · concurrency 40\nverifies Firebase ID tokens and Pub/Sub\npush tokens itself", badge="Go", name_size=17)
d.service("briefing", 720, 530, 360, 120, "briefing", "public · Cloud Run GPU L4 · 4 vCPU 16 GiB\nmax 1 · no CPU throttling · timeout 3600 s", kind="ml", badge="Py", name_size=17)
d.service("router", 1110, 180, 370, 90, "router", "private · 512 MiB · max 2 · concurrency 40", badge="Go", name_size=17)
for i in range(3):
    d.service(f"m{i}", 1130, 325 + i * 105, 330, 90, f"matcher-{i}", "private · HTTP/2 · 512 MiB\nmax 1 · concurrency 80", badge="Go", name_size=16)

# ---------- Pub/Sub ----------
subs = [("events.raw", "push to embedder /push"), ("events.embedded", "push to router /push"),
        ("matches", "push to api /push/matches"), ("lab.runs", "push to ingest /push/lab-run"),
        ("matches.dlq", "after 5 attempts; pull sub, 7 days")]
for i, (n, sub) in enumerate(subs):
    d.topic(f"t{i}", 1560, 180 + i * 64, 300, 56, n, sub, kind="fail" if n == "matches.dlq" else "topic")

# ---------- Data ----------
d.cylinder("firestore", 1560, 570, 150, 150, "Firestore", "native mode\nTTL on expires_at\n(events, deliveries)", name_size=16)
d.cylinder("gcs", 1730, 570, 140, 150, "GCS bucket", "{project}-wavelength\nindex/ snapshot/\nassets/", name_size=16)

# ---------- Build and deploy ----------
d.service("wif", 340, 860, 260, 110, "Workload Identity Federation", "pool github, provider github-actions\nlimited to the repo", kind="service", name_size=15)
d.service("deployer", 650, 860, 290, 110, "wl-deployer", "buildx build, services.sh,\npubsub.sh, web.sh", name_size=17)
d.cylinder("ar", 990, 850, 290, 130, "Artifact Registry", "docker repo wavelength\nkeep newest 2, delete older than 1 day", name_size=16)
d.service("secret", 1330, 860, 240, 110, "Secret Manager", "SANDBOX_HMAC_KEY\nread only by wl-api", kind="edge", name_size=17)
d.service("budget", 1620, 860, 240, 110, "Budget alert £5", "50, 90, 100% actual and\n100% forecast; alerts, no cap", kind="edge", name_size=16)

# ---------- arrows ----------
d.arrow("a_host", [(110, 416), (110, 215), (306, 215)], "sync", "browser", "hosting", "HTTPS", (160, 190), "center")
d.arrow("a_auth", [(180, 416), (180, 300), (306, 300)], "sync", "browser", "auth", "OIDC", (232, 276), "center")
d.arrow("a_api", [(244, 465), (716, 465)], "sync", "browser", "api", "REST/HTTPS + Bearer ID token (public URL)", (260, 440))
d.arrow("a_ws", [(244, 600), (716, 600)], "sync", "browser", "briefing", "WebSocket (wss)", (260, 575), both=True)
d.arrow("a_lst", [(1635, 724), (1635, 735), (262, 735), (262, 620), (244, 620)], "data", "firestore", "browser", "Firestore realtime listeners (deliveries, runs), allowed by the rules", (275, 740))
d.arrow("a_ps_in", [(1556, 330), (1494, 330)], "async", None, None, "push", (1525, 340), "center", lsize=12)
d.arrow("a_ps_out", [(1494, 255), (1556, 255)], "async", None, None, "publish", (1525, 232), "center", lsize=12)
d.arrow("a_rm", [(1420, 274), (1420, 321)], "sync", "router", None, "gRPC", (1432, 282))
d.arrow("a_data", [(1494, 650), (1556, 650)], "data", None, None, "r/w", (1525, 628), "center", lsize=12)
d.arrow("a_wif", [(244, 925), (336, 925)], "sync", "github", "wif", "OIDC", (256, 893), "center")
d.arrow("a_dep", [(604, 915), (646, 915)], "sync", "wif", "deployer")
d.arrow("a_ar", [(944, 915), (986, 915)], "sync", "deployer", "ar")
d.arrow("a_run", [(1135, 846), (1135, 704)], "sync", "ar", None, "gcloud run deploy\nfrom the image", (1147, 758))
d.arrow("a_sec", [(1450, 856), (1450, 704)], "data", "secret", None, "env var for api", (1462, 758))
d.arrow("a_web", [(680, 856), (680, 495), (600, 495), (600, 434)], "sync", "deployer", None, "firebase deploy:\nhosting + rules", (592, 500), "right")

# ---------- notes ----------
d.note("n_pub", 40, 1090, 590, "Public and private services",
       "Only api and briefing accept unauthenticated calls, because the\nbrowser calls them. The rest need roles/run.invoker: wl-push for\npush subscriptions, wl-router for the matchers, wl-api for the\nembedder, router and matchers. Each service has its own account.")
d.note("n_scale", 650, 1090, 590, "Scaling and failure boundaries",
       "Each matcher is its own service, max 1 instance, so its in-memory\nindex cannot fork. The briefing is capped at 1 GPU instance and a\nGPU-minute guard. Dead letters stop at matches.dlq after 5 attempts\nwith 1 s to 30 s backoff.")
d.note("n_cost", 1260, 1090, 590, "Cost guardrails",
       "No load balancer: Firebase Hosting is the web entry and Cloud Run's\nfront end balances instances. Artifact Registry keeps 2 versions to\nstay under the 0.5 GiB free tier. The budget alerts at £5 but does\nnot stop spend, so the limits above are the real cap.")
d.legend(40, 1290)
d.save(OUT)
