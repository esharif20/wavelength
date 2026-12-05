"""Cover v3 C2+C3: the letter's steering axes come from the job, not a fixed list.

Themes are the job's requirements and its cached research facts. Each is an embedding direction from a FIXED job
centre (the mean of its themes, set once per job, as the api's BulletDials centres on the archive mean), never from
the moving letter, so a bar cannot drift while the owner watches. An axis is offered only where a CV bullet evidences
it (see EVIDENCE_SPEC); a theme with none is a "gap", shown and never steered, so a steer cannot invite an invented
claim. Labels are at most three words taken from the theme's own text, chosen by the embedder. No hand lists and no
LLM call: one embedder call builds a job's axes, one more measures a letter (.tsf/research/cover-axes-signal.md).
"""
import logging
import math
import re
import threading
import time

from tailoring import _cos, doc_id

log = logging.getLogger("tailor.axes")

# A bullet evidences a theme when it is this much closer to it than to the job's average theme (cosine). Calibrated on
# bge-small-en-v1.5 with a fictional job (cover-axes-signal.md): true evidence scored +0.104 to +0.240, themes the CV
# lacks +0.005 and +0.036; a raw cosine floor could not separate them (a lacking theme scored 0.599, true on-call
# evidence 0.568), because a bullet that is close to everything is close to every theme.
EVIDENCE_SPEC = 0.08
MAX_AXES, MAX_GAPS, MAX_THEMES = 4, 2, 10
LABEL_WORDS = 3
LABEL_SLACK = 0.05
# A change smaller than this (in units of the axis's job emphasis) is within what a no-op paraphrase moves: shown as no
# change (cover-axes-signal.md: no-op sd 0.0068 at letter level, about 2 sd as a share of a typical emphasis).
DEAD_BAND = 0.05
VERSION = 1


def _unit(v):
    n = math.sqrt(sum(x * x for x in v)) or 1.0
    return [x / n for x in v]


def _sub(a, b):
    return [x - y for x, y in zip(a, b)]


def _dot(a, b):
    return sum(x * y for x, y in zip(a, b))


def _mean(vs):
    return [sum(c) / len(vs) for c in zip(*vs)]


def _windows(text: str) -> list[str]:
    """Every run of one to three words in the theme's text, as written (the label is taken from it, never made up)."""
    words = re.findall(r"[A-Za-z0-9][\w+#./-]*", text)
    every = [" ".join(words[i:i + n]) for n in range(1, LABEL_WORDS + 1) for i in range(len(words) - n + 1)]
    # A label does not start or end on a short lowercase joining word (the shape of "and", "with", "at"; a shape
    # rule, not a list): "Kubernetes operations", never "operations at".
    joint = lambda w: len(w) <= 3 and w.islower()  # noqa: E731
    kept = [w for w in every if not joint(w.split()[0]) and not joint(w.split()[-1])]
    return kept or every


LABEL_PER_LEN = 2  # label candidates kept per window length (1, 2 and 3 words): at most 6 per theme


def _shortlist(ws: list[str]) -> list[str]:
    """Cover v6: the few label candidates worth embedding, with no model. Live 2026-12-05 the build embedded every
    window of every theme (several hundred texts, 7.5 s warm); now the two most specific windows of each length: most
    content words (four letters or more, a capital, a digit or a symbol), then the longest, then the earliest. The
    closeness rule below still picks among them, so the label stays a phrase from the theme."""
    content = lambda t: len(t) >= 4 or not t.isalpha() or t[:1].isupper()  # noqa: E731
    out: list[str] = []
    for n in range(1, LABEL_WORDS + 1):
        same = [(i, w) for i, w in enumerate(ws) if len(w.split()) == n]
        same.sort(key=lambda iw: (-sum(content(t) for t in iw[1].split()), -len(iw[1]), iw[0]))
        out += [w for _, w in same if w not in out][:LABEL_PER_LEN]
    return out


EMBED_BATCH = 256  # the embedder's MAX_TEXTS per request


def _embed(embedder, texts: list[str]) -> list[list[float]]:
    """In batches: ten long requirements make several hundred label windows, and one request over the embedder's 256
    answered 400 (live 2026-12-04 18:29 and 23:45, "cover axes: HTTPStatusError" on every job with long requirements)."""
    out: list[list[float]] = []
    for i in range(0, len(texts), EMBED_BATCH):
        out += embedder.embed(texts[i:i + EMBED_BATCH])
    return out


