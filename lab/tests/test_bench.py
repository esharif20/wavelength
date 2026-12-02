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


def test_pool_dedupes_shuffles_and_records_found_by():
    r = {"a": np.array([.9, .8, .1, .2]), "b": np.array([.1, .2, .9, .8])}
    items, found = B.pool_items(r, 2, seed=0, rand_n=0)
    assert sorted(items) == [0, 1, 2, 3] and found[0] == ["a"] and found[3] == ["b"]
    shared = B.pool_items({"a": np.array([.9, .1]), "b": np.array([.8, .2])}, 1, seed=0, rand_n=0)[1]
    assert shared[0] == ["a", "b"]


def test_pool_adds_mid_rank_and_random_items():
    rng = np.random.default_rng(0)
    scores = rng.random(1000)
    items, found = B.pool_items({"s": scores}, 30, seed=1, mid_from="s")
    order = list(np.argsort(-scores))
    mids = [i for i, f in found.items() if "mid-rank" in f]
    assert len(mids) == 20 and all(100 <= order.index(i) < 300 for i in mids)
    assert sum("random" in f for f in found.values()) == 20
    assert len(items) == len(set(items)) and 30 < len(items) <= 70
    assert B.pool_items({"s": scores}, 30, seed=1, mid_from="s")[1] == found


def test_judge_prompt_is_blind_and_scores_parse():
    p = B.judge_prompt("my interest", {"title": "T", "text": "x" * 5000})
    assert "specifically" in p and "same general area" in p
    assert "my interest" in p and "T" in p and len(p) < 1500
    for name in ("unsteered", "steered", "rewrite", "found_by"):
        assert name not in p
    assert B.parse_score("2") == 2 and B.parse_score("Score: 1.") == 1 and B.parse_score("none") is None


def test_judge_items_saves_metadata_resumes_and_uses_temperature_zero(tmp_path):
    events = [{"event_id": f"e{i}", "title": f"t{i}", "text": "x"} for i in range(3)]
    calls = []

    def gen(prompt, temperature=0.7):
        calls.append(temperature)
        return "2" if "t0" in prompt else "banana" if "t2" in prompt else "0"
    out = tmp_path / "s.jsonl"
    got = B.judge_items({"text": "q"}, events, [0, 1, 2], {0: ["a"], 1: ["a", "b"], 2: ["b"]}, out, generate=gen)
    assert got == {"e0": 2, "e1": 0} and set(calls) == {0.0}
    row = json.loads(out.read_text().splitlines()[0])
    assert row["model"] == B.JUDGE_MODEL and row["prompt_hash"] == B.PROMPT_HASH and row["judge"] == "llm"
    n = len(calls)
    B.judge_items({"text": "q"}, events, [0, 1], {0: ["a"], 1: ["a"]}, out, generate=gen)
    assert len(calls) == n  # already judged: no new calls


def test_eval_graded_counts_unjudged_as_not_relevant():
    scores = np.array([.9, .8, .1, .2])
    res = B.eval_graded(scores, {0: 2, 1: 1}, k=2)
    assert res["ndcg@10"] == 1.0 and res["precision@10"] == 1.0
    assert B.eval_graded(scores, {}, k=2)["precision@10"] == 0.0


def test_agreement():
    j, a = {"x": 2, "y": 0, "z": 1}, {"x": 2, "y": 1, "z": 1, "w": 0}
    r = B.agreement(j, a)
    assert r["n"] == 3 and abs(r["exact"] - 2 / 3) < 1e-9 and abs(r["binary"] - 2 / 3) < 1e-9
    assert B.agreement(j, {}) is None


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
