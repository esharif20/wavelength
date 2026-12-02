"""Benchmarks and evaluation. Every number comes from a recorded run or a computation here;
a table with no data says "not measured".

  uv run python bench.py runs --api http://localhost:8000 --user dev   # tables+charts from Lab runs
  uv run python bench.py runs --dir out/runs                          # same, from exported runs/*.json
  uv run python bench.py routing                                      # offline nearest-k/bounded recall vs fan-out
  uv run python bench.py label --sub 0 --n 100                        # hand-label items (the author's labels)
  uv run python bench.py rewrite                                      # steering vs LLM query rewriting

Outputs go to lab/out/results/.
"""
import argparse
import json
import random
from collections import defaultdict
from pathlib import Path

import numpy as np

import metrics as M

LAB = Path(__file__).resolve().parent
ROOT = LAB.parent
RESULTS = LAB / "out" / "results"
NM = "not measured"


# ---------- Lab runs (api or runs/*.json) ----------
def load_runs(api: str | None = None, directory: Path | None = None, user: str = "dev") -> list[dict]:
    if directory:
        return [json.loads(p.read_text()) for p in sorted(directory.glob("*.json"))]
    import httpx
    r = httpx.get(f"{api}/lab/runs", headers={"X-Dev-User": user}, timeout=30)
    r.raise_for_status()
    return r.json()


def done(runs: list[dict]) -> list[dict]:
    return [r for r in runs if r.get("status") == "done" and r.get("results")]


def fmt(x, nd=2) -> str:
    return NM if x is None else f"{x:.{nd}f}"


def table(headers: list[str], rows: list[list]) -> str:
    out = ["| " + " | ".join(headers) + " |", "|" + "---|" * len(headers)]
    out += ["| " + " | ".join(str(c) for c in r) + " |" for r in rows]
    return "\n".join(out)


def mode_label(cfg: dict) -> str:
    return cfg["mode"] + (f" k={cfg['k']}" if cfg.get("k") else "")


def recall_by_mode(runs: list[dict]) -> str:
    """Recall vs exact and message count (fan-out) per mode; faults-free runs only."""
    rows = []
    for r in done(runs):
        c, res = r["config"], r["results"]
        if any(f.get("kind", "none") != "none" for f in (c.get("faults") or {}).values()):
            continue
        rows.append([mode_label(c), res.get("events"), fmt(res.get("msgs_per_event")), fmt(res.get("recall_vs_exact"), 4),
                     fmt(res.get("p50_ms"), 1), fmt(res.get("p95_ms"), 1), fmt(res.get("p99_ms"), 1)])
    if not rows:
        return NM
    return table(["mode", "events", "msgs/event", "recall vs exact", "p50 ms", "p95 ms", "p99 ms"], rows)


def hop_table(runs: list[dict]) -> str:
    rows = []
    for r in done(runs):
        hops = r["results"].get("per_hop_ms") or {}
        for hop, v in hops.items():
            rows.append([mode_label(r["config"]), hop] + [fmt(v.get(q), 1) if isinstance(v, dict) else NM for q in ("p50", "p95", "p99")])
    return table(["mode", "hop", "p50 ms", "p95 ms", "p99 ms"], rows) if rows else NM


def worker_kill(runs: list[dict]) -> str:
    """Runs with an unavailable matcher vs the fault-free run of the same mode."""
    base = {mode_label(r["config"]): r for r in done(runs) if not (r["config"].get("faults") or {})
            or all(f.get("kind", "none") == "none" for f in r["config"]["faults"].values())}
    rows = []
    for r in done(runs):
        faults = {w: f for w, f in (r["config"].get("faults") or {}).items() if f.get("kind", "none") != "none"}
        if not faults:
            continue
        res = r["results"]
        b = base.get(mode_label(r["config"]), {}).get("results", {})
        rows.append([mode_label(r["config"]), ", ".join(f"{w}:{f['kind']}" for w, f in faults.items()),
                     fmt(b.get("recall_vs_exact"), 4), fmt(res.get("recall_vs_exact"), 4),
                     res.get("degraded_events", NM), fmt(b.get("p99_ms"), 1), fmt(res.get("p99_ms"), 1)])
    return table(["mode", "fault", "recall (no fault)", "recall (fault)", "degraded events", "p99 ms (no fault)", "p99 ms (fault)"], rows) if rows else NM


def chart_runs(runs: list[dict], out: Path) -> list[str]:
    import matplotlib
    matplotlib.use("Agg")
    import matplotlib.pyplot as plt
    d = [r for r in done(runs) if r["results"].get("recall_vs_exact") is not None]
    if not d:
        return []
    labels = [mode_label(r["config"]) for r in d]
    fig, ax = plt.subplots(figsize=(6, 3.5))
    ax.scatter([r["results"]["msgs_per_event"] for r in d], [r["results"]["recall_vs_exact"] for r in d], color="#E8431F")
    for x, y, l in zip([r["results"]["msgs_per_event"] for r in d], [r["results"]["recall_vs_exact"] for r in d], labels):
        ax.annotate(l, (x, y), fontsize=7, xytext=(3, 3), textcoords="offset points")
    ax.set_xlabel("messages per event (fan-out)"); ax.set_ylabel("recall vs exact"); ax.set_ylim(0, 1.05)
    fig.tight_layout(); p = out / "recall_vs_fanout.png"; fig.savefig(p, dpi=150); plt.close(fig)
    return [p.name]


