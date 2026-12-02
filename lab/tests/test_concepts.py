import json
from pathlib import Path

import numpy as np
import pytest

from steering import explain, steer

ROOT = Path(__file__).resolve().parents[2]
CURATED = json.loads((ROOT / "concepts" / "curated.json").read_text())
GOLDEN = json.loads((ROOT / "concepts" / "golden.json").read_text())


def vec(cid):
    return np.fromfile(ROOT / "concepts" / "vectors" / f"{cid}.embed.f32", dtype="<f4")


def test_curated_shape():
    assert len(CURATED) == 8
    assert len({c["id"] for c in CURATED}) == 8
    for c in CURATED:
        assert len(c["positives"]) >= 12 and len(c["negatives"]) >= 12, c["id"]
        assert 0 < c["max_weight"] <= 1
        assert c["name"] and c["description"]


def test_vectors_are_unit_384_float32():
    for c in CURATED:
        d = vec(c["id"])
        assert d.shape == (384,)
        assert abs(np.linalg.norm(d) - 1) < 1e-5


def test_golden_matches_recomputation():
    dirs = {cid: vec(cid) for cid in GOLDEN["weights"]}
    base = np.array(GOLDEN["base"], dtype=np.float32)
    event = np.array(GOLDEN["event"], dtype=np.float32)
    steered, z = steer(base, dirs, GOLDEN["weights"])
    assert np.allclose(steered, GOLDEN["steered"], atol=1e-5)
    assert abs(z - GOLDEN["z"]) < 1e-5
    assert abs(np.linalg.norm(steered) - 1) < 1e-5
    score, contrib, _ = explain(event, base, dirs, GOLDEN["weights"])
    assert abs(score - GOLDEN["score"]) < 1e-5
    for k, v in GOLDEN["contributions"].items():
        assert abs(contrib[k] - v) < 1e-5


def test_contributions_add_to_score():
    assert abs(sum(GOLDEN["contributions"].values()) - GOLDEN["score"]) < 1e-5


@pytest.mark.slow
def test_directions_point_the_right_way():
    """A held-out positive should score higher than a held-out negative along the direction."""
    from embedder_model import encode
    held = {
        "practical": ("A hands-on guide to deploying a model with working code and configs",
                      "A theoretical bound on the generalisation error of kernel machines"),
        "security": ("A critical vulnerability lets attackers execute code through a model loader",
                     "A new plotting library with improved documentation"),
    }
    for cid, (pos, neg) in held.items():
        d = vec(cid)
        p, n = encode([pos, neg])
        assert p @ d > n @ d, cid
