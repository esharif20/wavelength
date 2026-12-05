"""Cover v6: the knob's fan for the text ahead. When the knob rests at a sentence boundary, ONE fast-model call writes one
continuation of the paragraph per spoke, each bringing in different material: a CV line the letter does not use yet,
one of the owner's gap answers, a "why here" hook from the research, or a role-context fact. The materials are chosen without a model (the job's
axes and the embedder), each continuation is measured on the axes once, and a spoke whose continuation does not move
the paragraph beyond the dead band on any axis is dropped. `best` is the spoke that serves the axis with the most
headroom: the letter's weakest point, chosen before any call.

Nothing is stored and nothing is checked here: the web puts a spoke's text in when the owner drags to it, and the
claim check runs on the kept letter (POST /cover/check), as for the other rewrites."""
import logging
import re
import time
from typing import Iterator

import axes
import fast as fastmod
import letter
import research
from deps import LLMError

log = logging.getLogger("tailor.spokes")

SPOKES = 4  # at most: one call writes them all
SPOKE_TOKENS = SPOKES * 260
USED_COS = 0.82  # a material this close to a sentence of the letter is already in it (bge-small paraphrases ~0.85+)
LABEL_WORDS = 3


def _cos(a: list[float], b: list[float]) -> float:
    return axes._cos(a, b)


def _words(text: str, n: int = LABEL_WORDS) -> str:
    w = re.findall(r"[A-Za-z0-9][\w+#./-]*", text)
    return " ".join(w[:n])


def _value(v: list[float], ax: dict, th: dict) -> float:
    return axes._dot(axes._sub(v, ax["centre"]), th["dir"]) / (th["emphasis"] or 1.0)


def _sents(text: str) -> list[str]:
    return [s for p in re.split(r"\n\s*\n", text) for s in re.split(r"(?<=[.!?])\s+", p.strip()) if s.strip()]


def materials(note, ax: dict, letter_text: str, here: str = "") -> list[dict]:
    """Up to SPOKES materials, most useful first: the gap answer and CV lines that best serve the axes with the most
    headroom (an answer first when there is one), and the company material. A line the paragraph being rewritten
    (`here`) already says is skipped; one said elsewhere in the letter is kept at half its score (live 2026-12-05: a
    full letter uses nearly every line, and skipping all of them left no spoke). Embedder only."""
    themes = [t for t in ax.get("themes") or [] if t.get("source") == "requirement"]
    sents = _sents(letter_text)
    if not themes or not sents:
        return []
    here_s = _sents(here)
    both = note.d.embedder.embed(sents + here_s)  # one embedder call for the letter and the paragraph
    sv, hv = both[: len(sents)], both[len(sents):]
    letter_v = axes._unit(axes._mean(sv))
    headroom = {t["id"]: 1.0 - _value(letter_v, ax, t) for t in themes}
    # Every theme's direction, to say which one a material serves.
    out: list[dict] = []
    for bid, text, v in note.bullet_vectors():
        if not text.strip() or (hv and max(_cos(v, s) for s in hv) >= USED_COS):
            continue
        serve = max(themes, key=lambda t: _value(v, ax, t) * max(0.0, headroom[t["id"]]))
        score = _value(v, ax, serve) * max(0.0, headroom[serve["id"]])
        if max(_cos(v, s) for s in sv) >= USED_COS:
            score *= 0.5
        kind = "answer" if bid.startswith("answer:") else "cv"
        out.append({"id": bid, "kind": kind, "text": text, "axis": serve["id"], "label": serve["label"], "score": score})
    answers = sorted((m for m in out if m["kind"] == "answer"), key=lambda m: -m["score"])
    lines = sorted((m for m in out if m["kind"] == "cv"), key=lambda m: -m["score"])
    picked = answers[:1]
    company = company_materials(note, letter_text)
    picked += lines[: max(1, SPOKES - len(picked) - len(company))]
    picked += company[: SPOKES - len(picked)]
    # Labels name what the spoke brings in: the theme it serves (at most three words), or "Why here" for a fact.
    seen: set[str] = set()
    for m in picked:
        lab = _words(m["label"]) or "Your CV"
        if lab in seen:
            lab = _words(m["text"])
        seen.add(lab)
        m["label"] = lab
    return picked[:SPOKES]


