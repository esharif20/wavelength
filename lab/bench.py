"""Benchmarks and evaluation. Every number comes from a recorded run or a computation here;
a table with no data says "not measured".

  uv run python bench.py runs --api http://localhost:8000 --user dev   # tables+charts from Lab runs
  uv run python bench.py runs --dir out/runs                          # same, from exported runs/*.json
  uv run python bench.py routing                                      # offline nearest-k/bounded recall vs fan-out
  uv run python bench.py rewrite                                      # steering vs LLM rewriting, LLM-judged
  uv run python bench.py spotcheck                                    # author grades 30 judged items

Outputs go to lab/out/results/.
"""
import argparse
import hashlib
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


# ---------- steering vs query rewriting, judged by an LLM ----------
# Labels come from qwen3.5:4b, the same model that writes the rewrites, so the rewrite arm may be
# favoured (it can like its own phrasing). The author spot-check below measures agreement with a human.
JUDGE_MODEL = "qwen3.5:4b-q4_K_M"  # the installed tag of qwen3.5:4b; recorded in every judgment
JUDGE_TEMPLATE = """You judge whether a news item matches one specific interest.
Interest: {sub}
Item title: {title}
Item text: {text}

Score the item strictly:
2 = specifically about this interest (its main subject is the interest itself)
1 = in the same general area but not about this interest
0 = something else
Most items are not specifically about the interest. Reply with one digit: 0, 1 or 2."""
PROMPT_HASH = hashlib.sha256(JUDGE_TEMPLATE.encode()).hexdigest()[:12]
JUDGE_DIR = LAB / "labels" / "llm-judge"
SPOT_FILE = LAB / "labels" / "author-spotcheck.jsonl"
SPOT_N = 30
POOL_TOP = 30
LLM_NOTE = f"LLM-judged (strict rubric) ({JUDGE_MODEL}, prompt {PROMPT_HASH}); the rewriter is the same model, so the rewrite arm may be favoured"


def pool_items(rankings: dict[str, np.ndarray], top: int, seed: int, mid_from: str | None = None,
               mid_range: tuple[int, int] = (100, 300), mid_n: int = 20, rand_n: int = 20) -> tuple[list[int], dict[int, list[str]]]:
    """Top `top` items from each system, plus `mid_n` from ranks mid_range of system `mid_from`, plus `rand_n`
    random items, deduplicated and shuffled. The mid-rank and random items give the judge clear non-matches.
    found_by is kept for the record only; the judge never sees it."""
    rng = random.Random(seed)
    found: dict[int, list[str]] = {}
    for name, scores in rankings.items():
        for i in np.argsort(-scores)[:top]:
            found.setdefault(int(i), []).append(name)
    if mid_from:
        order = np.argsort(-rankings[mid_from])
        for i in rng.sample([int(x) for x in order[mid_range[0]:mid_range[1]]], mid_n):
            found.setdefault(i, []).append("mid-rank")
    n = len(next(iter(rankings.values())))
    for i in rng.sample(range(n), rand_n):
        found.setdefault(i, []).append("random")
    items = sorted(found)
    rng.shuffle(items)
    return items, found


def judge_prompt(sub_text: str, event: dict) -> str:
    return JUDGE_TEMPLATE.format(sub=sub_text, title=event["title"], text=event["text"][:600])


def parse_score(reply: str) -> int | None:
    import re
    m = re.search(r"[012]", reply)
    return int(m.group()) if m else None


def ollama_generate(prompt: str, model: str = JUDGE_MODEL, url: str = "http://localhost:11434", temperature: float = 0.7) -> str:
    import httpx
    r = httpx.post(f"{url}/api/generate", json={"model": model, "prompt": prompt, "stream": False, "think": False,
                                                 "options": {"temperature": temperature, "seed": 0}}, timeout=180)
    r.raise_for_status()
    return r.json()["response"].strip()