def build(note, labels: bool = False) -> dict:
    """The job's themes, their directions from the fixed centre, their emphasis, evidence and labels. The bullet
    vectors are the stored ones where they line up.

    Cover v6: first open embeds the themes only (at most MAX_THEMES texts, one call), with a rough label per theme
    (the shortlist's most specific two-word window, no model), so the dials show at once. `labels=True` (or
    refine_labels later) embeds the label shortlist too and picks each label by closeness to its theme."""
    themes = [(t, "requirement") for t in note.reqs] + [(f["text"], "research") for f in (note.facts or [])]
    themes = [(t.strip(), s) for t, s in themes if t and t.strip()][:MAX_THEMES]
    if len(themes) < 2:
        return {"version": VERSION, "themes": [], "centre": []}
    tv = _embed(note.d.embedder, [t for t, _ in themes])
    centre = _mean(tv)
    evidence = _evidence(note, tv)
    out = []
    for i, (text, source) in enumerate(themes):
        d = _sub(tv[i], centre)
        # The theme's own vector is kept, so new evidence (a gap answer) is matched again without this build.
        out.append({"id": i, "label": _cap(_rough(text)), "source": source, "text": text[:300],
                    "dir": _unit(d), "emphasis": math.sqrt(_dot(d, d)), "evidence": evidence[i], "vec": tv[i]})
    ax = {"version": VERSION, "themes": out, "centre": centre, "chosen": None, "labels": "rough"}
    return refine_labels(note, ax) if labels else ax


def _cap(label: str) -> str:
    return label[:1].upper() + label[1:]


def _rough(text: str) -> str:
    """A label with no model: the most specific two-word window of the theme, else one word, else its start."""
    short = _shortlist(_windows(text))
    two = [w for w in short if len(w.split()) == 2]
    return (two or short or [text[:30]])[0]


def refine_labels(note, ax: dict) -> dict:
    """Each theme's label by closeness: the shortest shortlisted window within LABEL_SLACK of the closest one to the
    theme (bge-small on a fictional job: "Distributed systems", "Kubernetes operations", "carbon-aware"). One embed call
    of at most 6 windows per theme. Done beside a draft, or on a later reading, never on first open."""
    themes = ax.get("themes") or []
    if not themes or not all(th.get("vec") for th in themes):
        return ax
    wins = [_shortlist(_windows(th["text"])) for th in themes]
    flat = [w for ws in wins for w in ws]
    wv = _embed(note.d.embedder, flat) if flat else []
    k, out = 0, []
    for th, ws in zip(themes, wins):
        wvi = wv[k:k + len(ws)]
        k += len(ws)
        label = th["label"]
        if ws:
            own = [_cos(w, th["vec"]) for w in wvi]
            best = max(own)
            label = _cap(ws[min((j for j in range(len(ws)) if own[j] >= best - LABEL_SLACK), key=lambda j: (len(ws[j].split()), -own[j]))])
        out.append({**th, "label": label})
    return {**ax, "themes": out, "labels": "fine"}


def _evidence(note, tv: list[list[float]]) -> list[list[dict]]:
    """Per theme, the CV lines (and answers) that stand out for it: cos(theme, bullet) against the bullet's mean over
    all themes (specificity), the top two at or above EVIDENCE_SPEC."""
    bullets = note.bullet_vectors()
    cos = [[_cos(t, b) for _, _, b in bullets] for t in tv]
    mean_b = [sum(cos[i][j] for i in range(len(tv))) / len(tv) for j in range(len(bullets))]
    out = []
    for i in range(len(tv)):
        spec = sorted(((cos[i][j] - mean_b[j], j) for j in range(len(bullets))), reverse=True)
        out.append([{"bullet_id": bullets[j][0], "text": bullets[j][1]} for s, j in spec[:2] if s >= EVIDENCE_SPEC])
    return out


REFINE_AFTER_S = 10.0  # rough labels are refined by a reading at least this long after the build
BUILD_WAIT_S = 45.0  # a build on a cold embedder took 33 to 45 s live
BUILD_POLL_S = 0.5
_locks: dict[str, threading.Lock] = {}
_locks_guard = threading.Lock()


