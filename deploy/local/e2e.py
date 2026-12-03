"""Local end-to-end checks, run inside the compose network by e2e.sh.

  python e2e.py setup   wait for health, load the fixture index, round 1
  python e2e.py killed  round 2 with matcher-1 stopped: no lost matches
  python e2e.py jobs    Job Radar: a CV makes a profile, a job Event on
                        events.raw becomes a profile Delivery, a senior one
                        is removed by the seniority rule, and /activity
                        and /search report both
  python e2e.py tailor-stub
                        serve tailor's POST /parse with a fixed CV (no
                        Gemini locally); the api's TAILOR_URL points here

Uses only the standard library. Adapts to the services that are up
(SERVICES env, space-separated):
- api up: subscriptions are created through POST /subscriptions and
  deliveries are asserted in the Firestore emulator. Otherwise the
  fixture index is written straight to fake-gcs in the api's format.
- embedder up: Events go to events.raw as text and subscription vectors
  come from POST /embed. Otherwise Events go to events.embedded with
  fixture vectors, skipping the embed hop.
Matches are always read from a pull subscription on the matches topic,
and the expected match set is recomputed from the event vector each
Matches message carries, so the check does not trust the router.
"""

import base64
import hashlib
import json
import math
import os
import random
import struct
import sys
import time
import urllib.error
import urllib.parse
import urllib.request
from datetime import datetime, timezone

PROJECT = "wavelength-local"
BUCKET = "wavelength-local"
PUBSUB = "http://pubsub:8085/v1/projects/" + PROJECT
GCS = "http://gcs:4443"
FIRESTORE = f"http://firestore:8080/v1/projects/{PROJECT}/databases/(default)/documents"
STATE = "/state/e2e.json"
PULL_SUB = "e2e-matches"
DIM, SHARDS = 384, 12
WORKERS = ["matcher-0", "matcher-1", "matcher-2"]
SERVICES = set(os.environ.get("SERVICES", "").split())
HEALTH = {
    "router": "http://router:8002/healthz",
    "matcher-0": "http://matcher-0:9000/healthz",
    "matcher-1": "http://matcher-1:9000/healthz",
    "matcher-2": "http://matcher-2:9000/healthz",
    "embedder": "http://embedder:8001/healthz",
    "api": "http://api:8000/healthz",
    "ingest": "http://ingest:8003/healthz",
}

# Three topics, two subscriptions each; one distractor that matches nothing.
TOPICS = [
    ("gpu", "Faster attention kernels on GPUs", "A fused attention kernel that cuts memory traffic on GPUs and speeds up training of transformers."),
    ("raft", "Raft consensus in production", "Lessons from running Raft-based replicated logs: leader election, membership changes and snapshotting."),
    ("rust", "Rust async runtimes compared", "Benchmarks of Tokio and other async runtimes for network services written in Rust."),
]
DISTRACTOR = "Sourdough bread baking with a long cold fermentation"


def log(*a):
    print("e2e:", *a, flush=True)


def fail(msg):
    print("e2e: FAIL:", msg, flush=True)
    sys.exit(1)


def http(method, url, body=None, headers=None, raw=None, timeout=30):
    data = raw if raw is not None else (json.dumps(body).encode() if body is not None else None)
    req = urllib.request.Request(url, data=data, method=method, headers=headers or {})
    if body is not None:
        req.add_header("Content-Type", "application/json")
    try:
        with urllib.request.urlopen(req, timeout=timeout) as r:
            text = r.read()
            return r.status, (json.loads(text) if text and text[:1] in b"[{" else text)
    except urllib.error.HTTPError as e:
        return e.code, e.read()


def wait(name, url, timeout=180):
    deadline = time.time() + timeout
    while time.time() < deadline:
        try:
            code, _ = http("GET", url, timeout=5)
            if code == 200:
                return
        except OSError:
            pass
        time.sleep(1)
    fail(f"{name} not healthy at {url} after {timeout}s")


def fnv1a64(s):
    h = 0xCBF29CE484222325
    for b in s.encode():
        h = ((h ^ b) * 0x100000001B3) & 0xFFFFFFFFFFFFFFFF
    return h


def placement():
    return {str(s): sorted(WORKERS, key=lambda w: fnv1a64(f"{s}:{w}"), reverse=True)[:2] for s in range(SHARDS)}


def unit(v):
    n = math.sqrt(sum(x * x for x in v))
    return [x / n for x in v]


