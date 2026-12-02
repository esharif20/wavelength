import sys
from lib import *

d = Diagram()
OUT = sys.argv[1] if len(sys.argv) > 1 else "01-high-level.excalidraw"

# ---------------- Section 0: frame (boundary + zones first, so they sit behind) ----------------
d.text("title", 40, 22, "Wavelength · 01 High-level architecture", 30, TITLE)
d.text("subtitle", 40, 64, "Every service, topic and store in one GCP project. Events enter top left, are matched top right, and reach the user bottom left.", 16, BODY)
d.zone("gcp", 290, 112, 1560, 1078, "GCP project  ·  region europe-west1  ·  every service scales to zero", color=TITLE, fill="#f8fafc", sw=2, size=16, lcolor=TITLE)
d.zone("z_ingest", 500, 150, 700, 330, "Ingestion & embedding")
d.zone("z_route", 1262, 150, 573, 505, "Routing & matching")
d.zone("z_edge", 300, 420, 185, 750, "Edge")
d.zone("z_deliv", 740, 668, 1095, 142, "Delivery & API")
d.by["z_deliv_label"]["x"] = 1000

# ---------------- Section 1: outside the project ----------------
d.service("sources", 30, 182, 200, 90, "Sources", "arXiv · HN · GitHub\nfrozen 30-day snapshot", kind="ext")
d.person("user", 130, 392, "user")
d.browser("browser", 30, 500, 200, 300, "web app", "React · TS\n\nSteer · Feed\nInspector · Lab\nBriefing")

# ---------------- Section 2: ingestion row ----------------
d.service("ingest", 520, 192, 180, 80, "ingest", "replayer · event_id", badge="Go")
d.topic("t_raw", 770, 192, 180, 80, "events.raw")
d.service("embedder", 1010, 192, 180, 80, "embedder", "bge-small · 384-d\ncontent_hash cache", kind="ml", badge="Py")
d.topic("t_lab", 770, 380, 180, 72, "lab.runs", "Pub/Sub topic (Lab)")

# ---------------- Section 3: routing & matching ----------------
d.topic("t_emb", 1280, 192, 180, 80, "events.embedded")
d.service("router", 1280, 376, 180, 80, "router", "shard map · scatter-gather", badge="Go")
for i, y in enumerate([290, 380, 470]):
    d.service(f"m{i}", 1590, y, 160, 72, f"matcher-{i}", "max 1 instance", badge="Go")
d.service("pinecone", 1580, 568, 180, 72, "Pinecone", "benchmark baseline\n(deferred, not deployed)", kind="planned", style="dashed", name_size=16)

# ---------------- Section 4: delivery & api ----------------
d.service("api", 770, 712, 180, 90, "api", "CRUD · steering maths\ndelivery writer · Lab", badge="Go")
d.topic("t_matches", 1280, 717, 180, 80, "matches")
d.topic("t_dlq", 1590, 717, 170, 80, "matches.dlq", "dead letters", kind="fail")

# ---------------- Section 5: stores + briefing ----------------
d.cylinder("firestore", 760, 876, 200, 128, "Firestore", "users · subscriptions\nconcepts · events\ndeliveries · runs")
d.cylinder("gcs", 1580, 876, 180, 128, "Cloud Storage", "index/v{N}/shard-K\nindex/meta.json\nsnapshot/")
d.service("briefing", 770, 1066, 180, 92, "briefing", "Qwen2.5-1.5B\nCloud Run GPU L4 · max 1", kind="ml", badge="Py")

# ---------------- Section 6: edge ----------------
d.service("hosting", 320, 462, 150, 70, "Hosting", "Firebase · static", kind="edge", name_size=17)
d.service("auth", 320, 560, 150, 82, "Auth", "Firebase\nGoogle sign-in", kind="edge", name_size=17)
d.service("gfe1", 320, 700, 150, 90, "GFE", "Cloud Run built-in\nHTTPS front end + LB", kind="edge", name_size=17)
d.service("gfe2", 320, 1060, 150, 90, "GFE", "Cloud Run built-in\nHTTPS front end + LB", kind="edge", name_size=17)

# ---------------- Section 7: arrows (main event path numbered) ----------------
d.arrow("a_src", [(234, 232), (516, 232)], "sync", "sources", "ingest",
        "HTTPS fetch\n(snapshot built offline,\nlive pollers planned)", (300, 244), step=1, spos=(380, 217))