def cached(note) -> dict:
    """The job's axes, built once and kept on its tailoring (deleted with the profile). One build per job at a time in
    this process: a request that arrives during a build (the draft's, below) waits for it and reads its result."""
    key = doc_id(note.uid, note.event_id)
    with _locks_guard:
        lock = _locks.setdefault(key, threading.Lock())
    with lock:
        return _cached(note, key)


def _cached(note, key: str) -> dict:
    t = note.d.store.get_tailoring(key) or {}
    got = t.get("cover_axes")
    # Cover v5: answers are evidence too (ids only; no text kept). Live 2026-12-05: a new answer rebuilt every job's
    # axes on its next open (9 to 10 s of label-window embedding). With the themes' vectors kept, only the evidence is
    # matched again: the answers' one embedder call.
    answers = ",".join(sorted(a["id"] for a in getattr(note, "answers", [])))
    if isinstance(got, dict) and got.get("version") == VERSION and got.get("themes"):
        if got.get("answers", "") == answers:
            return got
        if all(th.get("vec") for th in got["themes"]):
            ev = _evidence(note, [th["vec"] for th in got["themes"]])
            got = {**got, "themes": [{**th, "evidence": e} for th, e in zip(got["themes"], ev)], "answers": answers}
            note.d.store.merge_tailoring(note.uid, key, {"cover_axes": {"themes": got["themes"], "answers": answers}})
            return got
    # Another instance may be building this job's axes (live 2026-12-05 cold: two instances built at once, 37.0 and
    # 33.4 s on one cold embedder). Its marker is on the doc: wait for its result rather than build again.
    mark = t.get("cover_axes_building")
    if isinstance(mark, (int, float)) and mark > time.time():
        deadline = min(mark, time.time() + BUILD_WAIT_S)
        while time.time() < deadline:
            time.sleep(BUILD_POLL_S)
            again = (note.d.store.get_tailoring(key) or {}).get("cover_axes")
            if isinstance(again, dict) and again.get("version") == VERSION and again.get("themes"):
                return again
    note.d.store.merge_tailoring(note.uid, key, {"cover_axes_building": time.time() + BUILD_WAIT_S})
    # Why it builds (live 2026-12-05: a job built at 02:57:21 built again at 02:59:51; the reason was not logged).
    why = ("none" if not isinstance(got, dict) else "version" if got.get("version") != VERSION
           else "no themes" if not got.get("themes") else "answers, no vectors")
    t0 = time.monotonic()
    got = {**build(note), "answers": answers, "built_at": time.time()}
    log.info("cover axes built ms=%d themes=%d why=%s", int((time.monotonic() - t0) * 1000), len(got["themes"]), why)
    note.d.store.merge_tailoring(note.uid, key, {"cover_axes": got, "cover_axes_building": 0} if got["themes"] else {"cover_axes_building": 0})
    return got


def prebuild(note) -> None:
    """Cover v6: build the job's axes while its first draft is written (the draft's request holds the CPU), so the
    dials are cached when the letter shows. Best effort: a failure here is the open's to retry."""
    try:
        ax = cached(note)
        if ax.get("labels") == "rough":
            refined(note)
    except Exception as e:  # the embedder scales to zero and 429s under load
        log.warning("cover axes prebuild: %s", type(e).__name__)


def refined(note) -> dict:
    """The axes with labels by closeness (refine_labels), stored; rough ones are refined once, under the job's lock."""
    key = doc_id(note.uid, note.event_id)
    with _locks_guard:
        lock = _locks.setdefault(key, threading.Lock())
    with lock:
        ax = _cached(note, key)
        if ax.get("labels") != "rough":
            return ax
        t0 = time.monotonic()
        ax = refine_labels(note, ax)
        log.info("cover axes labels ms=%d", int((time.monotonic() - t0) * 1000))
        note.d.store.merge_tailoring(note.uid, key, {"cover_axes": {"themes": ax["themes"], "labels": ax["labels"]}})
        return ax


def _paras(text: str) -> list[str]:
    return [p.strip() for p in re.split(r"\n\s*\n", text) if p.strip()]


def _sents(para: str) -> list[str]:
    return [s for s in re.split(r"(?<=[.!?])\s+", para.strip()) if s]


