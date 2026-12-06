"""Tailor v2: one bullet rewritten live toward one requirement, or shortened, on the fast model (Cerebras), behind
TAILOR_FAST.

Off by default (TAILOR_FAST=0); the owner said yes to Cerebras for tailoring on 2026-12-04 and deploy sets it. The bullet goes
through fast.Gate with the same redaction as cover rewrites and inside the same money share; the local guard runs on
the draft at once, and the claim check runs on Gemini (the fast model never marks its own work). A Cerebras rewrite
never takes a letter. Only a draft that passed both is kept, under the tailoring's `live` map, so /render can print it
as choice -1 without trusting text from the browser.

A steer is shown fast and checked after (live 2026-12-06: 3 to 7.5 s to a diff with the claim check inline). The first
call returns the draft once the local guard passes, with claim_ok null and `pending`, and parks it under
`live_pending`; the web shows the diff with Keep disabled and repeats the same call, which runs the claim check on the
parked draft instead of writing again. A bullet with no evidence for the requirement (no shared term, cosine under the
bar) gets no model call at all."""
import json
import logging
import os
import re

import fast as fastmod
import letter
import ukenglish
import tailoring
from tailoring import Deps, Version, doc_id

log = logging.getLogger(__name__)

STEER_TOKENS = 160  # one bullet of up to ~60 words, with room
SYSTEM = ("You rewrite one CV bullet so the part of it that bears on one job requirement comes first, in the "
          "requirement's own vocabulary where the bullet's facts allow. Start with the fact in the bullet that best "
          "matches the requirement (its task, tool or outcome), and word the rest around it, even if that means "
          "re-ordering the whole sentence. Never copy a phrase of five or more words from the requirement. Re-order, re-word and emphasise what the bullet "
          "already says. Never add a clause, adjective or claim, never restate the requirement, and never name a degree, "
          "subject, qualification, tool, employer or number the bullet does not contain. If nothing in the bullet bears on "
          "the requirement, output the bullet unchanged. Keep it one line, about the same length, in the bullet's own "
          "voice. Output only the bullet. " + ukenglish.PROMPT_RULE)
RETRY_NOTE = ("Your last draft was refused because it said something the bullet does not: {why}. Write it again with "
              "only the bullet's own facts, re-ordered or re-worded; if that leaves nothing to say toward the "
              "requirement, output the bullet unchanged.")
SHORTEN_SYSTEM = ("You shorten one CV bullet. Use only the facts already in the bullet: no new tools, employers, numbers "
                  "or claims. Keep it one line, at most the given number of characters, in the bullet's own voice. "
                  "Output only the bullet. " + ukenglish.PROMPT_RULE)
DROP_NOTE = ("Your last draft only dropped facts from the bullet; that is a shorter bullet, not a rewrite. Write it "
             "again keeping every fact, led by the one that best matches the requirement, or output the bullet "
             "unchanged.")
MODES = ("steer", "shorten")
REQ_BAR = 0.7  # web/src/lib/tailorv2.ts REQ_BAR: the cosine from which a line of the CV covers a requirement
TOOLISH = re.compile(r"[+#.]|\d")  # c++, c#, node.js, s3: short tokens that are still skills
STOP = frozenset("""the and for with from that this into over your our you are was were has have had will can may
able using use used work worked working team teams across within strong experience skills skill knowledge good great
excellent ability including such other more most also both each their them they its out not all any per via etc
role roles years year who what when where which while new build built""".split())


def _words(text: str) -> set[str]:
    return set(re.findall(r"[a-z0-9][a-z0-9+#.]*[a-z0-9+#]|[a-z0-9]", text.casefold()))


def drops_only(original: str, draft: str) -> bool:
    """True when the draft says nothing the original does not and leaves some of it out: a cut, not a rewrite."""
    o, d = _words(original), _words(draft)
    return bool(d) and d < o


class Off(Exception):
    """TAILOR_FAST is not on, or there is no fast model: the editor keeps to the written ladder."""


def enabled() -> bool:
    return os.environ.get("TAILOR_FAST", "0") == "1"


