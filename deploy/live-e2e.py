"""One live Event end to end on the deployed system.

    PROJECT_ID=... uv run --with websockets python deploy/live-e2e.py

1. POST api /sandbox: a visitor subscription whose text is the first event
   ingest will replay, so the match does not depend on tuning.
2. POST ingest /replay {count: 1}: events.raw -> embedder -> router ->
   matchers -> matches -> api /push/matches -> Firestore.
3. Poll Firestore for a deliveries doc with that sub_id (route + hops).
4. Open the briefing WebSocket as a visitor from the hosting origin and wait
   for the first token on that sandbox subscription.
Uses gcloud for tokens; needs roles/run.invoker on ingest (project owners
have it). Exits non-zero on the first failed step.
"""

from __future__ import annotations

import asyncio
import json
import os
import subprocess
import sys
import time
import urllib.request

import websockets

PROJECT = os.environ["PROJECT_ID"]
REGION = os.environ.get("REGION", "europe-west1")
SITE = os.environ.get("HOSTING_SITE", "wavelength-es01")
BUCKET = f"{PROJECT}-wavelength"
ORIGIN = f"https://{SITE}.web.app"


def sh(*args: str) -> str:
    return subprocess.run(args, check=True, capture_output=True, text=True).stdout.strip()


def url(svc: str) -> str:
    return sh("gcloud", "run", "services", "describe", svc, "--project", PROJECT, "--region", REGION,
              "--format", "value(status.url)")


def call(method: str, u: str, body=None, headers=None, timeout=180):
    data = json.dumps(body).encode() if body is not None else None
    req = urllib.request.Request(u, data=data, method=method,
                                 headers={"Content-Type": "application/json", "Origin": ORIGIN, **(headers or {})})
    try:
        with urllib.request.urlopen(req, timeout=timeout) as r:
            return r.status, json.loads(r.read() or b"null")
    except urllib.error.HTTPError as e:
        return e.code, e.read().decode()[:500]


def step(name: str):
    print(f"==> {name}", flush=True)
    return time.monotonic()


def die(msg: str):
    print(f"FAIL: {msg}", flush=True)
    sys.exit(1)


def firestore_deliveries(sub_id: str, token: str) -> list[dict]:
    q = {"structuredQuery": {"from": [{"collectionId": "deliveries"}],
                             "where": {"fieldFilter": {"field": {"fieldPath": "sub_id"}, "op": "EQUAL",
                                                       "value": {"stringValue": sub_id}}}}}
    u = f"https://firestore.googleapis.com/v1/projects/{PROJECT}/databases/(default)/documents:runQuery"
    code, out = call("POST", u, q, {"Authorization": f"Bearer {token}", "x-goog-user-project": PROJECT})
    if code != 200:
        die(f"firestore query {code}: {out}")
    return [r["document"] for r in out if "document" in r]


def summarise(doc: dict) -> str:
    f = doc["fields"]
    keys = sorted(f)
    route = f.get("route", {}).get("mapValue", {}).get("fields", {})
    calls = route.get("calls", {}).get("arrayValue", {}).get("values", [])
    hops = sorted(f.get("hops", {}).get("mapValue", {}).get("fields", {}))
    return (f"{doc['name'].rsplit('/', 1)[-1]} fields={keys} route.mode="
            f"{route.get('mode', {}).get('stringValue')} calls={len(calls)} hops={hops}")


async def briefing(ws_url: str, sub_id: str) -> None:
    t = step(f"briefing WebSocket {ws_url} (Origin {ORIGIN})")
    async with websockets.connect(ws_url, origin=ORIGIN, open_timeout=300, max_size=None) as ws:
        print(f"  accepted after {time.monotonic() - t:.1f}s", flush=True)
        await ws.send(json.dumps({"type": "start", "sub_id": sub_id, "weights": {}, "max_tokens": 40}))
        first, text = None, ""
        async for raw in ws:
            f = json.loads(raw)
            if f["type"] == "token":
                if first is None:
                    first = time.monotonic() - t
                    print(f"  first token after {first:.1f}s", flush=True)
                text += f["text"]
            elif f["type"] == "done":
                print(f"  done: {f}", flush=True)
                break
            elif f["type"] == "error":
                die(f"briefing error {f}")
        if first is None:
            die("no token")
        print(f"  text: {text.strip()[:200]!r}", flush=True)


def main() -> None:
    api, ingest, brief = url("api"), url("ingest"), url("briefing")
    ev = json.loads(sh("gcloud", "storage", "cat", "-r", "0-200000",
                       f"gs://{BUCKET}/assets/snapshot/events.jsonl").splitlines()[0])
    print(f"event {ev['event_id']}: {ev['title']}")

    t = step(f"sandbox subscription at {api}")
    code, out = call("POST", f"{api}/sandbox", {"text": f"{ev['title']}. {ev['text'][:600]}", "threshold": 0.5})
    if code != 201:
        die(f"/sandbox {code}: {out}")
    sub, tok = out["subscription"], out["token"]
    print(f"  {code} in {time.monotonic() - t:.1f}s: {sub['id']} index_version={sub.get('index_version')}")

    t = step(f"replay 1 event via {ingest}")
    id_tok = sh("gcloud", "auth", "print-identity-token")
    code, out = call("POST", f"{ingest}/replay", {"rate_per_s": 1, "count": 1}, {"Authorization": f"Bearer {id_tok}"})
    if code != 200:
        die(f"/replay {code}: {out}")
    print(f"  {code} in {time.monotonic() - t:.1f}s: {out}")

    step("wait for the delivery in Firestore")
    access = sh("gcloud", "auth", "print-access-token")
    deadline = time.monotonic() + 180
    docs = []
    while time.monotonic() < deadline and not docs:
        docs = firestore_deliveries(sub["id"], access)
        if not docs:
            time.sleep(3)
    if not docs:
        die("no delivery within 180s")
    print(f"  after {time.monotonic() - t:.1f}s from replay: {summarise(docs[0])}")
    code, out = call("GET", f"{api}/subscriptions/{sub['id']}/deliveries", headers={"X-Sandbox-Token": tok})
    if code != 200 or not out:
        die(f"api deliveries {code}: {out}")
    print(f"  api lists {len(out)} delivery(ies) for the sandbox token")

    asyncio.run(briefing(brief.replace("https://", "wss://") + "/ws", sub["id"]))
    print("==> live e2e passed")


if __name__ == "__main__":
    main()
