import math

import metrics as M


def test_precision_recall():
    assert M.precision_recall({1, 2, 3}, {2, 3, 4, 5}) == (2 / 3, 0.5)
    assert M.precision_recall(set(), {1}) == (1.0, 0.0)
    assert M.precision_recall({1}, set()) == (0.0, 1.0)
    assert M.precision_recall(set(), set()) == (1.0, 1.0)


def test_ndcg_perfect_and_worse():
    rel = {"a": 3, "b": 1}
    assert M.ndcg(["a", "b"], rel) == 1.0
    worse = M.ndcg(["b", "a"], rel)
    assert worse < 1.0
    expect = ((2**1 - 1) / 1 + (2**3 - 1) / math.log2(3)) / ((2**3 - 1) / 1 + (2**1 - 1) / math.log2(3))
    assert abs(worse - expect) < 1e-12


def test_ndcg_k_and_no_relevant():
    assert M.ndcg(["x", "a"], {"a": 1}, k=1) == 0.0
    assert M.ndcg(["x"], {}) == 1.0


def test_aggregates():
    preds, exacts = [{1}, {1, 2}], [{1, 2}, {1, 2}]
    assert M.mean_recall(preds, exacts) == 0.75
    assert M.frac_events_missing(preds, exacts) == 0.5
