import sys
from lib import *

# Placement computed from the contract formula (plan.md "Shared contract"):
# fnv1a64("%d:%s", shard, worker) descending, top 2. Checked against the
# router/matcher code: replicas held are matcher-0 10, matcher-1 10, matcher-2 4.
def fnv1a64(s):
    h = 0xcbf29ce484222325
    for b in s.encode():
        h = ((h ^ b) * 0x100000001b3) & 0xFFFFFFFFFFFFFFFF
    return h

WORKERS = ["matcher-0", "matcher-1", "matcher-2"]
SHARDS = 12
place = {s: sorted(WORKERS, key=lambda w: -fnv1a64(f"{s}:{w}"))[:2] for s in range(SHARDS)}
prim = {w: [s for s in place if place[s][0] == w] for w in WORKERS}
sec = {w: [s for s in place if place[s][1] == w] for w in WORKERS}
held = {w: len(prim[w]) + len(sec[w]) for w in WORKERS}
assert held == {"matcher-0": 10, "matcher-1": 10, "matcher-2": 4}, held

P["w0"] = P["service"]
P["w1"] = ("#ccfbf1", "#0f766e")
P["w2"] = ("#fce7f3", "#be185d")
KIND = {"matcher-0": "w0", "matcher-1": "w1", "matcher-2": "w2"}
short = {"matcher-0": "m0", "matcher-1": "m1", "matcher-2": "m2"}

d = Diagram()
OUT = sys.argv[1]
d.text("title", 40, 22, "Wavelength · 03 Semantic routing", 30, TITLE)
d.text("subtitle", 40, 64, "Production routing is hash sharding with 2 replicas: one call per worker, every match returned. Semantic partitioning is a Lab mode.", 16, BODY)

# ---------- shard map band ----------
d.zone("z_map", 40, 100, 1840, 250, "Shard map (index/meta.json placement): 12 hash shards, each on 2 matchers. Cell fill = primary replica, second line = primary → secondary.", size=15)
for s in range(SHARDS):
    p, q = place[s]
    d.service(f"cell{s}", 60 + s * 150, 140, 135, 66, f"shard {s}", f"{short[p]} → {short[q]}", kind=KIND[p], name_size=16)
d.code("formula", 60, 232, 700, "placement: computed from the contract formula",
       'replicas(s) = top 2 workers by fnv1a64(fmt("%d:%s", s, worker)) desc\nshard(sub_id) = fnv1a64(sub_id) % 12', size=13)
d.text("counts_t", 800, 236, "Replicas held (what the formula gives, not tuned)", 15, TITLE)
for i, w in enumerate(WORKERS):
    d.rect(f"ck{i}", 800 + i * 270, 266, 24, 18, KIND[w])
    d.text(f"ckt{i}", 832 + i * 270, 266, f"{w}: {held[w]} replicas", 15, INK)
d.text("counts_n", 800, 300, "Primaries are 4 shards each, but the second replicas land 6, 6 and 0 times,\nso matcher-2 holds 4 replicas and matcher-0 and matcher-1 hold 10 each.", 14, BODY)

# ---------- flow ----------
d.topic("t_emb", 40, 565, 190, 80, "events.embedded")
d.service("scatter", 300, 555, 210, 100, "router", "scatter · hedge\nfailover", badge="Go")
mk = {}
for i, w in enumerate(WORKERS):
    y = 440 + i * 150
    sub = f"holds {held[w]} of 24 shard replicas\nprimary: {' '.join(map(str, prim[w]))}\nsecond: {' '.join(map(str, sec[w])) or 'none'}"
    d.service(f"m{i}", 640, y, 290, 110, w, sub, kind=KIND[w], badge="Go", name_size=17)
d.service("gather", 1060, 555, 230, 100, "router", "gather · merge", badge="Go")
d.topic("t_matches", 1400, 565, 190, 80, "matches")
d.cylinder("gcs", 1060, 730, 230, 120, "Cloud Storage", "index/meta.json\nindex/v{N}/shard-K.f32", kind="store", name_size=16)
d.note("n_deg", 1400, 440, 340, "degraded", "true only if both replicas of a\nshard fail; the route says so.", kind="fail")

