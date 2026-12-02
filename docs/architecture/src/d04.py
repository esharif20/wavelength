import math, sys
from lib import *

d = Diagram()
OUT = sys.argv[1]
d.text("title", 40, 22, "Wavelength · 04 Subscription steering", 30, TITLE)
d.text("subtitle", 40, 64, "One slider, one Concept, two uses: it moves the subscription vector for matching, and the activation direction that steers the Briefing writer.", 16, BODY)

d.zone("z_match", 360, 110, 1520, 500, "Matching: dragging a spoke rewrites the subscription's vector")
d.zone("z_gen", 360, 650, 1520, 250, "Generation: the same Concept steers the Briefing writer mid-stream")

d.by["z_gen_label"]["x"] = 860
# ---------- web app with radar ----------
g = d.gid("browser")
f, s = P["edge"]
d.rect("browser", 40, 240, 300, 620, "edge", groups=[g])
d.line("browser_bar", [(40, 266), (340, 266)], s, 2, groups=[g])
for i in range(3):
    d.ellipse(f"browser_dot{i}", 50 + i * 14, 249, 9, 9, s, s, 1, [g])
d.text("browser_name", 190, 278, "web app", 18, INK, SANS, "center", [g])
cx, cy = 190, 520
for r in (40, 85):
    d.ellipse(f"ring{r}", cx - r, cy - r, 2 * r, 2 * r, "transparent", "#fdba74", 1, [g])
wts = [70, 38, 60, 48, 30, 72, 44, 56]
pts = []
for k in range(8):
    a = -math.pi / 2 + k * math.pi / 4
    d.line(f"spoke{k}", [(cx, cy), (cx + 85 * math.cos(a), cy + 85 * math.sin(a))], "#c2410c", 1, groups=[g])
    pts.append((cx + wts[k] * math.cos(a), cy + wts[k] * math.sin(a)))
d.line("poly", pts + [pts[0]], "#c2410c", 2, groups=[g])
for k, (px, py) in enumerate(pts):
    r = 8 if k == 0 else 5
    d.ellipse(f"dot{k}", px - r, py - r, 2 * r, 2 * r, "#e8431f" if k == 0 else "#c2410c", "#7c2d12", 1, [g])
d.text("drag", cx + 14, cy - 82, "drag", 14, "#c2410c", SANS, "left", [g])
d.text("browser_sub", 190, 640, "8 Concept spokes, weight w_i each\ne.g. practical, systems, hardware,\nsecurity. Drag is debounced 150 ms.", 14, BODY, SANS, "center", [g])
d.text("browser_sub2", 190, 735, "Feed and \"why this matched\"\nupdate from Firestore listeners.", 14, BODY, SANS, "center", [g])

# ---------- matching path ----------
d.service("api", 470, 180, 220, 110, "api", "steering maths\nindex writer", badge="Go")
d.service("embedder", 470, 370, 220, 90, "embedder", "bge-small · 384-d", kind="ml", badge="Py")
d.code("formula", 760, 330, 420, "steering maths (shared contract)",
       "d_i     = normalize(mean(E(pos_i)) - mean(E(neg_i)))\nsteered = normalize(base + sum_i w_i * d_i)\nscore   = e . steered", size=13)
d.cylinder("gcs", 1250, 170, 230, 130, "Cloud Storage", "index/v{N+1}/shard-K.f32\n+ shard-K.ids.json\nindex/meta.json", kind="store", name_size=16)
d.cylinder("firestore", 1250, 375, 230, 120, "Firestore", "subscriptions/{id}\nweights, index_version", kind="store", name_size=16)
d.service("matchers", 1580, 180, 280, 110, "matcher-0/1/2", "each reloads its own shards", badge="Go", name_size=17)
d.service("router", 1580, 340, 280, 90, "router", "carries index_version N+1", badge="Go")
d.topic("t_emb", 1580, 490, 190, 70, "events.embedded")
d.note("n_replay", 850, 490, 360, "Replay preview",
       "POST /subscriptions/{id}/replay?days=7\nruns archived event vectors against the\nnew vector in the api; nothing is saved.")

