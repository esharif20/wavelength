"""Precision, recall and nDCG against exact sets."""
import math


def precision_recall(pred: set, exact: set) -> tuple[float, float]:
    """Empty prediction has precision 1.0 (nothing wrong returned); empty exact set has recall 1.0."""
    hit = len(pred & exact)
    return (hit / len(pred) if pred else 1.0), (hit / len(exact) if exact else 1.0)


def ndcg(ranked: list, relevance: dict, k: int | None = None) -> float:
    """nDCG@k with graded relevance (items missing from `relevance` count 0). 1.0 if nothing is relevant."""
    k = k or len(ranked)
    gain = lambda r, i: (2 ** r - 1) / math.log2(i + 2)
    dcg = sum(gain(relevance.get(x, 0), i) for i, x in enumerate(ranked[:k]))
    ideal = sorted(relevance.values(), reverse=True)[:k]
    idcg = sum(gain(r, i) for i, r in enumerate(ideal))
    return dcg / idcg if idcg > 0 else 1.0


def mean_recall(preds: list[set], exacts: list[set]) -> float:
    return sum(precision_recall(p, e)[1] for p, e in zip(preds, exacts)) / len(exacts)


def frac_events_missing(preds: list[set], exacts: list[set]) -> float:
    """Share of events whose prediction misses at least one exact match."""
    return sum(1 for p, e in zip(preds, exacts) if e - p) / len(exacts)