d.arrow("a_in", [(234, 605), (296, 605)], "async", "t_emb", "scatter", "push", (265, 573), "center", step=1, spos=(265, 632))
ys = [495, 645, 795]
tgt = [(636, 495), (636, 645), (636, 795)]
for i in range(3):
    d.arrow(f"a_out{i}", [(514, 585 + i * 20), tgt[i]], "sync", "scatter", f"m{i}")
d.text("l_out", 310, 450, "gRPC Match(event_id, vector[384],\nindex_version, shard_ids[])\none call per worker, 150 ms deadline", 13, "#1e3a5f")
d.step("s2", 600, 560, 2)
for i, (src, dst) in enumerate([((934, 495), (1056, 575)), ((934, 645), (1056, 605)), ((934, 770), (1056, 635))]):
    d.arrow(f"a_back{i}", [src, dst], "sync", f"m{i}", "gather")
d.text("l_back", 945, 410, "MatchResponse{matches[],\nworker_id, compute_us}", 13, "#1e3a5f")
d.step("s3", 996, 548, 3)
d.arrow("a_pub", [(1294, 605), (1396, 605)], "async", "gather", "t_matches", "publish", (1345, 573), "center", step=4, spos=(1345, 632))
d.arrow("a_gcs", [(1056, 825), (934, 825)], "data", "gcs", "m2", "read at start and\non reload", (995, 840), "center")
# hedge / failover: the same call to the shard's other replica
d.arrow("a_fail", [(380, 659), (380, 712), (610, 712), (610, 680), (636, 680)], "fail", "scatter", "m1")
d.text("l_fail", 300, 722, "hedge after the p95 delay (starts at 50 ms),\nfailover on timeout or UNAVAILABLE:\nthe same call to the shard's other replica", 13, "#b91c1c")

# ---------- reload ----------
d.text("rl_t", 40, 880, "Matcher reload when a request carries a newer index_version (singleflight, detached context)", 18, TITLE)
steps = [("Match request", "carries index_version N+1"), ("Served version < N+1?", "yes: wait for a reload"),
         ("Join the reload in flight", "or start one (singleflight)"), ("Load changed shards", "meta.json first;\nown context, 30 s"),
         ("Swap index, answer", "later requests see N+1")]
for i, (a, b) in enumerate(steps):
    d.service(f"rl{i}", 40 + i * 225, 925, 195, 100, a, b, name_size=15)
    if i:
        d.arrow(f"rl_a{i}", [(40 + (i - 1) * 225 + 197, 975), (40 + i * 225 - 3, 975)], "sync", f"rl{i-1}", f"rl{i}")
d.text("rl_n", 40, 1040, "The request waits only up to its own deadline. The reload does not stop with it, so a slow load finishes for the next request.", 14, MUTED)

d.note("n_neg", 1200, 880, 680, "Measured negative result (.tsf/research/pruning-check.md)",
       "Lossless bounded pruning skipped 0.0% of partitions at P = 4, 8, 16, 32 and\nevery threshold tested (3000 synthetic subscriptions, 1350 events).\nNearest-k with k = 2 of 16 partitions recovered 70.8% of matches at a 2% match\nrate, and 94.6% of events missed at least one match. So nearest-k and bounded\nare Lab modes, simulated inside the router (worker 'local'). Sharded is the default.", kind="note")
d.note("n_timer", 40, 1100, 590, "Timers per Event",
       "t = 0: call the primary replica of each shard, one call per worker.\nt = hedge delay: no reply yet, so also ask the other replica;\nthe first answer per shard wins. Starts at 50 ms, then p95 of\nrecent primary latencies, capped by the deadline.\nt = 150 ms or UNAVAILABLE: fail over to the other replica.")
d.note("n_thr", 650, 1100, 590, "Threshold matching, not top-k",
       "Each subscription has its own threshold. A matcher returns every\nsubscription whose score is at or above it, for the shards it was\nasked about. The router attributes matches to shards by\nfnv1a64(sub_id) % 12, so a late duplicate reply adds nothing.")
d.legend(40, 1290)
d.save(OUT)
