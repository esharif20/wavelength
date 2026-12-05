"""Cover v7: select to steer. The owner selects words in the letter or a phrase in the job ad, and one or two sentences
of the letter are rewritten around it on the fast model, streamed so the web can show the sentence re-forming in place.

- Scope: the sentences the web sends (`para`, at the caret or selection), or, for an ad phrase with none, the letter's
  sentence nearest the phrase by embedding plus its neighbour when that is nearly as close. Locked sentences are never
  picked. It works on a finished letter: nothing here depends on a knob.
- No evidence, no invention: an ad phrase no CV line or gap answer evidences (the axes' specificity rule) is answered
  with {gap: {requirement}}, and the web asks the gap question instead of writing.
- The prompt keeps the job and CV first (cover.Note.prompt), so the Cerebras prompt cache can hit across selections.
- Nothing is stored or checked here: the web keeps the rewrite and asks POST /cover/check, as for the other rewrites.

Events: `scope` {start, end} (offsets in prefix + para + after), `chunk` {text} as words arrive, then one `done`
{text, scope, evidence, provider, micro_usd, timing: {first_ms, total_ms}} or {refused} or {gap}.
"""
import logging
import re
import time
from typing import Iterator

import axes
import fast as fastmod
import letter
import ukenglish
from deps import LLMError

log = logging.getLogger("tailor.select")

SELECT_TOKENS = 320  # two sentences of about 30 words, with room
NEIGHBOUR_SLACK = 0.03  # a neighbour this close to the best sentence's cosine joins the scope
AD_SOURCES = ("ad",)

_SENT = re.compile(r"[^\s][^\n]*?(?:[.!?](?=\s|$)|(?=\n)|$)")


def spans(text: str) -> list[tuple[int, int, int]]:
    """(start, end, paragraph) per sentence of `text`: ends at . ! ? before a space, or at a line end."""
    out, para, pos = [], 0, 0
    for block in re.split(r"(\n\s*\n)", text):
        if not block.strip():
            pos += len(block)
            if "\n" in block:
                para += 1
            continue
        for m in _SENT.finditer(block):
            if m.group(0).strip():
                out.append((pos + m.start(), pos + m.end(), para))
        pos += len(block)
    return out


def selectsteer_sents(text: str) -> list[str]:
    """The sentences of `text`, in order."""
    return [text[a:b].strip() for a, b, _ in spans(text)]


def _same(a: str, b: str) -> bool:
    """The same words in the same order (spacing and case aside)."""
    w = lambda t: re.findall(r"[a-z0-9']+", t.lower())  # noqa: E731
    return w(a) == w(b)


# Live gate 06:25: an ad phrase took 4.0 s to its first token, all of it in two embedder calls (the letter-words path
# took 0.29 s). Vectors are kept per process by text, so a second selection on the same letter embeds only the phrase.
_VECS: dict[str, list[float]] = {}
_VECS_MAX = 4000


def _embed(note, texts: list[str]) -> list[list[float]]:
    """`texts` embedded, from the process cache where it has them, the rest in one embedder call."""
    todo = [t for t in dict.fromkeys(texts) if t not in _VECS]
    if todo:
        if len(_VECS) + len(todo) > _VECS_MAX:
            _VECS.clear()
        _VECS.update(zip(todo, note.d.embedder.embed(todo)))
    return [_VECS[t] for t in texts]


def warm(note, text: str) -> None:
    """Embed what a first selection on `text` will need (the requirements and the letter's sentences), so the owner's
    first ad phrase embeds only the phrase (live 07:20: 1.36 s to the first token cold, 0.33 s warm). Never raises."""
    try:
        note.bullet_vectors()  # kept per process by uid and CV version
        _embed(note, [str(r) for r in (note.reqs or []) if str(r).strip()][:10] + [text[a:b] for a, b, _ in spans(text)])
    except Exception as e:  # a warm-up: the selection embeds what it needs anyway
        log.info("cover select warm: %s", type(e).__name__)


def _cos(a: list[float], b: list[float]) -> float:
    return sum(x * y for x, y in zip(a, b))