def cmd_runs(a) -> None:
    runs = load_runs(a.api, a.dir, a.user)
    RESULTS.mkdir(parents=True, exist_ok=True)
    md = f"## Recall and latency by mode\n\n{recall_by_mode(runs)}\n\n## Per-hop latency\n\n{hop_table(runs)}\n\n## Worker kill\n\n{worker_kill(runs)}\n"
    (RESULTS / "runs.md").write_text(md)
    print(md, "charts:", chart_runs(runs, RESULTS))


# ---------- offline routing: recall vs fan-out ----------
def routing_curve(events: np.ndarray, subs: np.ndarray, thr: np.ndarray, p: dict, ks: list[int]) -> dict:
    """nearest-k recall and partitions queried, and the lossless bounded fraction scanned."""
    import partitions as P
    c, r, m = np.array(p["centroids"]), np.array(p["radii_rad"]), np.array(p["min_threshold"])
    sub_ids = [s for j in range(p["P"]) for s in p["members"][str(j)]]
    pos = {s: i for i, s in enumerate(sorted(sub_ids))}
    part_subs = [{pos[s] for s in p["members"][str(j)]} for j in range(p["P"])]
    exacts = [set(np.nonzero(subs @ e >= thr)[0].tolist()) for e in events]
    keep = [i for i, ex in enumerate(exacts) if ex]  # events with at least one match
    out = {"nearest_k": [], "bounded_scanned_fraction": float(np.mean(
        [len(P.bounded_keep(e, c, r, m)) / p["P"] for e in events])), "events": len(events), "with_matches": len(keep)}
    for k in ks:
        preds = [set().union(*[part_subs[j] for j in P.nearest_k(e, c, k)]) for e in events]
        out["nearest_k"].append({"k": k, "partitions_fraction": k / p["P"],
                                 "recall": M.mean_recall([preds[i] for i in keep], [exacts[i] for i in keep]) if keep else None,
                                 "events_missing_a_match": M.frac_events_missing([preds[i] for i in keep], [exacts[i] for i in keep]) if keep else None})
    return out


def cmd_routing(a) -> None:
    import partitions as P
    dim = 384
    events = np.fromfile(ROOT / "snapshot" / "vectors.f32", dtype="<f4").reshape(-1, dim)
    stem = LAB / "out" / a.subs
    ids = json.loads(Path(f"{stem}.ids.json").read_text())
    subs = np.fromfile(f"{stem}.f32", dtype="<f4").reshape(len(ids), dim)
    thr = np.array([i["threshold"] for i in ids])
    sid = [i["sub_id"] for i in ids]
    # routing_curve indexes subs by sorted sub_id; synthetic ids sort in row order.
    assert sid == sorted(sid)
    p = P.build_partitions(subs, thr, sid, a.P)
    res = routing_curve(events, subs, thr, p, [1, 2, 4, 8, a.P])
    RESULTS.mkdir(parents=True, exist_ok=True)
    rows = [[x["k"], f"{x['partitions_fraction']:.3f}", fmt(x["recall"], 4), fmt(x["events_missing_a_match"], 4)] for x in res["nearest_k"]]
    md = (f"## Nearest-k routing, {len(ids)} subscriptions, P={a.P}, {res['events']} events ({res['with_matches']} with a match)\n\n"
          + table(["k", "fraction of partitions queried", "recall vs exact", "events missing a match"], rows)
          + f"\n\nBounded (lossless) scanned fraction of partitions: {res['bounded_scanned_fraction']:.4f}\n")
    (RESULTS / f"routing-{len(ids)}.md").write_text(md)
    print(md)


# ---------- steering vs query rewriting on hand labels ----------
def load_labels(path: Path) -> list[dict]:
    return [json.loads(l) for l in path.read_text().splitlines() if l.strip()]


def eval_ranker(scores: np.ndarray, labels: np.ndarray, k: int = 10) -> dict:
    """labels: 1 relevant, 0 not. Items are the labelled set; rank by score."""
    order = np.argsort(-scores)
    rel = {int(i): int(labels[i]) for i in range(len(labels)) if labels[i]}
    top = order[:k]
    return {"ndcg@10": M.ndcg([int(i) for i in order], rel, k),
            "precision@10": float(labels[top].sum() / len(top)),
            "recall@10": float(labels[top].sum() / labels.sum()) if labels.sum() else None}


def ollama_rewrite(text: str, weights: dict, names: dict, model: str = "qwen3.5:4b", url: str = "http://localhost:11434") -> str:
    import httpx
    asks = "; ".join(f"{'more' if w > 0 else 'less'} {names[c]} (strength {abs(w):.1f} of 1)" for c, w in weights.items())
    prompt = (f"Rewrite this search query so that results lean as follows: {asks}.\nQuery: {text}\n"
              "Reply with only the rewritten query, one line.")
    r = httpx.post(f"{url}/api/generate", json={"model": model, "prompt": prompt, "stream": False, "think": False}, timeout=120)
    r.raise_for_status()
    return r.json()["response"].strip().splitlines()[-1]