def dot(a, b):
    return sum(x * y for x, y in zip(a, b))


def now():
    return datetime.now(timezone.utc).isoformat().replace("+00:00", "Z")


# ---------- fixture vectors and subscriptions ----------

def fixture_vectors():
    """Sub and event vectors without an embedder: each topic is a random
    direction; its two subs and its event sit close to it."""
    rng = random.Random(25)
    rand = lambda: unit([rng.gauss(0, 1) for _ in range(DIM)])
    out = {}
    for key, _, _ in TOPICS:
        base = rand()
        noise = lambda: unit([b + 0.25 * x for b, x in zip(base, rand())])
        out[key] = {"subs": [noise(), noise()], "event": noise()}
    out["distractor"] = rand()
    return out


def embed(texts):
    code, r = http("POST", "http://embedder:8001/embed", {"texts": texts}, timeout=120)
    if code != 200:
        fail(f"embedder /embed returned {code}: {r!r}")
    return r["vectors"]


def subscriptions():
    """[(sub_id, text, threshold, vector-or-None)]. Sub ids are fixed so
    shard placement, and so which subs live on matcher-1, is stable."""
    subs = []
    for key, title, text in TOPICS:
        subs.append((f"e2e-{key}-a", title, 0.8))
        subs.append((f"e2e-{key}-b", text, 0.8))
    subs.append(("e2e-distractor", DISTRACTOR, 0.8))
    if "embedder" in SERVICES:
        vecs = embed([t for _, t, _ in subs])
    else:
        fv = fixture_vectors()
        vecs = [v for key, _, _ in TOPICS for v in fv[key]["subs"]] + [fv["distractor"]]
    return [(i, t, th, v) for (i, t, th), v in zip(subs, vecs)]


def write_index(subs):
    """Writes the index as the api's internal/index does: shard files under
    index/v{N}/, meta.json last."""
    http("POST", f"{GCS}/storage/v1/b?project={PROJECT}", {"name": BUCKET})
    code, meta = http("GET", f"{GCS}/storage/v1/b/{BUCKET}/o/{urllib.parse.quote('index/meta.json', safe='')}?alt=media")
    version = (meta["version"] if code == 200 and isinstance(meta, dict) else 0) + 1
    by_shard = {}
    for sid, _, th, vec in subs:
        by_shard.setdefault(fnv1a64(sid) % SHARDS, []).append((sid, th, vec))
    files = {}
    for s, rows in by_shard.items():
        f = f"index/v{version}/shard-{s}"
        put(f + ".ids.json", json.dumps([{"sub_id": r[0], "threshold": r[1]} for r in rows]).encode())
        put(f + ".f32", b"".join(struct.pack(f"<{DIM}f", *r[2]) for r in rows))
        files[str(s)] = f
    put("index/meta.json", json.dumps({
        "version": version, "dim": DIM, "embed_model": "bge-small-en-v1.5", "shards": SHARDS,
        "replication": 2, "workers": WORKERS, "placement": placement(), "shard_files": files,
        "created_at": now(),
    }).encode())
    return version


def put(name, data):
    url = f"{GCS}/upload/storage/v1/b/{BUCKET}/o?uploadType=media&name={urllib.parse.quote(name, safe='')}"
    code, r = http("POST", url, raw=data, headers={"Content-Type": "application/octet-stream"})
    if code != 200:
        fail(f"gcs upload {name}: {code} {r!r}")


def index_placement():
    code, meta = http("GET", f"{GCS}/storage/v1/b/{BUCKET}/o/{urllib.parse.quote('index/meta.json', safe='')}?alt=media")
    if code != 200 or not isinstance(meta, dict):
        fail(f"read index/meta.json: {code} {meta!r}")
    return meta["placement"]


def create_via_api(subs):
    """Returns [(api sub id, fixture name, threshold)]."""
    out = []
    for name, text, th, _ in subs:
        code, r = http("POST", "http://api:8000/subscriptions", {"text": text, "threshold": th},
                       headers={"X-Dev-User": "e2e-user"})
        if code not in (200, 201):
            fail(f"api POST /subscriptions: {code} {r!r}")
        out.append((r["id"], name, th))
    return out


# ---------- events and matches ----------

