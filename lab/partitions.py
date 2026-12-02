"""Semantic partitions for the Lab's nearest-k and bounded modes. Output matches
index/partitions.json in .tsf/plan.md (the router reads it).

  cd lab && uv run python partitions.py --subs out/synthetic-subs --P 16 --out out/partitions.json
"""
import argparse
import json
from pathlib import Path

import numpy as np


def spherical_kmeans(x: np.ndarray, k: int, iters: int = 40, restarts: int = 5, seed: int = 0):
    """Returns (centroids, labels) of the best restart by total cosine to centroid."""
    rng = np.random.default_rng(seed)
    x = x.astype(np.float64)
    best, best_score = None, -np.inf
    for _ in range(restarts):
        c = x[[rng.integers(len(x))]]
        while len(c) < k:  # k-means++ on angular distance
            d = np.clip(1 - (x @ c.T).max(axis=1), 0, None)
            c = np.vstack([c, x[rng.choice(len(x), p=d / d.sum())]]) if d.sum() > 0 else np.vstack([c, x[rng.integers(len(x))]])
        for _ in range(iters):
            lab = (x @ c.T).argmax(axis=1)
            for j in range(k):
                m = x[lab == j]
                if len(m):
                    s = m.sum(axis=0)
                    c[j] = s / np.linalg.norm(s)
        lab = (x @ c.T).argmax(axis=1)
        score = float((x * c[lab]).sum())
        if score > best_score:
            best, best_score = (c.copy(), lab), score
    return best


def build_partitions(subs: np.ndarray, thresholds: np.ndarray, sub_ids: list[str], P: int, version: int = 1, seed: int = 0) -> dict:
    c, lab = spherical_kmeans(subs, P, seed=seed)
    radii, mins, members = [], [], {}
    for j in range(P):
        idx = np.nonzero(lab == j)[0]
        members[str(j)] = [sub_ids[i] for i in idx]
        if len(idx):
            radii.append(float(np.arccos(np.clip((subs[idx].astype(np.float64) @ c[j]).min(), -1, 1))))
            mins.append(float(thresholds[idx].min()))
        else:
            radii.append(0.0)
            mins.append(1.0)
    return {"version": version, "P": P, "centroids": c.tolist(), "radii_rad": radii,
            "min_threshold": mins, "members": members}


def nearest_k(event: np.ndarray, centroids: np.ndarray, k: int) -> list[int]:
    return np.argsort(-(centroids @ event))[:k].tolist()


def bounded_keep(event: np.ndarray, centroids: np.ndarray, radii: np.ndarray, min_threshold: np.ndarray) -> list[int]:
    """Partitions that cannot be ruled out: upper bound cos(max(0, angle - radius)) >= min threshold.
    Lossless: it never drops a partition containing a match."""
    ang = np.arccos(np.clip(centroids @ event, -1, 1))
    ub = np.cos(np.maximum(0, ang - radii))
    return np.nonzero(ub >= min_threshold - 1e-12)[0].tolist()


def main() -> None:
    ap = argparse.ArgumentParser()
    ap.add_argument("--subs", default="out/synthetic-subs", help="path stem of .f32 and .ids.json")
    ap.add_argument("--P", type=int, default=16)
    ap.add_argument("--version", type=int, default=1)
    ap.add_argument("--out", type=Path, default=Path("out/partitions.json"))
    a = ap.parse_args()
    ids = json.loads(Path(a.subs + ".ids.json").read_text())
    subs = np.fromfile(a.subs + ".f32", dtype="<f4").reshape(len(ids), -1)
    p = build_partitions(subs, np.array([i["threshold"] for i in ids]), [i["sub_id"] for i in ids], a.P, a.version)
    a.out.parent.mkdir(parents=True, exist_ok=True)
    a.out.write_text(json.dumps(p))
    print(f"wrote {a.out}: P={a.P}, sizes={[len(v) for v in p['members'].values()]}")


if __name__ == "__main__":
    main()