def ollama_rewrite(text: str, weights: dict, names: dict, generate=ollama_generate) -> str:
    asks = "; ".join(f"{'more' if w > 0 else 'less'} {names[c]} (strength {abs(w):.1f} of 1)" for c, w in weights.items())
    prompt = (f"Rewrite this search query so that results lean as follows: {asks}.\nQuery: {text}\n"
              "Reply with only the rewritten query, one line.")
    return generate(prompt).splitlines()[-1]


def judge_items(sub: dict, events: list[dict], items: list[int], found: dict[int, list[str]], out: Path, generate=ollama_generate) -> dict[str, int]:
    """Judges each pooled item once (resumes from `out`), temperature 0, blind to which system found it."""
    done_rows = {}
    if out.exists():
        for l in out.read_text().splitlines():
            r = json.loads(l)
            if r["model"] == JUDGE_MODEL and r["prompt_hash"] == PROMPT_HASH:
                done_rows[r["event_id"]] = r["score"]
    out.parent.mkdir(parents=True, exist_ok=True)
    with open(out, "a") as f:
        for i in items:
            e = events[i]
            if e["event_id"] in done_rows:
                continue
            score = parse_score(generate(judge_prompt(sub["text"], e), temperature=0.0))
            if score is None:
                continue  # unparseable reply: left unjudged, counted as not relevant
            f.write(json.dumps({"event_id": e["event_id"], "score": score, "judge": "llm", "model": JUDGE_MODEL,
                                "prompt_hash": PROMPT_HASH, "found_by": found[i]}) + "\n")
            done_rows[e["event_id"]] = score
    return done_rows


def eval_graded(scores: np.ndarray, judged: dict[int, int], k: int = 10) -> dict:
    """Pooled evaluation over the full ranking: unjudged items count as 0. judged maps row -> 0/1/2."""
    order = [int(i) for i in np.argsort(-scores)]
    rel = {i: s for i, s in judged.items() if s > 0}
    top = order[:k]
    return {"ndcg@10": M.ndcg(order, rel, k), "precision@10": sum(1 for i in top if judged.get(i, 0) > 0) / k}


def agreement(judge: dict[str, int], author: dict[str, int]) -> dict | None:
    ids = sorted(set(judge) & set(author))
    if not ids:
        return None
    exact = sum(judge[i] == author[i] for i in ids) / len(ids)
    binary = sum((judge[i] > 0) == (author[i] > 0) for i in ids) / len(ids)
    return {"n": len(ids), "exact": exact, "binary": binary}


def load_author_spot() -> dict[str, int]:
    return {r["event_id"]: r["score"] for r in map(json.loads, SPOT_FILE.read_text().splitlines())} if SPOT_FILE.exists() else {}


def cmd_spotcheck(a) -> None:
    """Shows SPOT_N random LLM-judged items without the judge's score; the author grades 0/1/2."""
    subs = {s["id"]: s for s in json.loads((LAB / "labels" / "subscriptions.json").read_text())}
    events = {e["event_id"]: e for e in map(json.loads, (ROOT / "snapshot" / "events.jsonl").read_text().splitlines())}
    rows = [dict(json.loads(l), sub=p.stem) for p in sorted(JUDGE_DIR.glob("*.jsonl")) for l in p.read_text().splitlines()]
    if not rows:
        print("no judged items yet: run `bench.py rewrite` first"); return
    graded = load_author_spot()
    pick = random.Random(0).sample(rows, min(SPOT_N, len(rows)))
    SPOT_FILE.parent.mkdir(parents=True, exist_ok=True)
    with open(SPOT_FILE, "a") as f:
        for r in pick:
            key = r["event_id"]
            if key in graded:
                continue
            e = events[key]
            ans = input(f"\nInterest: {subs[r['sub']]['text']}\n[{e['source']}] {e['title']}\n  {e['text'][:300]}\n  grade 0/1/2 (q quits): ").strip()
            if ans == "q":
                break
            if ans in ("0", "1", "2"):
                f.write(json.dumps({"event_id": key, "sub": r["sub"], "score": int(ans), "judge": "author"}) + "\n"); f.flush()
    judge = {r["event_id"]: r["score"] for r in rows}
    print("agreement:", agreement(judge, load_author_spot()))


