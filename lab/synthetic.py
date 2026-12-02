"""Synthetic subscription corpus with exact ground truth (method: .tsf/research/pruning-check.md).

  cd lab && uv run python synthetic.py            # writes lab/out/synthetic-subs{,-3000,-10000}.*

Subscriptions are "follow X, especially Y" strings over a Zipf-popular topic list, embedded and then
steered by 0.3 x a topic from a different group (as steered Subscriptions are). The threshold is
calibrated on the snapshot events so the median Event matches TARGET_RATE of subscriptions.
"""
import argparse
import json
from pathlib import Path

import numpy as np

from topics import G

ROOT = Path(__file__).resolve().parent.parent
OUT = Path(__file__).resolve().parent / "out"
TOPICS = [(g, t) for g, v in G.items() for t in v]
TEMPLATES = ["I want to follow {a}, especially {b}", "Keep me posted on {a}, mainly {b}",
             "I'm interested in {a} with a focus on {b}", "Alert me about {a}, particularly {b}",
             "Following {a} -- especially anything on {b}"]
TARGET_RATE = 0.02  # median matches/event as a fraction of subscriptions (the 2% row of the pruning check)
STEER = 0.3


def gen_texts(n: int, rng: np.random.Generator):
    """Returns (texts, primary topic idx, steering topic idx from another group)."""
    T = len(TOPICS)
    w = np.zeros(T)
    w[rng.permutation(T)] = 1 / np.arange(1, T + 1)
    w /= w.sum()
    texts, prim, other = [], [], []
    for _ in range(n):
        a = int(rng.choice(T, p=w))
        same = [j for j in range(T) if TOPICS[j][0] == TOPICS[a][0] and j != a]
        diff = [j for j in range(T) if TOPICS[j][0] != TOPICS[a][0]]
        b = int(rng.choice(same)) if rng.random() < 0.7 else int(rng.choice([j for j in range(T) if j != a]))
        texts.append(TEMPLATES[rng.integers(len(TEMPLATES))].format(a=TOPICS[a][1], b=TOPICS[b][1]))
        prim.append(a)
        other.append(int(rng.choice(diff)))
    return texts, prim, other


def steer_vectors(base: np.ndarray, topic_vecs: np.ndarray, other: list[int]) -> np.ndarray:
    v = base.astype(np.float64) + STEER * topic_vecs[other].astype(np.float64)
    return (v / np.linalg.norm(v, axis=1, keepdims=True)).astype(np.float32)


def calibrate_threshold(events: np.ndarray, subs: np.ndarray, target: float = TARGET_RATE) -> float:
    """Bisection on t so the median per-event match fraction is `target`."""
    sims = events.astype(np.float64) @ subs.astype(np.float64).T
    lo, hi = -1.0, 1.0
    for _ in range(50):
        t = (lo + hi) / 2
        if np.median((sims >= t).mean(axis=1)) > target:
            lo = t
        else:
            hi = t
    return float(hi)


def exact_matches(event: np.ndarray, subs: np.ndarray, thresholds: np.ndarray) -> set[int]:
    return set(np.nonzero(subs @ event >= thresholds)[0].tolist())


def write(subs: np.ndarray, thresholds: np.ndarray, out: Path, stem: str) -> None:
    out.mkdir(parents=True, exist_ok=True)
    subs.astype("<f4").tofile(out / f"{stem}.f32")
    ids = [{"sub_id": f"syn-{i:05d}", "threshold": round(float(t), 6)} for i, t in enumerate(thresholds)]
    (out / f"{stem}.ids.json").write_text(json.dumps(ids))


def main() -> None:
    ap = argparse.ArgumentParser()
    ap.add_argument("--sizes", default="3000,10000")
    ap.add_argument("--default-size", type=int, default=3000, help="size copied to synthetic-subs.*")
    ap.add_argument("--seed", type=int, default=0)
    args = ap.parse_args()
    from embedder_model import DIM, encode
    events = np.fromfile(ROOT / "snapshot" / "vectors.f32", dtype="<f4").reshape(-1, DIM)
    topic_vecs = encode([t for _, t in TOPICS])
    for n in [int(s) for s in args.sizes.split(",")]:
        texts, _, other = gen_texts(n, np.random.default_rng(args.seed))
        subs = steer_vectors(encode(texts), topic_vecs, other)
        t = calibrate_threshold(events, subs)
        thr = np.full(n, t)
        write(subs, thr, OUT, f"synthetic-subs-{n}")
        if n == args.default_size:
            write(subs, thr, OUT, "synthetic-subs")
        rate = float(np.median((events @ subs.T >= t).mean(axis=1)))
        print(f"n={n} threshold={t:.4f} median match rate={rate:.4f} over {len(events)} events")


if __name__ == "__main__":
    main()
