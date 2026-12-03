import sys
from lib import *

d = Diagram()
OUT = sys.argv[1]
d.text("title", 40, 22, "Wavelength · 07 Job Radar", 30, TITLE)
d.text("subtitle", 40, 64, "The second Radar on the same engine: job postings flow through the existing topics, router and shards; only the matcher filter, the delivery writer and the tailor path are new.", 16, BODY)

# ---------- zones ----------
d.zone("z_in", 40, 110, 1850, 262, "1. Sources to Events: a Scheduler tick, not a daemon (scales to zero between ticks)")
d.zone("z_match", 40, 402, 1850, 328, "2. Match on the shared shards")
d.zone("z_tail", 40, 770, 1850, 280, "3. Tailor: only after you shortlist a job, in the background, never on a drag")

# ---------- 1. sources ----------
d.service("sched", 70, 160, 190, 80, "Cloud Scheduler", "POST /tick every 15 min", kind="edge")
d.service("ingest", 340, 160, 250, 110, "ingest", "picks due sources, polite per host\nETag / 304 = no writes\nclean · dedupe · lifecycle", badge="Go")
d.note("n_src", 340, 274, 250, "Sources",
       "Greenhouse, Lever, Ashby boards\nWorkable UK XML, HN Who is hiring,\npaste a job (via api)", size=12)
d.topic("t_raw", 700, 175, 190, 76, "events.raw")
d.service("embedder", 990, 160, 220, 100, "embedder", "bge-small · 384-d\ncontent_hash cache", kind="ml", badge="Py")
d.topic("t_emb", 1310, 175, 210, 76, "events.embedded")
d.service("signals", 1620, 160, 240, 100, "signal joiner", "30-day window per company\n2+ signal types → hiring_soon", kind="planned", style="dashed", badge="planned")
d.note("n_ev", 700, 274, 640, "One job = one Event",
       "event_id = first 16 hex of sha256(\"job:\" + canonical_key), stable across edits;\nthe same job from two sources gets one id. lifecycle opened | edited | closed\nby content hash; unchanged jobs publish nothing; hidden text is stripped.", size=12)

d.arrow("a_tick", [(264, 200), (336, 200)], "sync", "sched", "ingest", "", (270, 172), step=1, spos=(300, 232))
d.arrow("a_raw", [(594, 213), (696, 213)], "async", "ingest", "t_raw", "", (610, 180), step=2, spos=(645, 190))
d.arrow("a_emb", [(894, 213), (986, 213)], "async", "t_raw", "embedder", "push", (918, 180))
d.arrow("a_emb2", [(1214, 213), (1306, 213)], "async", "embedder", "t_emb", "", (1230, 180))

# ---------- 2. match ----------
d.service("router", 70, 470, 230, 100, "router", "copies job attrs to the Match\nretire message on closed", badge="Go")
d.service("matchers", 420, 450, 420, 140, "matcher-0 / 1 / 2", "12 shards x 2 replicas, bounded load: 8 / 8 / 8\nfilter before scoring: seniority, country,\nvisa, field; unknown attributes pass", badge="Go")
d.service("api", 960, 470, 250, 100, "api", "delivery writer\nrequirement ↔ bullet fit", badge="Go")
d.cylinder("fs", 1320, 450, 250, 140, "Firestore", "deliveries/{sub}__{event}\ncreate-if-absent", kind="store", name_size=16)
d.browser("web", 1660, 455, 200, 130, "web app", "inbox · Why")
d.topic("t_match", 70, 625, 230, 70, "matches", sub="Pub/Sub topic")