def publish(round_no, vectors):
    """Publishes one Event per topic; returns {event_id: topic key}."""
    ids = {}
    msgs = []
    for key, title, text in TOPICS:
        source_id = f"e2e-{round_no}-{key}-{int(time.time())}"
        event_id = hashlib.sha256(f"rss:{source_id}".encode()).hexdigest()[:16]
        ev = {
            "event_id": event_id, "source": "rss", "source_id": source_id,
            "url": f"https://example.com/{source_id}", "title": title, "text": text,
            "published_at": now(),
            "content_hash": hashlib.sha256(f"{title}\n{text}".encode()).hexdigest(),
            "run": None, "trace": {"published_at": now()},
        }
        if "embedder" not in SERVICES:
            ev["embed_model"] = "bge-small-en-v1.5"
            ev["vector"] = vectors[key]["event"]
        msgs.append({"data": base64.b64encode(json.dumps(ev).encode()).decode()})
        ids[event_id] = key
    topic = "events.raw" if "embedder" in SERVICES else "events.embedded"
    code, r = http("POST", f"{PUBSUB}/topics/{topic}:publish", {"messages": msgs})
    if code != 200:
        fail(f"publish to {topic}: {code} {r!r}")
    log(f"round {round_no}: published {len(msgs)} Events to {topic}")
    return ids


def collect(event_ids, timeout=120):
    """Pulls Matches until every event id has arrived. Redeliveries of
    the same event are kept once."""
    got = {}
    deadline = time.time() + timeout
    while time.time() < deadline and set(event_ids) - set(got):
        code, r = http("POST", f"{PUBSUB}/subscriptions/{PULL_SUB}:pull", {"maxMessages": 50}, timeout=30)
        if code != 200:
            fail(f"pull {PULL_SUB}: {code} {r!r}")
        acks = []
        for m in r.get("receivedMessages", []):
            acks.append(m["ackId"])
            msg = json.loads(base64.b64decode(m["message"]["data"]))
            if msg["event_id"] in event_ids:
                got.setdefault(msg["event_id"], msg)
        if acks:
            http("POST", f"{PUBSUB}/subscriptions/{PULL_SUB}:acknowledge", {"ackIds": acks})
        else:
            time.sleep(0.5)
    missing = set(event_ids) - set(got)
    if missing:
        fail(f"no Matches within {timeout}s for events {sorted(missing)}")
    return got


def expected(msg, subs):
    """The exact match set, recomputed from the event vector the router
    published and the subscription vectors the fixture loaded."""
    return {sid for sid, _, th, vec in subs if dot(msg["vector"], vec) >= th - 1e-6}


def check_round(round_no, msgs, subs, events, killed):
    lost = 0
    for eid, msg in msgs.items():
        want = expected(msg, subs)
        found = {m["sub_id"] for m in msg["matches"]}
        route = msg.get("route") or {}
        trace = msg.get("trace") or {}
        calls = route.get("calls") or []
        summary = ", ".join(f"{c['worker']}:{c['role']}:{c['status']}" for c in calls)
        log(f"round {round_no} event {eid} ({events[eid]}): {len(found)}/{len(want)} matches, "
            f"degraded={route.get('degraded')} calls=[{summary}]")
        if not want:
            fail(f"event {eid}: fixture produced no expected matches")
        if found != want:
            lost += len(want - found)
            log(f"  missing {sorted(want - found)} extra {sorted(found - want)}")
        for hop in ("published_at", "routed_at", "matched_at"):
            if not trace.get(hop):
                fail(f"event {eid}: trace.{hop} missing: {trace}")
        if route.get("mode") != "sharded" or not calls:
            fail(f"event {eid}: route {route}")
        if route.get("degraded"):
            fail(f"event {eid}: route degraded")
        # A stopped container's address may drop connects silently, so the
        # hedge can answer first and matcher-1's call is still in flight
        # ("cancelled"); that counts only if a hedge or failover answered.
        m1_failed = any(c["worker"] == "matcher-1" and c["status"] in ("unavailable", "timeout") for c in calls)
        m1_covered = any(c["worker"] == "matcher-1" and c["status"] == "cancelled" for c in calls) and \
            any(c["status"] in ("hedged", "failover") for c in calls)
        if killed and not (m1_failed or m1_covered):
            fail(f"event {eid}: matcher-1 is stopped but no failed or covered call to it was recorded")
    if lost:
        fail(f"round {round_no}: {lost} matches lost")
    log(f"round {round_no}: every expected match found, none degraded")