def measure(note, ax: dict, text: str) -> dict:
    """Where the letter sits on each axis (one embedder call over its sentences), ranked by headroom: the job's
    emphasis on the theme minus the letter's projection. The set of axes is chosen once per job (the first measure)
    and only re-ranked after; themes with no evidence are gaps. Each axis names the paragraph a steer would rewrite
    (the body paragraph already furthest along it) and its sentences, for the rule beside them."""
    paras = _paras(text)
    sents = [(pi, s) for pi, p in enumerate(paras) for s in _sents(p)]
    if not sents or not ax.get("themes"):
        return {"axes": [], "gaps": []}
    sv = note.d.embedder.embed([s for _, s in sents])
    centre = ax["centre"]
    letter_v = _unit(_mean(sv))
    rows = []
    for th in ax["themes"]:
        p = _dot(_sub(letter_v, centre), th["dir"])
        em = th["emphasis"] or 1.0
        per = [_dot(_sub(v, centre), th["dir"]) for v in sv]
        by_para: dict[int, list[float]] = {}
        for (pi, _), x in zip(sents, per):
            by_para.setdefault(pi, []).append(x)
        body = [pi for pi in by_para if pi > 0] or list(by_para)
        target = max(body, key=lambda pi: sum(by_para[pi]) / len(by_para[pi]))
        # Cover v7 Requirement map: the sentences that carry this theme (at most 3, as text, strongest first): those
        # within COVER_SHARE of the strongest and past COVER_MIN, measured against the theme's emphasis.
        top = max(per) / em if per else 0.0
        covers = [sents[i][1] for i in sorted(range(len(per)), key=lambda i: -per[i])
                  if per[i] / em >= max(COVER_MIN, COVER_SHARE * top)][:3]
        rows.append({"id": th["id"], "label": th["label"], "source": th["source"], "text": th.get("text", ""),
                     "covers": covers,
                     "evidence": th["evidence"], "value": round(p / em, 3), "headroom": round((em - p) / em, 3),
                     "para": target, "sentences": [i for i, (pi, _) in enumerate(sents) if pi == target],
                     "para_value": round(sum(by_para[target]) / len(by_para[target]) / em, 3)})
    steer = [r for r in rows if r["evidence"]]
    chosen = ax.get("chosen")
    if not chosen:
        chosen = [r["id"] for r in sorted(steer, key=lambda r: -r["headroom"])[:MAX_AXES]]
        ax["chosen"] = chosen
        note.d.store.merge_tailoring(note.uid, doc_id(note.uid, note.event_id), {"cover_axes": {"chosen": chosen}})
    axes = sorted((r for r in steer if r["id"] in chosen), key=lambda r: -r["headroom"])
    gaps = sorted((r for r in rows if not r["evidence"]), key=lambda r: -next(
        t["emphasis"] for t in ax["themes"] if t["id"] == r["id"]))[:MAX_GAPS]
    return {"axes": axes, "gaps": [{"id": g["id"], "label": g["label"], "source": g["source"], "text": g["text"]} for g in gaps],
            "dead_band": DEAD_BAND}


OUTLINE_PARAS = 3
COVER_MIN = 0.35  # a sentence carries a theme from a third of the job's emphasis on it
COVER_SHARE = 0.7  # and within 70% of the letter's strongest sentence for it


def outline(note, ax: dict) -> dict:
    """Cover v4 D1: the plan before prose, from the job's axes alone (no model call): the top requirements by emphasis
    that the CV has evidence for, one paragraph each, its best bullet first and the next as the swap; one company fact
    (cached research only) on the middle paragraph. The owner swaps and reorders it, then the draft follows it."""
    reqs = sorted((t for t in ax.get("themes") or [] if t.get("source") == "requirement" and t.get("evidence")),
                  key=lambda t: -float(t.get("emphasis") or 0))[:OUTLINE_PARAS]
    facts = [f["text"] for f in (note.facts or []) if f.get("text")][:3]
    paras = [{"requirement": t["label"], "text": t.get("text", ""), "bullets": t["evidence"][:3],
              "fact": 0 if facts and i == 1 else -1} for i, t in enumerate(reqs)]
    return {"outline": paras, "facts": facts}
