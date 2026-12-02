"""Writes web/public/demo/steer.json: the demo Subscription, the 8 Concepts and a 7-day candidate pool of
real Events, with the weight-independent dot products the browser needs to re-score exactly:
per Event eb = e.b and ed[i] = e.d_i; once bb = b.b, bd[i] = b.d_i and dd[i][j] = d_i.d_j.
Then score(w) = (eb + sum w_i ed[i]) / sqrt(bb + 2 sum w_i bd[i] + sum_ij w_i w_j dd[i][j]), the same
number lab/steering.py explain() returns, so a drag re-sorts on real maths without the api.

Run from the repo root with the lab environment (bge-small-en-v1.5 on CPU, about a minute):
  lab/.venv/bin/python web/scripts/demo_export.py
"""
import json
import random
import sys
from datetime import datetime, timedelta, timezone
from pathlib import Path

import numpy as np

ROOT = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(ROOT / "lab"))
from embedder_model import MODEL_ID, encode  # noqa: E402

TEXT = "Efficient inference for small language models on commodity hardware"
WEIGHTS = {"practical": 0.3, "efficiency": 0.4, "security": -0.2}
ABOVE = 6  # items on the wavelength at the demo weights; the threshold is placed just under the 6th
POOL = 120
OUT = ROOT / "web" / "public" / "demo" / "steer.json"


def main() -> None:
    curated = json.loads((ROOT / "concepts" / "curated.json").read_text())
    ids = [c["id"] for c in curated]
    dirs = np.stack([np.fromfile(ROOT / "concepts" / "vectors" / f"{i}.embed.f32", dtype="<f4") for i in ids]).astype(np.float64)

    events = [json.loads(l) for l in (ROOT / "snapshot" / "events.jsonl").open()]
    end = max(datetime.fromisoformat(e["published_at"].replace("Z", "+00:00")) for e in events if e.get("published_at"))
    start = end - timedelta(days=7)
    week = [e for e in events if e.get("published_at") and datetime.fromisoformat(e["published_at"].replace("Z", "+00:00")) >= start]

    b = encode([TEXT])[0].astype(np.float64)
    E = encode([e["title"] + "\n" + (e.get("text") or "") for e in week]).astype(np.float64)
    w = np.array([WEIGHTS.get(i, 0.0) for i in ids])
    eb, ed = E @ b, E @ dirs.T
    bb, bd, dd = float(b @ b), dirs @ b, dirs @ dirs.T
    norm = np.sqrt(bb + 2 * w @ bd + w @ dd @ w)
    score = (eb + ed @ w) / norm

    order = np.argsort(-score)
    threshold = float(np.floor((score[order[ABOVE - 1]] - 0.002) * 100) / 100)
    # The pool keeps the top of the week (so steering has room to move), a band just under the bar
    # (so small drags cross it) and a random sample of the rest (so the bottom of the table is honest).
    top = list(order[:60])
    rest = [int(i) for i in order[60:]]
    random.Random(7).shuffle(rest)
    pick = sorted(set(top + rest[: POOL - len(top)]), key=lambda i: -score[i])

    r5 = lambda x: round(float(x), 5)
    OUT.parent.mkdir(parents=True, exist_ok=True)
    OUT.write_text(json.dumps({
        "recorded_at": end.strftime("%Y-%m-%dT%H:%M:%SZ"),
        "window_days": 7,
        "embed_model": MODEL_ID,
        "note": "Real Events from snapshot/events.jsonl, embedded with the production model. Dot products are weight independent.",
        "concepts": [{"id": c["id"], "name": c["name"], "description": c["description"], "max_weight": c["max_weight"]} for c in curated],
        "subscription": {
            "id": "demo", "owner_uid": "demo", "text": TEXT, "threshold": threshold, "weights": WEIGHTS,
            "index_version": 1, "created_at": start.strftime("%Y-%m-%dT%H:%M:%SZ"), "updated_at": end.strftime("%Y-%m-%dT%H:%M:%SZ"),
        },
        "dots": {"bb": r5(bb), "bd": [r5(x) for x in bd], "dd": [[r5(x) for x in row] for row in dd]},
        "events": [{
            "event_id": week[i]["event_id"], "title": week[i]["title"], "url": week[i]["url"], "source": week[i]["source"],
            "published_at": week[i]["published_at"], "eb": r5(eb[i]), "ed": [r5(x) for x in ed[i]],
        } for i in pick],
    }, separators=(",", ":")) + "\n")
    print(f"{len(week)} events in the week, pool {len(pick)}, threshold {threshold}, top scores {[round(float(score[i]), 3) for i in order[:8]]}")


if __name__ == "__main__":
    main()
