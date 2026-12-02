import json

import numpy as np

import partitions as P
import synthetic as S


def unit(n, d=16, seed=0):
    x = np.random.default_rng(seed).normal(size=(n, d)).astype(np.float32)
    return x / np.linalg.norm(x, axis=1, keepdims=True)


def test_gen_texts_is_deterministic_and_steers_across_groups():
    a = S.gen_texts(50, np.random.default_rng(1))
    b = S.gen_texts(50, np.random.default_rng(1))
    assert a == b
    for p, o in zip(a[1], a[2]):
        assert S.TOPICS[p][0] != S.TOPICS[o][0]


def test_steer_vectors_unit():
    v = S.steer_vectors(unit(5), unit(8), [0, 1, 2, 3, 4])
    assert np.allclose(np.linalg.norm(v, axis=1), 1, atol=1e-5)


def test_calibration_hits_target_median():
    ev, subs = unit(200, seed=1), unit(500, seed=2)
    t = S.calibrate_threshold(ev, subs, 0.05)
    med = np.median((ev @ subs.T >= t).mean(axis=1))
    assert abs(med - 0.05) < 0.01


def test_write_format(tmp_path):
    subs = unit(4)
    S.write(subs, np.full(4, 0.7), tmp_path, "s")
    ids = json.loads((tmp_path / "s.ids.json").read_text())
    assert ids[0] == {"sub_id": "syn-00000", "threshold": 0.7} and len(ids) == 4
    assert np.array_equal(np.fromfile(tmp_path / "s.f32", dtype="<f4").reshape(4, -1), subs)


def test_partitions_format_and_cover_every_sub():
    subs = unit(300)
    thr = np.full(300, 0.5)
    ids = [f"s{i}" for i in range(300)]
    p = P.build_partitions(subs, thr, ids, 6)
    assert p["P"] == 6 and len(p["centroids"]) == 6 and len(p["radii_rad"]) == 6 and len(p["min_threshold"]) == 6
    assert sorted(s for m in p["members"].values() for s in m) == sorted(ids)


def test_bounded_is_lossless():
    subs = unit(400, seed=3)
    thr = np.full(400, 0.3)
    ids = [f"s{i}" for i in range(400)]
    p = P.build_partitions(subs, thr, ids, 8)
    c, r, m = np.array(p["centroids"]), np.array(p["radii_rad"]), np.array(p["min_threshold"])
    pos = {s: i for i, s in enumerate(ids)}
    for e in unit(50, seed=4):
        keep = P.bounded_keep(e, c, r, m)
        scanned = {pos[s] for j in keep for s in p["members"][str(j)]}
        assert S.exact_matches(e, subs, thr) <= scanned


def test_nearest_k_is_lossy_but_bounded_by_k():
    c = unit(8, seed=5)
    assert len(P.nearest_k(unit(1, seed=6)[0], c, 3)) == 3
