"""Writes concepts/vectors/{id}.embed.f32 and concepts/golden.json from concepts/curated.json.
Run: cd lab && uv run python concepts.py"""
import json
from pathlib import Path

import numpy as np

from embedder_model import DIM, MODEL_ID, encode
from steering import direction, explain, steer

ROOT = Path(__file__).resolve().parent.parent
CURATED = ROOT / "concepts" / "curated.json"
VECTORS = ROOT / "concepts" / "vectors"
GOLDEN = ROOT / "concepts" / "golden.json"

GOLDEN_BASE_TEXT = "I want practical posts about serving language models efficiently on a budget"
GOLDEN_EVENT_TEXT = "How we cut LLM inference costs by quantizing and batching requests on a single GPU"
GOLDEN_WEIGHTS = {"practical": 0.5, "systems": 0.3, "security": -0.2, "efficiency": 0.4}


def load_curated() -> list[dict]:
    return json.loads(CURATED.read_text())


def build_directions(curated: list[dict]) -> dict[str, np.ndarray]:
    dirs = {}
    for c in curated:
        pos, neg = encode(c["positives"]), encode(c["negatives"])
        dirs[c["id"]] = direction(pos, neg)
    return dirs


def read_direction(cid: str) -> np.ndarray:
    return np.fromfile(VECTORS / f"{cid}.embed.f32", dtype="<f4")


def main() -> None:
    curated = load_curated()
    VECTORS.mkdir(parents=True, exist_ok=True)
    dirs = build_directions(curated)
    for cid, d in dirs.items():
        d.astype("<f4").tofile(VECTORS / f"{cid}.embed.f32")
    # Golden uses the vectors as stored on disk (what the api will read).
    dirs = {cid: read_direction(cid) for cid in dirs}
    base, event = encode([GOLDEN_BASE_TEXT, GOLDEN_EVENT_TEXT])
    steered, z = steer(base, dirs, GOLDEN_WEIGHTS)
    score, contrib, _ = explain(event, base, dirs, GOLDEN_WEIGHTS)
    golden = {
        "embed_model": MODEL_ID, "dim": DIM,
        "base_text": GOLDEN_BASE_TEXT, "event_text": GOLDEN_EVENT_TEXT,
        "weights": GOLDEN_WEIGHTS,
        "base": base.tolist(), "event": event.tolist(),
        "z": z, "steered": steered.tolist(),
        "score": score, "contributions": contrib,
    }
    GOLDEN.write_text(json.dumps(golden) + "\n")
    print(f"wrote {len(dirs)} directions and golden score={score:.5f} contributions={ {k: round(v, 4) for k, v in contrib.items()} }")


if __name__ == "__main__":
    main()