d.arrow("a_raw", [(704, 232), (766, 232)], "async", "ingest", "t_raw", "publish", (735, 200), "center", step=2, spos=(735, 258))
d.arrow("a_emb_in", [(954, 232), (1006, 232)], "async", "t_raw", "embedder", "push", (980, 200), "center", step=3, spos=(980, 258))
d.arrow("a_emb_out", [(1194, 232), (1276, 232)], "async", "embedder", "t_emb", "publish", (1231, 200), "center", step=4, spos=(1231, 258))
d.arrow("a_router_in", [(1370, 276), (1370, 372)], "async", "t_emb", "router", "Pub/Sub push", (1382, 312), step=5, spos=(1350, 324))
d.arrow("a_m0", [(1464, 404), (1586, 326)], "sync", "router", "m0")
d.arrow("a_m1", [(1464, 416), (1586, 416)], "sync", "router", "m1")
d.arrow("a_m2", [(1464, 428), (1586, 506)], "sync", "router", "m2", "gRPC Match()\ndeadline 150 ms", (1478, 506), step=6, spos=(1516, 466))
d.arrow("a_matches", [(1370, 460), (1370, 713)], "async", "router", "t_matches",
        "Pub/Sub publish\nmatches + route + hops", (1382, 590), step=7, spos=(1350, 560))
d.arrow("a_api_in", [(1276, 757), (954, 757)], "async", "t_matches", "api", "Pub/Sub push\n/push/matches", (1115, 719), "center", step=8, spos=(1228, 735))
d.arrow("a_dlq", [(1464, 757), (1586, 757)], "failasync", "t_matches", "t_dlq", "after 5\nattempts", (1525, 712), "center")
d.arrow("a_fs", [(860, 806), (860, 872)], "data", "api", "firestore", "write deliveries/{sub}__{event}\n(create-if-absent)", (872, 818), step=9, spos=(842, 840))
d.arrow("a_gcs_w", [(954, 790), (1220, 790), (1220, 956), (1576, 956)], "data", "api", "gcs",
        "write index v(N+1),\nmeta.json last", (1232, 902))
d.arrow("a_gcs_r", [(1754, 506), (1810, 506), (1810, 936), (1764, 936)], "data", "m2", "gcs",
        "all matchers and the\nrouter read meta.json\nand shard files", (1798, 818), "right")
d.arrow("a_listen", [(756, 941), (190, 941), (190, 804)], "data", "firestore", "browser",
        "Firestore realtime listener\n(deliveries, runs)", (506, 952), step=10, spos=(660, 941))
d.arrow("a_brief_fs", [(860, 1062), (860, 1008)], "data", "briefing", "firestore", "read recent deliveries", (872, 1018))
d.arrow("a_lab", [(880, 701), (880, 456)], "async", "api", "t_lab", "publish\n(Lab runs)", (868, 560), "right")
d.arrow("a_lab_push", [(766, 416), (610, 416), (610, 276)], "async", "t_lab", "ingest", "Pub/Sub push\n/push/lab-run", (620, 330))
d.arrow("a_embed_sync", [(930, 708), (930, 610), (1100, 610), (1100, 276)], "sync", "api", "embedder",
        "REST/HTTPS\nPOST /embed", (1112, 520))
# browser side
d.arrow("a_host", [(234, 497), (316, 497)], "sync", "browser", "hosting", "HTTPS", (266, 470), "center")
d.arrow("a_auth", [(234, 600), (316, 600)], "sync", "browser", "auth", "OIDC", (266, 573), "center")
d.arrow("a_rest1", [(234, 745), (316, 745)], "sync", "browser", "gfe1", "REST", (266, 718), "center")
d.arrow("a_rest2", [(474, 745), (766, 745)], "sync", "gfe1", "api", "REST/HTTPS + Bearer ID token", (494, 718))
d.arrow("a_ws1", [(90, 804), (90, 1105), (316, 1105)], "sync", "browser", "gfe2", "WebSocket", (102, 1074), both=True)
d.arrow("a_ws2", [(474, 1105), (766, 1105)], "sync", "gfe2", "briefing", "WebSocket /ws\ntokens down, weights up", (494, 1062), both=True)

# ---------------- Section 8: notes + legend ----------------
d.note("n_gw", 40, 1215, 590, "No separate API gateway or load balancer",
       "A global LB forwarding rule costs about $18/month and would break\nthe £5 budget. Firebase Hosting is the web entry. Each Cloud Run\nservice is reached through Google Front End (GFE), Cloud Run's\nbuilt-in HTTPS front end, which load-balances its instances.")
d.note("n_notify", 650, 1215, 590, "Delivery and notification",
       "Delivery is inside api, the idempotent writer of\ndeliveries/{sub}__{event}. The browser is notified by Firestore\nrealtime listeners, so there is no push service. RSS/Atom feeds\nand the daily Briefing are planned (after the Sunday cut).")
d.note("n_scale", 1260, 1215, 590, "Scaling and failure boundaries",
       "Each matcher is its own Cloud Run service, max 1 instance, so\nits in-memory index cannot fork and it fails alone. briefing runs\non at most 1 L4 GPU. Pinecone is a benchmark baseline only;\nFirestore and Cloud Storage are the real stores.")
d.legend(40, 1395)
d.note("n_own", 1140, 1395, 710, "Data ownership (who writes which store)",
       "api: users, subscriptions, deliveries, runs (Firestore);\nindex/v{N} shard files and meta.json (Cloud Storage).\nembedder and ingest: no store writes; they publish to topics.\nbriefing: reads deliveries, writes its GPU-minute counter.\nrouter and matchers: read the index only.")
d.save(OUT)