def check_deliveries(msgs, api_ids):
    """Every (subscription, event) match must become a Delivery with route
    and hops. Reads the emulator with the owner bypass token."""
    name_to_id = {name: sid for sid, name, _ in api_ids}
    want = {f"{name_to_id.get(m['sub_id'], m['sub_id'])}__{eid}" for eid, msg in msgs.items() for m in msg["matches"]}
    deadline = time.time() + 60
    missing = want
    while time.time() < deadline:
        missing = set()
        for doc_id in want:
            code, d = http("GET", f"{FIRESTORE}/deliveries/{doc_id}", headers={"Authorization": "Bearer owner"})
            if code != 200:
                missing.add(doc_id)
                continue
            f = d.get("fields", {})
            if "route" not in f or "hops" not in f:
                fail(f"delivery {doc_id} lacks route or hops: {sorted(f)}")
        if not missing:
            log(f"{len(want)} deliveries present with route and hops")
            return
        time.sleep(1)
    fail(f"deliveries missing after 60s: {sorted(missing)}")


# ---------- phases ----------

def setup():
    log("services up:", " ".join(sorted(SERVICES)) or "(none)")
    if "router" not in SERVICES or not {"matcher-0", "matcher-1", "matcher-2"} <= SERVICES:
        fail("router and all three matchers are required")
    wait("pubsub", f"{PUBSUB}/topics/matches")
    wait("firestore", "http://firestore:8080/")
    wait("gcs", f"{GCS}/storage/v1/b")
    for s in sorted(SERVICES):
        wait(s, HEALTH[s])
    log("all services healthy")
    http("DELETE", f"{PUBSUB}/subscriptions/{PULL_SUB}")
    code, r = http("PUT", f"{PUBSUB}/subscriptions/{PULL_SUB}", {"topic": f"projects/{PROJECT}/topics/matches"})
    if code != 200:
        fail(f"create pull subscription: {code} {r!r}")

    subs = subscriptions()
    api_ids = []
    if "api" in SERVICES:
        api_ids = create_via_api(subs)
        # The index then holds api ids; map them back to fixture vectors.
        by_name = {name: (t, th, v) for name, t, th, v in subs}
        subs = [(sid, *by_name[name]) for sid, name, _ in api_ids]
        log(f"created {len(subs)} subscriptions through the api")
    else:
        version = write_index(subs)
        log(f"wrote fixture index v{version} ({len(subs)} subscriptions) to fake-gcs")
    # The placement the router uses is the one in the index: the api's
    # bounded-load placement differs from plain rendezvous.
    live = index_placement()
    on_m1 = [sid for sid, *_ in subs if "matcher-1" in live[str(fnv1a64(sid) % SHARDS)]]
    log(f"{len(on_m1)} subscriptions have a replica on matcher-1")
    if not on_m1:
        fail("no subscription is placed on matcher-1; the kill check would prove nothing")

    vectors = fixture_vectors()
    events = publish(1, vectors)
    msgs = collect(events)
    check_round(1, msgs, subs, events, killed=False)
    if api_ids:
        check_deliveries(msgs, api_ids)
    os.makedirs(os.path.dirname(STATE), exist_ok=True)
    with open(STATE, "w") as f:
        json.dump({"subs": subs, "api_ids": api_ids}, f)


def killed():
    with open(STATE) as f:
        st = json.load(f)
    subs = [tuple(s) for s in st["subs"]]
    events = publish(2, fixture_vectors())
    msgs = collect(events)
    check_round(2, msgs, subs, events, killed=True)
    if st["api_ids"]:
        check_deliveries(msgs, st["api_ids"])


# ---------- Job Radar ----------

USER = {"X-Dev-User": "e2e-owner"}
CV_BULLET = ("Built a Go service on Kubernetes that streams payment events through Kafka "
             "and serves fraud scores in under ten milliseconds")
# The stub tailor's parse of any CV: a graduate in London, so the profile
# rules are country GB and seniority at most junior.
PARSED = {"bullets": [{"id": "b1", "section": "Experience", "text": CV_BULLET}],
          "skills": ["Go", "Kubernetes", "Kafka"], "seniority": "grad",
          "locations": ["London, UK"], "visa_needed": False}


def tailor_stub():
    from http.server import BaseHTTPRequestHandler, HTTPServer

    class H(BaseHTTPRequestHandler):
        def reply(self, code, body):
            b = json.dumps(body).encode()
            self.send_response(code)
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(b)))
            self.end_headers()
            self.wfile.write(b)

        def do_GET(self):
            self.reply(200, {"ok": True})

        def do_POST(self):
            self.rfile.read(int(self.headers.get("Content-Length") or 0))
            self.reply(200, PARSED) if self.path == "/parse" else self.reply(404, {})

    HTTPServer(("0.0.0.0", 8005), H).serve_forever()