def cmd_label(a) -> None:
    subs = json.loads((LAB / "labels" / "subscriptions.json").read_text())
    s = subs[a.sub]
    events = [json.loads(l) for l in (ROOT / "snapshot" / "events.jsonl").read_text().splitlines()]
    vecs = np.fromfile(ROOT / "snapshot" / "vectors.f32", dtype="<f4").reshape(len(events), -1)
    from embedder_model import encode
    sc = vecs @ encode([s["text"]])[0]
    # Half from the top by the base query, half random, so the set has both easy and hard items.
    rng = random.Random(a.sub)
    idx = list(np.argsort(-sc)[: a.n // 2]) + rng.sample(range(len(events)), a.n // 2)
    out = LAB / "labels" / f"{s['id']}.jsonl"
    done_ids = {json.loads(l)["event_id"] for l in out.read_text().splitlines()} if out.exists() else set()
    print(f"Subscription: {s['text']}\nLabel each item: y = relevant to this subscription, n = not, q = quit\n")
    with open(out, "a") as f:
        for i in idx:
            e = events[int(i)]
            if e["event_id"] in done_ids:
                continue
            ans = input(f"[{e['source']}] {e['title']}\n  {e['text'][:200]}\n  relevant? ").strip().lower()
            if ans == "q":
                break
            f.write(json.dumps({"event_id": e["event_id"], "relevant": int(ans == "y"), "labeller": "author"}) + "\n")
            f.flush()


def cmd_rewrite(a) -> None:
    import concepts as C
    from embedder_model import encode
    subs_path = LAB / "labels" / "subscriptions.json"
    if not subs_path.exists():
        print(NM, "(no lab/labels/subscriptions.json)")
        return
    subs = json.loads(subs_path.read_text())
    events = [json.loads(l) for l in (ROOT / "snapshot" / "events.jsonl").read_text().splitlines()]
    row = {e["event_id"]: i for i, e in enumerate(events)}
    vecs = np.fromfile(ROOT / "snapshot" / "vectors.f32", dtype="<f4").reshape(len(events), -1)
    dirs = {c["id"]: C.read_direction(c["id"]) for c in C.load_curated()}
    names = {c["id"]: c["name"] for c in C.load_curated()}
    from steering import steer
    rows = []
    for s in subs:
        lp = LAB / "labels" / f"{s['id']}.jsonl"
        labs = load_labels(lp) if lp.exists() else []
        if len(labs) < a.min_labels:
            rows.append([s["id"], len(labs), NM, NM, NM, NM]); continue
        ix = np.array([row[l["event_id"]] for l in labs]); y = np.array([l["relevant"] for l in labs])
        base = encode([s["text"]])[0]
        steered, _ = steer(base, dirs, s["weights"])
        rw = ollama_rewrite(s["text"], s["weights"], names)
        res = {"base": eval_ranker(vecs[ix] @ base, y), "steering": eval_ranker(vecs[ix] @ steered, y),
               "rewrite": eval_ranker(vecs[ix] @ encode([rw])[0], y)}
        rows.append([s["id"], len(labs)] + [f"{res[m]['ndcg@10']:.3f} / {res[m]['precision@10']:.2f}" for m in ("base", "steering", "rewrite")] + [rw])
    md = ("## Steering vs LLM query rewriting (labels by the author; nDCG@10 / precision@10)\n\n"
          + table(["subscription", "labelled items", "base query", "embedding steering", "qwen3.5:4b rewrite", "rewritten query"], [r + [""] * (6 - len(r)) if len(r) < 6 else r for r in rows]) + "\n")
    RESULTS.mkdir(parents=True, exist_ok=True)
    (RESULTS / "steering_vs_rewrite.md").write_text(md)
    print(md)


def main() -> None:
    ap = argparse.ArgumentParser()
    sp = ap.add_subparsers(dest="cmd", required=True)
    r = sp.add_parser("runs"); r.add_argument("--api"); r.add_argument("--dir", type=Path); r.add_argument("--user", default="dev"); r.set_defaults(f=cmd_runs)
    g = sp.add_parser("routing"); g.add_argument("--subs", default="synthetic-subs-3000"); g.add_argument("--P", type=int, default=16); g.set_defaults(f=cmd_routing)
    l = sp.add_parser("label"); l.add_argument("--sub", type=int, required=True); l.add_argument("--n", type=int, default=100); l.set_defaults(f=cmd_label)
    w = sp.add_parser("rewrite"); w.add_argument("--min-labels", type=int, default=50); w.set_defaults(f=cmd_rewrite)
    a = ap.parse_args()
    if a.cmd == "runs" and not (a.api or a.dir):
        ap.error("runs needs --api or --dir")
    a.f(a)


if __name__ == "__main__":
    main()
