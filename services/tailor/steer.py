"""Tailor v2: one bullet rewritten live toward one requirement, on the fast model (Cerebras), behind TAILOR_FAST.

Off by default (TAILOR_FAST=0): the owner has not yet said yes to Cerebras for tailoring. With it on, the bullet goes
through fast.Gate with the same redaction as cover rewrites and inside the same money share; the local guard runs on
the draft at once, and the claim check runs on Gemini (the fast model never marks its own work). A Cerebras rewrite
never takes a letter. Nothing here is stored: the editor shows it as a draft row and Accept is blocked until both
checks pass."""
import json
import logging
import os

import fast as fastmod
import letter
import tailoring
from tailoring import Deps, Version, doc_id

log = logging.getLogger(__name__)

STEER_TOKENS = 160  # one bullet of up to ~60 words, with room
SYSTEM = ("You rewrite one CV bullet so it speaks more directly to one job requirement. Use only the facts already in "
          "the bullet: no new tools, employers, numbers or claims. Keep it one line, about the same length, in the "
          "bullet's own voice. Output only the bullet.")


class Off(Exception):
    """TAILOR_FAST is not on, or there is no fast model: the editor keeps to the written ladder."""


def enabled() -> bool:
    return os.environ.get("TAILOR_FAST", "0") == "1"


def steer(d: Deps, uid: str, event_id: str, bullet_id: str, requirement: int) -> dict:
    if not enabled() or getattr(d, "fast", None) is None:
        raise Off()
    t = d.store.get_tailoring(doc_id(uid, event_id)) or {}
    reqs = t.get("requirements") or []
    b = next((x for x in t.get("bullets") or [] if x.get("bullet_id") == bullet_id), None)
    if b is None or not 0 <= requirement < len(reqs):
        raise LookupError("no such bullet or requirement")
    original = b["original"]
    tex = (d.blob.get(f"private/{uid}/cv.tex") or b"").decode(errors="replace")
    c = letter.contact(tex)
    prompt = ("Bullet and requirement (JSON):\n"
              + json.dumps({"bullet": original, "requirement": reqs[requirement]}, ensure_ascii=False))
    text = tailoring._one_line("".join(d.fast.stream(fastmod.redact(prompt, c), fastmod.redact(SYSTEM, c),
                                                     STEER_TOKENS, uid=uid, priority="live")))
    v = Version(text=text, why="live", adds_facts=False, addresses=[requirement])
    tailoring._check(d, original, v, "\n".join(reqs))
    if v.ok:
        ok, unsupported = tailoring._claims(d.llm, {"live": (original, v.text)}).get("live", (False, []))
        v.claim_ok, v.unsupported = ok, unsupported
        if not ok:
            v.reasons.append("claim_check")
    return {"text": v.text if v.ok else original, "draft": v.text, "provider": "cerebras",
            "guard": {"ok": v.ok, "new_tokens": v.new_tokens, "claim_ok": v.claim_ok,
                      "reasons": list(dict.fromkeys(v.reasons)), **({"unsupported": v.unsupported} if v.unsupported else {})}}
