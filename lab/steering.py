"""Steering maths from .tsf/plan.md "Steering maths". Pure numpy; the Go copy in api must agree to 1e-5."""
import numpy as np


def direction(pos: np.ndarray, neg: np.ndarray) -> np.ndarray:
    """d = normalize(mean(E(pos)) - mean(E(neg))), float32."""
    d = pos.astype(np.float64).mean(axis=0) - neg.astype(np.float64).mean(axis=0)
    return (d / np.linalg.norm(d)).astype(np.float32)


def steer(base: np.ndarray, dirs: dict[str, np.ndarray], weights: dict[str, float]):
    """Returns (steered, Z). steered = (base + sum w_i d_i) / Z."""
    s = base.astype(np.float64).copy()
    for cid, w in weights.items():
        s += w * dirs[cid].astype(np.float64)
    z = float(np.linalg.norm(s))
    return (s / z).astype(np.float32), z


def explain(event: np.ndarray, base: np.ndarray, dirs: dict[str, np.ndarray], weights: dict[str, float]):
    """Score of event against the steered vector and its exact decomposition.
    contributions["base"] = e.base/Z, contributions[i] = w_i (e.d_i)/Z; they sum to the score."""
    steered, z = steer(base, dirs, weights)
    e = event.astype(np.float64)
    contrib = {"base": float(e @ base.astype(np.float64)) / z}
    for cid, w in weights.items():
        contrib[cid] = w * float(e @ dirs[cid].astype(np.float64)) / z
    # Score from the float32 steered vector, as a matcher computes it, vs the decomposition.
    score = float(e @ steered.astype(np.float64))
    return score, contrib, z