def pick_scope(note, text: str, phrase: str, locked: list[str]) -> tuple[int, int] | None:
    """The sentence of `text` nearest `phrase` (and its neighbour in the same paragraph when nearly as close)."""
    cands = [(a, b, p) for a, b, p in spans(text) if text[a:b].strip() not in locked]
    if not cands:
        return None
    vs = _embed(note, [phrase] + [text[a:b] for a, b, _ in cands])
    sims = [_cos(vs[0], v) for v in vs[1:]]
    i = max(range(len(cands)), key=lambda k: sims[k])
    a, b, p = cands[i]
    near = [j for j in (i - 1, i + 1) if 0 <= j < len(cands) and cands[j][2] == p and sims[j] >= sims[i] - NEIGHBOUR_SLACK]
    if near:
        j = max(near, key=lambda k: sims[k])
        a, b = min(a, cands[j][0]), max(b, cands[j][1])
    return a, b


def evidence(note, ax: dict | None, phrase: str) -> list[dict]:
    """CV lines and gap answers that evidence an ad phrase: cos(phrase, line) less the line's mean cosine over the job's
    themes, kept at or above axes.EVIDENCE_SPEC (the rule the dials use), the top two."""
    bullets = note.bullet_vectors()
    if not bullets:
        return []
    # The job's requirements are the baseline (as the axes' themes are), embedded with the phrase in one call.
    reqs = [str(r) for r in (note.reqs or []) if str(r).strip()][:10]
    vs = _embed(note, [phrase] + reqs)
    pv, tvs = vs[0], vs[1:]
    out = []
    for bid, text, v in bullets:
        base = sum(_cos(t, v) for t in tvs) / len(tvs) if tvs else 0.0
        s = _cos(pv, v) - base
        if s >= axes.EVIDENCE_SPEC:
            out.append((s, {"id": bid, "text": text}))
    return [e for _, e in sorted(out, key=lambda x: -x[0])[:2]]


def task(note, ev: list[dict]) -> str:
    """The SELECT instruction, after the fixed part of the prompt."""
    marked = [t for t in note.themes if t.get("source") == "letter"]
    asked = [t for t in note.themes if t.get("source") in AD_SOURCES]
    angle = [t for t in note.themes if t.get("source") == "research"]
    n = max(1, len(selectsteer_sents(note.para)) if note.para.strip() else 1)
    lines = []
    if marked:
        # Live 2026-12-05: "make them carry the sentences, kept as they are" came back as the same sentence.
        lines.append("The applicant marked these words as what matters most here: "
                     + "; ".join(f'"{str(t["span"])[:200]}"' for t in marked)
                     + ". Rebuild the sentences around them: lead with them, say what the applicant did with or about "
                     "them using a fact from the bullets, and keep the marked words themselves.")
    if asked:
        lines.append("Answer what the job asks for in "
                     + "; ".join(f'"{str(t["span"])[:200]}"' for t in asked)
                     + ", in the applicant's words, using only this evidence: "
                     + "; ".join(f'"{e["text"]}"' for e in ev) + ".")
    if angle:
        lines.append("Bring in this about the company, as understanding, never as something the applicant did: "
                     + "; ".join(f'"{str(t["span"])[:200]}"' for t in angle) + ".")
    return ("\n\nRewrite the SENTENCES below, which sit between BEFORE and AFTER in the note. " + " ".join(lines)
            + f" Write {n} sentence{'s' if n > 1 else ''}, about as long as now, reading on from BEFORE into AFTER, "
            "worded clearly differently from the current SENTENCES (never return them unchanged). Keep "
            "every fact the sentences state that the change does not replace, and say nothing the evidence, the bullets "
            "or the ad do not state. Output only the new sentences, as plain prose.\n\n"
            f"BEFORE:\n{note.before[-600:]}\n\nSENTENCES:\n{note.para}\n\nAFTER:\n{note.after[:300]}")


def _words(pieces) -> Iterator[str]:
    """Whole words from a token stream (so the UK pass never sees half a word), the rest at the end."""
    buf = ""
    for p in pieces:
        buf += p
        cut = max(buf.rfind(" "), buf.rfind("\n"))
        if cut > 0:
            yield buf[:cut + 1]
            buf = buf[cut + 1:]
    if buf:
        yield buf