def cmd_rewrite(a) -> None:
    import concepts as C
    from embedder_model import encode
    from steering import steer
    subs = json.loads((LAB / "labels" / "subscriptions.json").read_text())
    events = [json.loads(l) for l in (ROOT / "snapshot" / "events.jsonl").read_text().splitlines()]
    vecs = np.fromfile(ROOT / "snapshot" / "vectors.f32", dtype="<f4").reshape(len(events), -1)
    pos = {e["event_id"]: i for i, e in enumerate(events)}
    cur = C.load_curated()
    dirs = {c["id"]: C.read_direction(c["id"]) for c in cur}
    names = {c["id"]: c["name"] for c in cur}
    rows, judge_all = [], {}
    for s in subs:
        base = encode([s["text"]])[0]
        steered, _ = steer(base, dirs, s["weights"])
        rw = ollama_rewrite(s["text"], s["weights"], names)
        rank = {"unsteered": vecs @ base, "steered (exact)": vecs @ steered, "LLM rewrite": vecs @ encode([rw])[0]}
        items, found = pool_items(rank, POOL_TOP, seed=0, mid_from="steered (exact)")
        got = judge_items(s, events, items, found, JUDGE_DIR / f"{s['id']}.jsonl")
        judge_all.update(got)
        judged = {pos[k]: v for k, v in got.items()}
        res = {n: eval_graded(sc, judged) for n, sc in rank.items()}
        rows.append([s["id"], len(items)] + [f"{res[n]['ndcg@10']:.3f} / {res[n]['precision@10']:.2f}" for n in rank] + [rw])
    dist = {k: sum(1 for v in judge_all.values() if v == k) for k in (0, 1, 2)}
    share2 = dist[2] / max(1, sum(dist.values()))
    dist_line = (f"Judge score counts: 0={dist[0]}, 1={dist[1]}, 2={dist[2]} ({share2:.0%} scored 2)."
                 + (" More than 80% scored 2, so the judge does not separate the systems and these figures are not a finding." if share2 > 0.8 else ""))
    spot = agreement(judge_all, load_author_spot())
    spot_line = (f"Author spot-check: {spot['n']} items, exact agreement {spot['exact']:.2f}, relevant-vs-not agreement {spot['binary']:.2f}"
                 if spot and spot["n"] >= SPOT_N else f"Author spot-check: pending ({spot['n'] if spot else 0} of {SPOT_N} graded; run `bench.py spotcheck`)")
    md = (f"## Steering vs LLM query rewriting (nDCG@10 / precision@10, {LLM_NOTE})\n\n"
          + table(["subscription", "pooled items judged", "unsteered", "steered (exact)", "LLM rewrite", "rewritten query"], rows)
          + f"\n\nPool per subscription: top {POOL_TOP} per system, 20 from ranks 100-300 of the steered ranking, 20 random; "
            f"deduplicated, shuffled; the judge sees only the interest and the item. Unjudged items count as not relevant. "
            f"Relevant means a score of 1 or 2 for precision@10 and graded gain for nDCG.\n\n{dist_line}\n\n{spot_line}\n")
    RESULTS.mkdir(parents=True, exist_ok=True)
    (RESULTS / "steering_vs_rewrite.md").write_text(md)
    print(md)


def main() -> None:
    ap = argparse.ArgumentParser()
    sp = ap.add_subparsers(dest="cmd", required=True)
    r = sp.add_parser("runs"); r.add_argument("--api"); r.add_argument("--dir", type=Path); r.add_argument("--user", default="dev"); r.set_defaults(f=cmd_runs)
    g = sp.add_parser("routing"); g.add_argument("--subs", default="synthetic-subs-3000"); g.add_argument("--P", type=int, default=16); g.set_defaults(f=cmd_routing)
    sp.add_parser("spotcheck").set_defaults(f=cmd_spotcheck)
    sp.add_parser("rewrite").set_defaults(f=cmd_rewrite)
    a = ap.parse_args()
    if a.cmd == "runs" and not (a.api or a.dir):
        ap.error("runs needs --api or --dir")
    a.f(a)


if __name__ == "__main__":
    main()