def steer(d: Deps, uid: str, event_id: str, bullet_id: str, requirement: int, mode: str = "steer") -> dict:
    if not enabled() or getattr(d, "fast", None) is None:
        raise Off()
    if mode not in MODES:
        raise LookupError("no such mode")
    did = doc_id(uid, event_id)
    t = d.store.get_tailoring(did) or {}
    reqs = t.get("requirements") or []
    b = next((x for x in t.get("bullets") or [] if x.get("bullet_id") == bullet_id), None)
    if b is None or (mode == "steer" and not 0 <= requirement < len(reqs)):
        raise LookupError("no such bullet or requirement")
    original = b["original"]
    # Shortening starts from the text the owner sees (the kept live draft, if any) and aims at 85% of the original.
    base = ((t.get("live") or {}).get(bullet_id) or {}).get("text") or original if mode == "shorten" else original
    tex = (d.blob.get(f"private/{uid}/cv.tex") or b"").decode(errors="replace")
    c = letter.contact(tex)
    if mode == "steer":
        prompt, system = ("Bullet and requirement (JSON):\n"
                          + json.dumps({"bullet": original, "requirement": reqs[requirement]}, ensure_ascii=False)), SYSTEM
    else:
        limit = max(40, int(len(base) * 0.85))
        prompt, system = ("Bullet and character limit (JSON):\n"
                          + json.dumps({"bullet": base, "max_chars": limit}, ensure_ascii=False)), SHORTEN_SYSTEM
    pend = (t.get("live_pending") or {}).get(bullet_id) or {}
    if mode == "steer" and pend.get("state") == "drafted" and pend.get("requirement") == requirement and pend.get("text"):
        return _settle(d, uid, did, bullet_id, original, requirement, str(pend["text"]))
    if mode == "steer" and not evidence(original, reqs[requirement], _cover(b, requirement)):
        # Nothing in the bullet bears on the requirement: no model call, and the web asks the gap question instead.
        return _result(original, original, mode, ok=False, claim_ok=None, reasons=["no_evidence"])

    def draft(extra: str = "") -> Version:
        p = prompt if not extra else prompt + "\n" + extra
        text = ukenglish.uk(tailoring._one_line("".join(d.fast.stream(fastmod.redact(p, c), fastmod.redact(system, c),
                                                                      STEER_TOKENS, uid=uid, priority="live",
                                                                      wait=True))))
        v = Version(text=text, why="live", adds_facts=False, addresses=[requirement] if mode == "steer" else [])
        tailoring._check(d, original, v, "\n".join(reqs))
        # A steer shows after the local guard and is claim-checked by the next call (show fast, check after);
        # a shorten has no second call, so it is checked here.
        if v.ok and mode == "shorten":
            _claim(d, original, v)
        return v

    def echoed(x: Version) -> list[str]:
        return [r.split(":", 1)[1] for r in x.reasons if r.startswith("echo:")]

    v = draft()
    # A refused steer is tried once more with what was refused, so one clause the bullet cannot back (or one phrase
    # copied from the requirement) does not cost the owner the whole rewrite. A draft that only cuts facts is tried
    # again the same way (live 2026-12-05: every chip came back refused, then "rewrites" that only truncated).
    if mode == "steer":
        note = ""
        if not v.ok and v.new_tokens:
            note = RETRY_NOTE.format(why=", ".join(v.new_tokens[:3]))
        elif not v.ok and echoed(v):
            note = RETRY_NOTE.format(why="it copies the requirement's own words (" + "; ".join(echoed(v)[:2]) + ")")
        elif v.ok and drops_only(original, v.text):
            note = DROP_NOTE
        if note:
            v = draft(note)
        # Nothing honest to change: the bullet repeated, or only cut. Say so; keep nothing.
        if v.ok and (tailoring._one_line(v.text).casefold() == tailoring._one_line(original).casefold()
                     or drops_only(original, v.text)):
            v.reasons.append("unchanged")
        if v.ok:
            d.store.merge_tailoring(uid, did, {"live_pending": {bullet_id: {"text": v.text, "requirement": requirement,
                                                                            "state": "drafted"}}})
            return _result(original, v.text, mode, ok=True, claim_ok=None, reasons=[], pending=True)
    if v.ok:
        d.store.merge_tailoring(uid, did, {"live": {bullet_id: {"text": v.text, "mode": mode, "requirement": requirement}}})
    return _result(original, v.text, mode, ok=v.ok, claim_ok=v.claim_ok, reasons=v.reasons, new_tokens=v.new_tokens,
                   unsupported=v.unsupported)


def _claim(d: Deps, original: str, v: Version) -> None:
    ok, unsupported = tailoring._claims(d.llm, {"live": (original, v.text)}).get("live", (False, []))
    v.claim_ok, v.unsupported = ok, unsupported
    if not ok:
        v.reasons.append("claim_check")


def _settle(d: Deps, uid: str, did: str, bullet_id: str, original: str, requirement: int, text: str) -> dict:
    """The second call for a shown steer draft: the claim check on Gemini. A pass is kept for /render; a fail is
    reported so the web puts the bullet back with the reason. Either way the pending draft is spent."""
    v = Version(text=text, why="live", adds_facts=False, addresses=[requirement])
    _claim(d, original, v)
    d.store.merge_tailoring(uid, did, {"live_pending": {bullet_id: {"text": text, "requirement": requirement,
                                                                    "state": "checked"}}})
    if v.ok:
        d.store.merge_tailoring(uid, did, {"live": {bullet_id: {"text": text, "mode": "steer", "requirement": requirement}}})
    return _result(original, text, "steer", ok=v.ok, claim_ok=v.claim_ok, reasons=v.reasons, unsupported=v.unsupported)


def _result(original: str, draft: str, mode: str, ok: bool, claim_ok, reasons, new_tokens=(), unsupported=(),
            pending: bool = False) -> dict:
    return {"text": draft if ok and claim_ok else original, "mode": mode, "draft": draft, "provider": "cerebras",
            **({"pending": True} if pending else {}),
            "guard": {"ok": ok, "new_tokens": list(new_tokens), "claim_ok": claim_ok,
                      "reasons": list(dict.fromkeys(reasons)), **({"unsupported": list(unsupported)} if unsupported else {})}}


def _terms(text: str) -> set[str]:
    """Content words, cut to a five-letter stem so "deploying" meets "deployed"; stop words and short words go."""
    return {w[:5] for w in _words(text) if len(w) >= 3 and w not in STOP} | {w for w in _words(text) if TOOLISH.search(w)}


def _cover(b: dict, requirement: int) -> float:
    c = ((b.get("ladder") or [{}])[0] or {}).get("cover") or []
    return float(c[requirement]) if requirement < len(c) else -1.0


def evidence(bullet: str, requirement: str, cover: float) -> bool:
    """True when the bullet carries evidence for the requirement: a shared skill or term, or an embedder cosine at
    the coverage bar (0.7, the web's REQ_BAR). Without either, a rewrite can only restate the requirement."""
    return bool(_terms(bullet) & _terms(requirement)) or cover >= REQ_BAR