d.arrow("a_rt", [(1415, 255), (1415, 386), (270, 386), (270, 466)], "async", "t_emb", "router", "events.embedded push", (700, 388), step=3, spos=(1445, 320))
d.arrow("a_scatter", [(304, 520), (416, 520)], "sync", "router", "matchers", "gRPC,\nhedged", (338, 478), step=4, spos=(360, 548))
d.arrow("a_back", [(416, 565), (304, 565)], "sync", "matchers", "router", "", (330, 570))
d.arrow("a_m", [(185, 574), (185, 621)], "async", "router", "t_match", "", (195, 590), step=5, spos=(150, 600))
d.arrow("a_api", [(304, 660), (1090, 660), (1090, 574)], "async", "t_match", "api", "push", (600, 632))
d.arrow("a_fs", [(1214, 520), (1316, 520)], "data", "api", "fs", "", (1230, 490), step=6, spos=(1265, 556))
d.arrow("a_web", [(1574, 520), (1656, 520)], "data", "fs", "web", "listener", (1580, 490))

# ---------- 3. tailor ----------
d.service("api2", 70, 830, 220, 90, "api", "POST /applications\nstate shortlist", badge="Go")
d.topic("t_tail", 380, 837, 220, 76, "tailor.requests")
d.service("tailor", 690, 815, 300, 120, "tailor", "ladder per bullet (Gemini on Vertex)\ntruth guard + claim check\nline budget from latex /measure", kind="ml", badge="Py")
d.service("latex", 1090, 815, 250, 120, "latex", "pdfLaTeX, no shell escape\nno network, no credentials\n10 s timeout, IAM-only", kind="fail", badge="TeX")
d.cylinder("gcs", 1440, 800, 220, 130, "Cloud Storage", "private/{uid}/cv.tex\nprivate/{uid}/tailored/", kind="store", name_size=16)
d.topic("t_dlq", 380, 960, 220, 70, "tailor.dlq", sub="after 5 attempts", kind="fail")
d.service("gem", 1700, 830, 160, 90, "Vertex AI", "Gemini", kind="ext")

d.arrow("a_sl", [(294, 875), (376, 875)], "sync", "api2", "t_tail", "", (300, 848), step=7, spos=(335, 905))
d.arrow("a_tp", [(604, 875), (686, 875)], "async", "t_tail", "tailor", "push", (618, 848))
d.arrow("a_tl", [(994, 875), (1086, 875)], "sync", "tailor", "latex", "", (1000, 848))
d.arrow("a_tg", [(1344, 875), (1436, 875)], "data", "latex", "gcs", "", (1350, 848))
d.arrow("a_dlq", [(490, 917), (490, 956)], "failasync", "t_tail", "t_dlq", "", (500, 925))
d.arrow("a_gem", [(840, 939), (840, 1000), (1780, 1000), (1780, 924)], "sync", "tailor", "gem", "", (1100, 975))

# ---------- notes ----------
d.note("n_hedge", 40, 1090, 590, "Replicas, hedging, idempotence",
       "Each shard has 2 replicas under rendezvous ranking with a per-worker cap of\nceil(shards x replicas / workers), so 3 matchers hold 8 / 8 / 8 shards. The router\ncalls one replica per shard, hedges to the other, and marks a route degraded only\nif both fail. A Delivery is written create-if-absent, so a redelivery is a no-op.", size=13)
d.note("n_cv", 650, 1090, 590, "Your CV stays private",
       "cv.tex and tailored PDFs live under private/{uid}/ and are read only by the\nowner and the server. DELETE /profile removes them, the profile subscription, its\ndeliveries, applications and tailorings. Only Vertex receives CV text; Gemini is\ncalled through Vertex AI, never with an API key and never the free tier.", size=13)
d.note("n_scale", 1260, 1090, 590, "Scale to zero, measured vs not",
       "Every service is Cloud Run with min instances 0; ingest runs only when the tick\ncalls it. Measured: nothing yet from the deployed system. Not measured: tick CPU,\ncold /search over the backfill, Gemini latency and cost, end-to-end job latency.\nGrey dashed = planned (signal joiner).", size=13)
d.legend(40, 1280)
d.save(OUT)
