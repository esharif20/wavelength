import sys
from lib import *

d = Diagram()
OUT = sys.argv[1]
d.text("title", 40, 22, "Wavelength · 05 Worker failure and recovery", 30, TITLE)
d.text("subtitle", 40, 64, "Time runs downward. Placement is the computed one: matcher-1 is primary for shards 0 4 8 11, and matcher-0 holds their second replicas.", 16, BODY)

C = dict(ev=170, rt=470, m1=770, m0=1060, m2=1340, mt=1580, api=1790)
BANDS = [("A", 200, 700, "A. matcher-1 is unavailable: the router fails over to the other replica, no match is lost"),
         ("B", 720, 970, "B. both replicas of a shard are down: the route says degraded, nothing pretends to be complete"),
         ("C", 990, 1470, "C. a publish fails or a message is delivered twice: redelivery plus idempotent writes make it harmless")]
for k, y0, y1, _ in BANDS:
    d.zone(f"band{k}", 40, y0, 1850, y1 - y0, "", size=1)
    d.by[f"band{k}_label"]["text"] = " "; d.by[f"band{k}_label"]["originalText"] = " "

# lifelines
for name, x in C.items():
    d.line(f"life_{name}", [(x, 186), (x, 1440)], "#cbd5e1", 2, "dashed")
for k, y0, y1, lab in BANDS:
    d.rect(f"lbl_bg{k}", 52, y0 + 6, tw(lab, 16, SANS) + 20, 28, "note", fill="#ffffff", stroke="#ffffff")
    d.text(f"lbl{k}", 62, y0 + 10, lab, 16, TITLE)

# headers
d.topic("h_ev", C["ev"] - 95, 100, 190, 76, "events.embedded")
d.service("h_rt", C["rt"] - 95, 100, 190, 76, "router", "scatter-gather", badge="Go")
d.service("h_m1", C["m1"] - 95, 100, 190, 76, "matcher-1", "primary: 0 4 8 11", kind="w1" if False else "service", badge="Go")
d.service("h_m0", C["m0"] - 95, 100, 190, 76, "matcher-0", "primary: 1 5 9 10", badge="Go")
d.service("h_m2", C["m2"] - 95, 100, 190, 76, "matcher-2", "primary: 2 3 6 7", badge="Go")
d.topic("h_mt", C["mt"] - 90, 100, 180, 76, "matches")
d.service("h_api", C["api"] - 75, 100, 150, 76, "api", "delivery writer", badge="Go", name_size=17)

def msg(id, y, a, b, kind, label, step=None, lw=None):
    x1, x2 = C[a], C[b]
    d.arrow(id, [(x1, y), (x2, y)], kind, None, None, label, ((x1 + x2) / 2, y - 21), "center", sw=2)
    if step is not None:
        sgn = 1 if x2 > x1 else -1
        d.step(id + "_n", x1 + 24 * sgn, y, step)

def cross(id, x, y, color="#b91c1c", r=11):
    d.line(id + "_a", [(x - r, y - r), (x + r, y + r)], color, 4)
    d.line(id + "_b", [(x - r, y + r), (x + r, y - r)], color, 4)

def callout(id, x, y, w, title, body, kind="note"):
    d.note(id, x, y, w, title, body, kind=kind)

# ---------- Band A ----------
msg("A1", 262, "ev", "rt", "async", "push Event (vector)", 1)
msg("A2", 304, "rt", "m1", "sync", "Match(shards 0 4 8 11)", 2)
msg("A2b", 346, "rt", "m0", "sync", "Match(shards 1 5 9 10)")
msg("A2c", 388, "rt", "m2", "sync", "Match(shards 2 3 6 7)")
cross("xA", C["m1"] + 40, 304)
d.text("A_nr", C["m1"] + 62, 292, "no reply", 15, "#b91c1c")
msg("A3b", 432, "m0", "rt", "sync", "ok")
msg("A3c", 458, "m2", "rt", "sync", "ok")
callout("nA1", 1420, 250, 450, "What the router sees",
        "UNAVAILABLE comes back at once. A slow or dead\nmatcher hits the 150 ms deadline. A slow one is also\nhedged after the p95 delay (starts at 50 ms).", kind="fail")
msg("A4", 520, "rt", "m0", "fail", "Match(shards 0 4 8 11): failover to the other replica", 3)
msg("A5", 566, "m0", "rt", "sync", "ok: the shards' matches", 4)
msg("A6", 620, "rt", "mt", "async", "publish Matches {route.degraded: false, calls[...]}", 5)
d.arrow("A7", [(C["mt"], 666), (C["api"], 666)], "async", None, None, "push", ((C["mt"] + C["api"]) / 2, 644), "center")
d.step("A7_n", C["mt"] + 24, 666, 6)
callout("nA2", 60, 560, 360, "Result", "12 of 12 shards answered. route.calls keeps\nthe evidence: matcher-1 timeout, matcher-0 failover.\nNo match is lost (fake-matcher test, recall 1.0).", kind="note")

# ---------- Band B ----------
msg("B1", 782, "rt", "m1", "sync", "Match(shards 0 4 8 11)", 1)
cross("xB1", C["m1"] + 40, 782)
msg("B2", 828, "rt", "m0", "fail", "failover: same shards", 2)
cross("xB2", C["m0"] + 40, 828)
d.text("B_nr", C["m0"] + 62, 816, "no reply", 15, "#b91c1c")
msg("B3", 876, "rt", "m2", "sync", "Match(shards 2 3 6 7)")
msg("B3b", 906, "m2", "rt", "sync", "ok")
msg("B4", 950, "rt", "mt", "async", "publish Matches {route.degraded: true}", 3)
callout("nB", 1420, 760, 450, "matcher-0 and matcher-1 both down",
        "Shards 0 1 4 5 8 9 10 11 have no live replica; 2 3 6 7\nstill answer from matcher-2. The router publishes what it\nhas, flagged degraded, and acks the push. The Inspector\nand the Delivery's route show it.", kind="fail")

# ---------- Band C ----------
msg("C1", 1062, "ev", "rt", "async", "push Event, attempt 1", 1)
d.arrow("C2", [(C["rt"], 1106), (C["mt"] - 70, 1106)], "failasync", None, None, "publish to matches fails", ((C["rt"] + C["mt"]) / 2 - 30, 1085), "center")
d.step("C2_n", C["rt"] + 24, 1106, 2)
cross("xC", C["mt"] - 50, 1106)
msg("C3", 1150, "rt", "ev", "fail", "503: Pub/Sub will redeliver", 3)
msg("C4", 1196, "ev", "rt", "async", "push Event, attempt 2", 4)
callout("nC2", 620, 1160, 680, "Cold start and recovery",
        "A restarted matcher loads index/meta.json and the shards it holds\nfrom GCS before it serves; failover covers its shards meanwhile.\nAfter a PATCH the router sends each matcher an empty Match (warm),\nso the first Event on a new version is not published degraded.")
msg("C5", 1320, "rt", "mt", "async", "publish Matches (same event_id)", 5)
msg("C6", 1376, "mt", "api", "async", "push, and again later", 6)
d.by["C6_label"]["x"] += 18
callout("nC1", 60, 1352, 540, "api: create-if-absent",
        "deliveries/{sub}__{event} exists, so the second write is a no-op\nand the api returns 2xx. A transient api error returns 5xx; after\n5 attempts the message moves to matches.dlq.")
d.legend(40, 1500)
d.save(OUT)