def job_event(key, title, seniority):
    source_id = f"e2e-job-{key}-{int(time.time())}"
    event_id = hashlib.sha256(f"job:greenhouse:e2e:{source_id}".encode()).hexdigest()[:16]
    text = CV_BULLET
    return {
        "event_id": event_id, "kind": "job", "lifecycle": "opened",
        "source": "greenhouse", "source_id": source_id, "url": f"https://example.com/jobs/{source_id}",
        "title": title, "text": text, "published_at": now(),
        "content_hash": hashlib.sha256(f"{title}\n{text}".encode()).hexdigest(),
        "company": {"id": "e2e-co", "name": "E2E Co"},
        "location": {"raw": "London", "country": "GB", "city": "London"},
        "seniority": seniority, "remote": "unknown", "field": "software", "skills": ["Go", "Kafka"],
        "run": None, "trace": {"published_at": now()},
    }


def jobs():
    if not {"api", "embedder"} <= SERVICES:
        log("jobs: skipped, needs the api and the embedder")
        return
    wait("tailor-stub", "http://tailor-stub:8005/healthz")
    for w in WORKERS:
        wait(w, HEALTH[w])
    code, p = http("POST", "http://api:8000/profile/cv", {"tex": "\\documentclass{article}"}, headers=USER, timeout=90)
    if code != 200:
        fail(f"POST /profile/cv: {code} {p!r}")
    rules = p.get("rules") or {}
    log(f"profile sub {p['sub_id']} rules country={rules.get('country')} seniority_max={rules.get('seniority_max')}")

    fit = job_event("fit", "Backend engineer, payments", "junior")
    senior = job_event("senior", "Senior backend engineer, payments", "senior")
    code, r = http("POST", f"{PUBSUB}/topics/events.raw:publish", {"messages": [
        {"data": base64.b64encode(json.dumps(e).encode()).decode()} for e in (fit, senior)]})
    if code != 200:
        fail(f"publish jobs to events.raw: {code} {r!r}")
    log(f"published job Events fit={fit['event_id']} senior={senior['event_id']}")

    doc = f"{p['sub_id']}__{fit['event_id']}"
    deadline = time.time() + 90
    while time.time() < deadline:
        code, d = http("GET", f"{FIRESTORE}/deliveries/{doc}", headers={"Authorization": "Bearer owner"})
        if code == 200:
            break
        time.sleep(1)
    else:
        fail(f"no profile Delivery {doc} within 90s")
    log(f"profile Delivery {doc} written")

    # The archive is fed by its own push from events.embedded, so poll.
    deadline = time.time() + 60
    outcomes = {}
    while time.time() < deadline:
        code, a = http("GET", "http://api:8000/activity", headers=USER)
        if code != 200:
            fail(f"GET /activity: {code} {a!r}")
        outcomes = {e["event_id"]: e for e in a["events"]}
        if fit["event_id"] in outcomes and senior["event_id"] in outcomes:
            break
        time.sleep(1)
    else:
        fail(f"/activity lacks the job Events after 60s: {sorted(outcomes)}")
    f, s = outcomes[fit["event_id"]], outcomes[senior["event_id"]]
    if f["outcome"] != "delivered" or not f.get("index_version"):
        fail(f"/activity fit job: {f}")
    if s["outcome"] != "removed" or s.get("rule") != "seniority":
        fail(f"/activity senior job: {s}")
    log(f"/activity: fit delivered (score {f['score']}), senior removed by {s['rule']}")
    code, sr = http("GET", f"{FIRESTORE}/deliveries/{p['sub_id']}__{senior['event_id']}", headers={"Authorization": "Bearer owner"})
    if code == 200:
        fail("the senior job was delivered despite the seniority rule")

    code, res = http("POST", "http://api:8000/search", {"text": "Go payments backend"}, headers=USER)
    if code != 200:
        fail(f"POST /search: {code} {res!r}")
    ids = [x["event_id"] for x in res["results"]]
    if fit["event_id"] not in ids:
        fail(f"/search lacks the fit job: {res}")
    log(f"/search: {len(ids)} results, fit job included")


if __name__ == "__main__":
    if sys.argv[1] == "tailor-stub":
        tailor_stub()
    {"setup": setup, "killed": killed, "jobs": jobs}[sys.argv[1]]()
    log("PASS", sys.argv[1])
