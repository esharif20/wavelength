import json

import numpy as np

import bench as B


def run(mode, k=None, faults=None, **res):
    base = {"events": 100, "p50_ms": 10.0, "p95_ms": 20.0, "p99_ms": 30.0, "msgs_per_event": 12.0, "recall_vs_exact": 1.0, "degraded_events": 0}
    base.update(res)
    return {"status": "done", "config": {"mode": mode, "k": k, "faults": faults or {}}, "results": base}


def test_no_runs_says_not_measured():
    assert B.recall_by_mode([]) == B.NM
    assert B.hop_table([]) == B.NM
    assert B.worker_kill([]) == B.NM


def test_pending_runs_are_ignored():
    r = run("exact"); r["status"] = "running"
    assert B.recall_by_mode([r]) == B.NM


def test_recall_table_uses_run_numbers_and_skips_faulted_runs():
    runs = [run("sharded", recall_vs_exact=1.0), run("nearest-k", k=2, msgs_per_event=2.0, recall_vs_exact=0.708),
            run("sharded", faults={"matcher-1": {"kind": "unavailable"}})]
    t = B.recall_by_mode(runs)
    assert "nearest-k k=2" in t and "0.7080" in t and t.count("| sharded |") == 1


def test_worker_kill_compares_with_fault_free_run():
    runs = [run("sharded", p99_ms=30.0), run("sharded", faults={"matcher-1": {"kind": "unavailable"}}, p99_ms=80.0, degraded_events=0)]
    t = B.worker_kill(runs)
    assert "matcher-1:unavailable" in t and "30.0" in t and "80.0" in t


def test_hop_table_reads_per_hop_percentiles():
    r = run("exact", per_hop_ms={"embed": {"p50": 5, "p95": 9, "p99": 12}})
    assert "| exact | embed | 5.0 | 9.0 | 12.0 |" in B.hop_table([r])


def test_load_runs_from_dir(tmp_path):
    (tmp_path / "a.json").write_text(json.dumps(run("exact")))
    assert len(B.load_runs(directory=tmp_path)) == 1


def test_eval_ranker_perfect_and_inverted():
    y = np.array([1, 1, 0, 0, 0])
    assert B.eval_ranker(np.array([.9, .8, .1, .2, .3]), y)["ndcg@10"] == 1.0
    assert B.eval_ranker(np.array([.1, .2, .9, .8, .7]), y)["ndcg@10"] < 1.0


def test_routing_curve_on_random_vectors():
    import partitions as P
    rng = np.random.default_rng(0)
    u = lambda n: (lambda x: (x / np.linalg.norm(x, axis=1, keepdims=True)).astype(np.float32))(rng.normal(size=(n, 24)))
    subs, ev = u(300), u(60)
    thr = np.full(300, 0.3)
    ids = [f"s{i:04d}" for i in range(300)]
    p = P.build_partitions(subs, thr, ids, 6)
    res = B.routing_curve(ev, subs, thr, p, [1, 3, 6])
    full = res["nearest_k"][-1]
    assert full["recall"] == 1.0 or full["recall"] is None
    assert 0 <= res["bounded_scanned_fraction"] <= 1