def stream(note, sse, locked: list[str]) -> Iterator[str]:
    def refuse(reason: str, **extra):
        return sse("done", {"refused": reason, **extra})

    gate = getattr(note.d, "fast", None)
    if gate is None:
        yield refuse("off")
        return
    t0 = time.monotonic()
    full = note.before + note.para + note.after
    ad = next((t for t in note.themes if t.get("source") in AD_SOURCES), None)
    ev: list[dict] = []
    if ad:
        if not note.para.strip():
            # One embedder call for everything this selection needs: the phrase, the requirements, the letter's sentences.
            _embed(note, [str(ad["span"])] + [str(r) for r in (note.reqs or []) if str(r).strip()][:10]
                   + [full[a:b] for a, b, _ in spans(full)])
        ev = evidence(note, None, str(ad["span"]))
        if not ev:
            yield sse("done", {"gap": {"requirement": str(ad["span"])[:200]}})
            return
    prep_ms = int((time.monotonic() - t0) * 1000)  # evidence: the bullet vectors and the phrase's embedding
    if not note.para.strip():
        # An ad phrase, or a research hook (the map's "Why here" pin): the nearest sentence of the letter.
        lead = ad or next((t for t in note.themes if t.get("source") == "research"), None)
        if not lead:
            yield refuse("nothing selected")
            return
        got = pick_scope(note, full, str(lead["span"]), locked)
        if not got:
            yield refuse("nothing to rewrite")
            return
        a, b = got
        note.before, note.para, note.after = full[:a], full[a:b], full[b:]
    if note.para.strip() in locked:
        yield refuse("locked")
        return
    scope_ms = int((time.monotonic() - t0) * 1000)
    a, b = len(note.before), len(note.before) + len(note.para)
    yield sse("scope", {"start": a, "end": b})
    c = letter.contact(note._cv_tex)
    from cover import SYSTEM, _logged  # the cover module imports this one; import late to keep one direction
    p = note.prompt() + task(note, ev)
    sent = fastmod.redact(p, c)
    cost: dict = {}
    text, first = "", None
    try:
        pieces = gate.stream(sent, fastmod.redact(SYSTEM, c), SELECT_TOKENS, uid=note.uid, priority="live", cost=cost)
        for w in _words(_logged(note, pieces, len(sent.encode()) + len(SYSTEM.encode()))):
            w = ukenglish.uk(w.lstrip() if not text else w)
            if not w:
                continue
            if first is None:
                first = int((time.monotonic() - t0) * 1000)
            text += w
            yield sse("chunk", {"text": w})
    except fastmod.Fallback as e:
        yield refuse(e.reason)
        return
    except LLMError as e:
        log.warning("cover select fast: %s", e)
        yield refuse("error")
        return
    # A label or a note about the task never enters the letter (owner 10:50): the selection is refused instead.
    sents = [letter.clean(s) for s in selectsteer_sents(letter.unlabel(text))]
    out = "" if any(letter.is_meta(s) for s in sents) else " ".join(sents).strip()
    if not out:
        yield refuse("empty")
        return
    if _same(out, note.para):
        yield refuse("no change")
        return
    # Keep the span's own outer spacing, so the letter around it is unchanged byte for byte.
    lead = note.para[: len(note.para) - len(note.para.lstrip())]
    trail = note.para[len(note.para.rstrip()):]
    micro = int(cost.get("micro_usd", 0))
    total = int((time.monotonic() - t0) * 1000)
    # Live 08:02: a first ad phrase took 2.1 s with the vectors warm; prep and scope say how much was embedding.
    log.info("cover select micro_usd=%d first_ms=%s total_ms=%d prep_ms=%d scope_ms=%d in_bytes=%d ad=%s", micro, first,
             total, prep_ms, scope_ms, len(sent.encode()), bool(ad))
    yield sse("done", {"text": lead + out + trail, "scope": {"start": a, "end": b},
                       "evidence": [e["id"] for e in ev], "provider": "cerebras", "micro_usd": micro,
                       "timing": {"first_ms": first, "total_ms": total}})