def company_materials(note, letter_text: str) -> list[dict]:
    """Research v2: the best "why here" hook (a competitors or work fact that meets a requirement) and one role-context
    fact, each only if the letter does not say it yet. Cached research only; no model call."""
    facts = note.facts or []
    low = letter_text.lower()
    fresh = lambda f: f.get("text") and _words(f["text"], 6).lower() not in low  # noqa: E731
    out = []
    hook = next((h for h in research.hooks(facts, note.reqs or []) if fresh(facts[h["fact"]])), None)
    if hook:
        out.append({"id": f"fact:{hook['fact']}", "kind": "fact", "text": hook["text"], "axis": -1, "label": "Why here", "score": 0.0})
    role = next((i for i, f in enumerate(facts) if f.get("section") == "role" and fresh(f)), None)
    if role is not None:
        out.append({"id": f"fact:{role}", "kind": "fact", "text": facts[role]["text"], "axis": -1, "label": "The role", "score": 0.0})
    return out


def prompt(note, mats: list[dict]) -> str:
    kinds = {"cv": "CV bullet", "answer": "the applicant's own answer about their experience", "fact": "company fact"}
    lines = "\n".join(f"{i + 1}. ({kinds[m['kind']]}) {m['text']}" for i, m in enumerate(mats))
    return (note.prompt() + f"\n\nBEFORE is the note up to the reader's knob and REST is how its paragraph goes on now. "
            f"Write {len(mats)} different versions of REST, numbered as the MATERIAL list: version k continues from "
            "exactly where BEFORE stops, makes the paragraph's point with MATERIAL k (a fact or claim from it, said in "
            "new words), stays about as long as REST, and says nothing the material, the bullets or the ad do not "
            "state. Do not repeat BEFORE or AFTER. Output only the versions as plain prose, separated by a line that "
            "holds only ---.\n\n"
            f"MATERIAL:\n{lines}\n\nBEFORE:\n{note.before[-600:]}\n\nREST:\n{note.para}\n\nAFTER:\n{note.after[:300]}")


def stream(note, sse) -> Iterator[str]:
    """One `done` event: {spokes: [{id, kind, label, text, values}], best, dropped} or {refused}."""
    def refuse(reason: str):
        return sse("done", {"refused": reason, "spokes": []})

    gate = getattr(note.d, "fast", None)
    if gate is None:
        yield refuse("off")
        return
    ax = axes.cached(note)
    if not note.para.strip():
        yield refuse("nothing after the knob")
        return
    mats = materials(note, ax, note.before + note.para + note.after, here=note.para)
    if not mats:
        yield refuse("nothing new to bring in")
        return
    t0 = time.monotonic()
    c = letter.contact(note._cv_tex)
    from cover import SYSTEM, _logged  # the cover module imports this one; import late to keep one direction
    p = prompt(note, mats)
    try:
        sent = fastmod.redact(p, c)
        cost: dict = {}
        raw = "".join(_logged(note, gate.stream(sent, fastmod.redact(SYSTEM, c), SPOKE_TOKENS, uid=note.uid, priority="live", cost=cost),
                              len(sent.encode()) + len(SYSTEM.encode())))
    except fastmod.Fallback as e:
        yield refuse(e.reason)
        return
    except LLMError as e:
        log.warning("cover spokes fast: %s", e)
        yield refuse("error")
        return
    # Strict parse (owner 10:50): a "Spoke 2" or "Version 2" heading is a split, never text, and a note about the task
    # is left out of the version it sits in.
    parts = [" ".join(c for x in letter.versions(raw)[i:i + 1] for c in (letter.clean(y) for y in _sents(x))
                      if c and not letter.is_meta(c)) for i in range(len(mats))]
    parts = [x for x in parts if x.strip()]
    themes = [t for t in ax.get("themes") or [] if t["id"] in (ax.get("chosen") or [t["id"] for t in ax.get("themes") or []])]
    vecs = note.d.embedder.embed([note.para or note.before[-300:]] + parts) if parts else []
    cur = vecs[0] if vecs else []
    out, dropped = [], 0
    for m, text, v in zip(mats, parts, vecs[1:]):
        values = {t["id"]: round(_value(v, ax, t), 3) for t in themes}
        moved = max((abs(values[t["id"]] - _value(cur, ax, t)) for t in themes), default=0.0)
        if moved <= axes.DEAD_BAND or text.strip() == note.para.strip():
            dropped += 1
            continue
        out.append({"id": m["id"], "kind": m["kind"], "label": m["label"], "axis": m["axis"], "text": text, "values": values})
    best = out[0]["id"] if out else None  # materials come most useful first
    log.info("cover spokes micro_usd=%d spokes=%d dropped=%d", int(cost.get("micro_usd", 0)), len(out), dropped)
    yield sse("done", {"spokes": out, "best": best, "dropped": dropped, "provider": "cerebras",
                       "timing": {"total_ms": int((time.monotonic() - t0) * 1000)},
                       **({} if out else {"refused": "no spoke moved the paragraph"})})
