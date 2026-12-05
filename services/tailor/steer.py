"""Tailor v2: one bullet rewritten live toward one requirement, or shortened, on the fast model (Cerebras), behind
TAILOR_FAST.

Off by default (TAILOR_FAST=0); the owner said yes to Cerebras for tailoring on 2026-12-04 and deploy sets it. The bullet goes
through fast.Gate with the same redaction as cover rewrites and inside the same money share; the local guard runs on
the draft at once, and the claim check runs on Gemini (the fast model never marks its own work). A Cerebras rewrite
never takes a letter. The editor shows it as a draft row and Accept is blocked until both checks pass. Only a draft that
passed both is kept, under the tailoring's `live` map, so /render can print it as choice -1 without trusting text
from the browser."""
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
    def draft(extra: str = "") -> Version:
        p = prompt if not extra else prompt + "\n" + extra
        text = ukenglish.uk(tailoring._one_line("".join(d.fast.stream(fastmod.redact(p, c), fastmod.redact(system, c),
                                                                      STEER_TOKENS, uid=uid, priority="live"))))
        v = Version(text=text, why="live", adds_facts=False, addresses=[requirement] if mode == "steer" else [])
        tailoring._check(d, original, v, "\n".join(reqs))
        if v.ok:
            ok, unsupported = tailoring._claims(d.llm, {"live": (original, v.text)}).get("live", (False, []))
            v.claim_ok, v.unsupported = ok, unsupported
            if not ok:
                v.reasons.append("claim_check")
        return v

    def echoed(x: Version) -> list[str]:
        return [r.split(":", 1)[1] for r in x.reasons if r.startswith("echo:")]

    v = draft()
    # A refused steer is tried once more with what was refused, so one clause the bullet cannot back (or one phrase
    # copied from the requirement) does not cost the owner the whole rewrite. A draft that only cuts facts is tried
    # again the same way (live 2026-12-05: every chip came back refused, then "rewrites" that only truncated).
    if mode == "steer":
        note = ""
        if not v.ok and (v.new_tokens or v.unsupported):
            note = RETRY_NOTE.format(why=", ".join((v.unsupported or v.new_tokens)[:3]))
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
    if v.ok and "unchanged" not in v.reasons:
        d.store.merge_tailoring(uid, did, {"live": {bullet_id: {"text": v.text, "mode": mode, "requirement": requirement}}})
    return {"text": v.text if v.ok else original, "mode": mode, "draft": v.text, "provider": "cerebras",
            "guard": {"ok": v.ok, "new_tokens": v.new_tokens, "claim_ok": v.claim_ok,
                      "reasons": list(dict.fromkeys(v.reasons)), **({"unsupported": v.unsupported} if v.unsupported else {})}}
