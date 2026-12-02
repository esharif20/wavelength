import sys
from lib import *

d = Diagram()
OUT = sys.argv[1]

# ---------- title and zones ----------
d.text("title", 40, 22, "Wavelength · 02 Ingestion and processing", 30, TITLE)
d.text("subtitle", 40, 64, "One Event from the frozen snapshot to a Delivery in the browser. Top row: events in. Bottom row: matches out. Numbers give the order.", 16, BODY)
d.zone("z_ingest", 290, 120, 790, 350, "Ingestion & embedding")
d.zone("z_route", 1100, 120, 780, 350, "Routing & matching")
d.zone("z_deliv", 290, 545, 1130, 300, "Delivery")

# ---------- row A ----------
d.cylinder("snapshot", 40, 160, 190, 130, "Frozen snapshot", "GCS snapshot/\nevents.jsonl\nvectors.f32", kind="store")
d.service("pollers", 40, 330, 190, 80, "Pollers", "arXiv · HN · GitHub\nplanned", kind="planned", style="dashed", name_size=17)
d.service("ingest", 320, 180, 190, 100, "ingest", "replayer · event_id\ncontent_hash dedupe", badge="Go")
d.topic("t_raw", 580, 190, 180, 80, "events.raw")
d.service("embedder", 830, 180, 210, 100, "embedder", "bge-small-en-v1.5\n384-d, normalised", kind="ml", badge="Py")
d.cylinder("cache", 850, 350, 170, 100, "content_hash cache", "pre-seeded from\nsnapshot vectors", kind="store", name_size=15)
d.topic("t_emb", 1130, 190, 190, 80, "events.embedded")
d.service("router", 1400, 180, 190, 100, "router", "shard map\nscatter-gather", badge="Go")
d.service("matchers", 1660, 180, 190, 100, "matcher-0/1/2", "3 Cloud Run services\nmax 1 instance each", badge="Go", name_size=17)
d.topic("t_lab", 320, 360, 190, 80, "lab.runs", "Pub/Sub topic (Lab)")

# ---------- row B ----------
d.topic("t_matches", 320, 610, 190, 90, "matches")
d.topic("t_dlq", 320, 750, 190, 80, "matches.dlq", "dead letters", kind="fail")
d.service("api", 590, 600, 250, 110, "api", "delivery writer\ncontributions · hops.delivered", badge="Go")
d.cylinder("firestore", 920, 595, 210, 130, "Firestore", "deliveries/{sub}__{event}", kind="store", name_size=18)
d.browser("browser", 1200, 600, 200, 110, "web app", "Feed · Inspector")

# ---------- arrows ----------
d.arrow("a_snap", [(234, 232), (316, 232)], "data", "snapshot", "ingest", "read", (275, 200), "center", step=1, spos=(275, 262))
d.arrow("a_raw", [(514, 230), (576, 230)], "async", "ingest", "t_raw", "publish", (545, 198), "center", step=2, spos=(545, 256))
d.arrow("a_emb_in", [(764, 230), (826, 230)], "async", "t_raw", "embedder", "push", (795, 198), "center", step=3, spos=(795, 256))
d.arrow("a_emb_out", [(1044, 230), (1126, 230)], "async", "embedder", "t_emb", "publish", (1085, 198), "center", step=4, spos=(1085, 256))
d.arrow("a_rt_in", [(1324, 230), (1396, 230)], "async", "t_emb", "router", "push", (1360, 198), "center", step=5, spos=(1360, 256))
d.arrow("a_match", [(1594, 230), (1656, 230)], "sync", "router", "matchers", "gRPC", (1625, 198), "center", step=6, spos=(1625, 256))
d.arrow("a_cache", [(935, 284), (935, 346)], "data", "embedder", "cache", "hit: reuse the vector\nmiss: embed, then store", (923, 300), "right", both=True)
d.arrow("a_lab", [(415, 356), (415, 284)], "async", "t_lab", "ingest", "push /push/lab-run", (427, 308))
d.text("lab_from", 415, 446, "published by api (POST /lab/runs)", 13, MUTED, SANS, "center")
d.arrow("a_toM", [(1495, 284), (1495, 512), (415, 512), (415, 606)], "async", "router", "t_matches",
        "Pub/Sub publish Matches {route, hops, matches[]}", (1480, 516), "right", step=7, spos=(1495, 400))
d.arrow("a_api_in", [(514, 655), (586, 655)], "async", "t_matches", "api", "push", (550, 624), "center", step=8, spos=(550, 684))
d.arrow("a_dlq", [(415, 704), (415, 746)], "failasync", "t_matches", "t_dlq", "after 5 attempts", (427, 712))
d.arrow("a_fs", [(844, 660), (916, 660)], "data", "api", "firestore", "write", (880, 628), "center", step=9, spos=(880, 688))
d.arrow("a_browser", [(1134, 660), (1196, 660)], "data", "firestore", "browser", "listener", (1165, 628), "center", step=10, spos=(1165, 688))

# ---------- idempotency box ----------
d.code("idem", 920, 745, 400, "idempotency keys",
       'event_id    = sha256(source:source_id)[:16]\ndelivery id = "{sub_id}__{event_id}"\nwrite       = create-if-absent', size=13)

# ---------- hop timestamps ----------
d.text("hop_title", 40, 880, "Hop timestamps: every service stamps its own time in trace{}, as RFC3339Nano strings", 18, TITLE)
d.line("hop_line", [(80, 960), (1840, 960)], "#1e3a5f", 3)
hops = [(120, "published_at", "ingest"), (500, "embedded_at", "embedder"), (880, "routed_at", "router"),
        (1260, "matched_at", "matchers (latest reply)"), (1640, "delivered_at", "api")]
for i, (x, k, who) in enumerate(hops):
    d.ellipse(f"hop_d{i}", x - 8, 952, 16, 16, "#3b82f6", "#1e3a5f", 1)
    d.text(f"hop_k{i}", x, 975, k, 16, INK, MONO, "center")
    d.text(f"hop_w{i}", x, 998, who, 14, BODY, SANS, "center")
for i in range(4):
    mx = (hops[i][0] + hops[i + 1][0]) / 2
    d.text(f"hop_s{i}", mx, 922, ["embed hop", "route hop", "match hop", "deliver hop"][i], 14, MUTED, SANS, "center")
d.text("hop_note", 40, 1030, "The Network Inspector shows the differences between neighbouring stamps. This diagram shows no timings because none are measured here.", 14, MUTED)

# ---------- notes + legend ----------
d.note("n_push", 40, 1080, 590, "Pub/Sub push, at-least-once",
       "Push body is {message:{data: base64(JSON)}}. A 2xx acks, a 5xx\nretries with backoff of 1 s to 30 s. Handlers are idempotent.\nPermanent errors are logged and acked; transient ones return 5xx.\nAfter 5 attempts a matches message moves to matches.dlq.")
d.note("n_idem", 650, 1080, 590, "Why a redelivery changes nothing",
       "event_id is a hash of source and source id, so a replayed Event\nkeeps its id. The embedder reuses the vector for a known\ncontent_hash. The api creates deliveries/{sub}__{event} only if\nabsent, so a second delivery of the same message is a no-op.")
d.note("n_lab", 1260, 1080, 590, "Lab runs reuse the same pipeline",
       "POST /lab/runs on api publishes lab.runs. ingest replays the\nsnapshot at rate_per_s with a run tag. The router also computes\nthe exact match set for those Events (exact_count, recall_vs_exact).\nThe api folds their Matches into runs/{id}.results.")
d.legend(40, 1280)
d.save(OUT)
