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

import fast as fastmod
import letter
import ukenglish
import tailoring
from tailoring import Deps, Version, doc_id

log = logging.getLogger(__name__)

STEER_TOKENS = 160  # one bullet of up to ~60 words, with room
SYSTEM = ("You rewrite one CV bullet so it speaks more directly to one job requirement. Use only the facts already in "
          "the bullet: no new tools, employers, numbers or claims. Keep it one line, about the same length, in the "
          "bullet's own voice. Output only the bullet. " + ukenglish.PROMPT_RULE)
SHORTEN_SYSTEM = ("You shorten one CV bullet. Use only the facts already in the bullet: no new tools, employers, numbers "
                  "or claims. Keep it one line, at most the given number of characters, in the bullet's own voice. "
                  "Output only the bullet. " + ukenglish.PROMPT_RULE)
MODES = ("steer", "shorten")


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
    text = ukenglish.uk(tailoring._one_line("".join(d.fast.stream(fastmod.redact(prompt, c), fastmod.redact(system, c),
                                                     STEER_TOKENS, uid=uid, priority="live"))))
    addr = [requirement] if mode == "steer" else []
    v = Version(text=text, why="live", adds_facts=False, addresses=addr)
    tailoring._check(d, original, v, "\n".join(reqs))
    if v.ok:
        ok, unsupported = tailoring._claims(d.llm, {"live": (original, v.text)}).get("live", (False, []))
        v.claim_ok, v.unsupported = ok, unsupported
        if not ok:
            v.reasons.append("claim_check")
    if v.ok:
        d.store.merge_tailoring(uid, did, {"live": {bullet_id: {"text": v.text, "mode": mode, "requirement": requirement}}})
    return {"text": v.text if v.ok else original, "mode": mode, "draft": v.text, "provider": "cerebras",
            "guard": {"ok": v.ok, "new_tokens": v.new_tokens, "claim_ok": v.claim_ok,
                      "reasons": list(dict.fromkeys(v.reasons)), **({"unsupported": v.unsupported} if v.unsupported else {})}}