d.arrow("a_patch", [(344, 250), (466, 250)], "sync", "browser", "api", "PATCH\n/subscriptions/{id}", (338, 200), step=1, spos=(405, 278))
d.arrow("a_embed", [(580, 294), (580, 366)], "sync", "api", "embedder", "POST /embed, only if\nthe text changed", (592, 314), both=True, step=2, spos=(552, 330))
d.arrow("a_gcs", [(694, 235), (1246, 235)], "data", "api", "gcs", "write changed shard files, then meta.json last (version N+1)", (720, 205), step=4, spos=(1100, 235))
d.arrow("a_fs", [(694, 268), (1200, 268), (1200, 435), (1246, 435)], "data", "api", "firestore", "update subscription;\nreply {subscription, index_version}", (960, 278), step=5, spos=(1222, 350))
d.step("s3", 745, 322, 3)
d.arrow("a_ev", [(1675, 486), (1675, 434)], "async", "t_emb", "router", "next Event", (1687, 452), step=6, spos=(1648, 470))
d.arrow("a_rm", [(1720, 336), (1720, 294)], "sync", "router", "matchers", "Match(index_version=N+1)", (1714, 306), "right")
d.arrow("a_reload", [(1484, 235), (1576, 235)], "data", "gcs", "matchers", "lazy reload", (1530, 200), "center", step=7, spos=(1530, 262))

# ---------- Concept bridge ----------
g = d.gid("concept")
d.rect("concept", 470, 480, 340, 250, "ml", groups=[g])
d.text("c_title", 640, 492, "Concept (e.g. practical)", 17, INK, SANS, "center", [g])
d.text("c_d", 486, 530, "d_i  embedding direction, 384-d", 15, "#6d28d9", SANS, "left", [g])
d.text("c_d2", 486, 552, "concepts/vectors/{id}.embed.f32\nused for matching", 13, BODY, SANS, "left", [g])
d.line("c_div", [(486, 610), (794, 610)], "#a78bfa", 1, "dashed", [g])
d.text("c_v", 486, 650, "v_i  activation direction, hidden size", 15, "#6d28d9", SANS, "left", [g])
d.text("c_v2", 486, 672, "concepts/vectors/{id}.act.qwen2.5-1.5b\n.L{layer}.f32, used for generation", 13, BODY, SANS, "left", [g])
d.arrow("a_d", [(780, 476), (780, 444)], "data", "concept", "formula", "d_i", (790, 452))

# ---------- generation path ----------
d.service("briefing", 1010, 700, 330, 140, "briefing", "Qwen2.5-1.5B on Cloud Run L4, max 1\nforward hook adds sum_i w_i * v_i at one layer\nfrom a per-stream tensor", kind="ml", badge="Py", name_size=18)
d.arrow("a_ws", [(344, 790), (1006, 790)], "sync", "browser", "briefing", "WebSocket /ws: {start, sub_id, weights}, then {weights} frames up; tokens down", (360, 760), both=True, step=8, spos=(940, 818))
d.arrow("a_v", [(814, 700), (1006, 735)], "data", "concept", "briefing", "v_i", (886, 698))
d.code("frames", 1380, 700, 480, "frames (briefing WebSocket)",
       'up   {"type":"weights","weights":{"practical":0.4}}\ndown {"type":"token","text":"...","i":41}\ndown {"type":"weights_applied","at_token":42}', size=13)
d.text("g_note", 1380, 820, "Weights apply from the next token. Activation vectors are\northogonalised, the total norm is capped, and each Concept\nhas a calibrated max weight.", 13, BODY)

# ---------- notes + legend ----------
d.note("n_ryw", 40, 940, 590, "Read-your-writes, scoped",
       "The next Event after the PATCH returns is matched against v(N+1):\nits Match call carries the new index_version, and a matcher with an\nolder version reloads before it answers. Events already in flight may\nmatch vN. Each Delivery records the index_version it used.")
d.note("n_shard", 650, 940, 590, "The shard does not move",
       "A subscription's shard is fnv1a64(sub_id) % 12, so steering changes\nthe vector, not the placement. Only the changed shard files are\nwritten under index/v{N+1}/. meta.json is written last, so a reader\nnever sees a version whose files are missing.")
d.note("n_gpu", 1260, 940, 590, "Why the Briefing is separate",
       "Activation steering needs a model's hidden states, so it runs in\nthe briefing service, not in matching. A mid-stream weights frame\nchanges the next token only for its own stream. A GPU-minute guard\n(Firestore counter) and max 1 instance cap spend.")
d.legend(40, 1150)
d.save(OUT)
