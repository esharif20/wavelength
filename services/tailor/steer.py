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
parked draft instead of writing again. A bullet with no evidence for the requirement (no shared term or skill) gets no
model call at all; cosines a tailoring lacks are computed first, for the web's ranking. A draft refused for added terms,
by the local guard or the claim check, gets one repair round that names them; only after that does it stay unchanged."""
import json
import logging
import os
import re

import fast as fastmod
import letter
import ukenglish
import tailoring
import texedit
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
# The repair round: one more draft after a refusal for added terms, naming them (live 2026-12-06: 0 of 4 chips kept a
# rewrite when the refusal ended the click).
REPAIR_NOTE = "Do not add: {terms}. Reframe only facts already in the bullet."
SHORTEN_SYSTEM = ("You shorten one CV bullet. Use only the facts already in the bullet: no new tools, employers, numbers "
                  "or claims. Keep it one line, at most the given number of characters, in the bullet's own voice. "
                  "Output only the bullet. " + ukenglish.PROMPT_RULE)
DROP_NOTE = ("Your last draft only dropped facts from the bullet; that is a shorter bullet, not a rewrite. Write it "
             "again keeping every fact, led by the one that best matches the requirement, or output the bullet "
             "unchanged.")
# The retry for a draft that came back as the bullet as written although the bullet shares terms with the requirement
# (live 2026-12-06: 4 of 15 chips): the model had judged "nothing bears" when the matching fact sat late in the bullet.
LEAD_NOTE = ("The bullet does speak to the requirement, through: {terms}. Reword it so the part about {terms} comes "
             "first, using only the bullet's own facts.")
LEADS_WITHIN = 5  # words: half or more of the shared terms this early already lead the bullet
MODES = ("steer", "shorten")
TOOLISH = re.compile(r"[+#.]|\d")  # c++, c#, node.js, s3: short tokens that are still skills
STOP = frozenset("""the and for with from that this into over your our you are was were has have had will can may
able using use used work worked working team teams across within strong experience skills skill knowledge good great
excellent ability including such other more most also both each their them they its out not all any per via etc
role roles years year who what when where which while new build built develop developing developed design designed
deliver delivered help helped make made ensure environment environments solution solutions looking ideally following
engineer engineers engineering""".split())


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
    if mode == "steer" and not 0 <= requirement < len(reqs):
        raise LookupError("no such bullet or requirement")
    b = next((x for x in t.get("bullets") or [] if x.get("bullet_id") == bullet_id), None)
    if b is None and mode == "steer":
        b = _adopt(d, uid, did, t, bullet_id)
    if b is None:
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
    covers = _backfill(d, uid, did, t) if mode == "steer" else None
    if covers and bullet_id in covers:
        b = {**b, "ladder": [{**((b.get("ladder") or [{}])[0] or {}), "cover": covers[bullet_id]}]}
    k = kind(reqs[requirement]) if mode == "steer" else "other"
    if k == "background":
        # A degree, years or right to work: met or not by the CV as a whole; no bullet can be re-worded into it.
        return _result(original, original, mode, ok=False, claim_ok=None, reasons=["background"])
    if k == "skill" and not skills_in(original) & skills_in(reqs[requirement]):
        # A skill the bullet never names: never re-word a C++ bullet toward Python.
        return _result(original, original, mode, ok=False, claim_ok=None, reasons=["no_evidence"])
    if mode == "steer" and not evidence(original, reqs[requirement]):
        # Nothing in the bullet bears on the requirement: no model call, and the web asks the gap question instead.
        return {**_result(original, original, mode, ok=False, claim_ok=None, reasons=["no_evidence"]),
                **({"covers": covers} if covers else {})}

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

    pend = (t.get("live_pending") or {}).get(bullet_id) or {}
    if mode == "steer" and pend.get("state") == "drafted" and pend.get("requirement") == requirement and pend.get("text"):
        return _settle(d, uid, did, bullet_id, original, requirement, str(pend["text"]), draft)

    def echoed(x: Version) -> list[str]:
        return [r.split(":", 1)[1] for r in x.reasons if r.startswith("echo:")]

    v = draft()
    # A refused steer is tried once more with what was refused, so one clause the bullet cannot back (or one phrase
    # copied from the requirement) does not cost the owner the whole rewrite. A draft that only cuts facts is tried
    # again the same way (live 2026-12-05: every chip came back refused, then "rewrites" that only truncated).
    if mode == "steer":
        note = ""
        if not v.ok and v.new_tokens:
            note = REPAIR_NOTE.format(terms=", ".join(v.new_tokens[:4]))
        elif not v.ok and echoed(v):
            note = ("Do not copy the requirement's words (" + "; ".join(echoed(v)[:2]) + "). "
                    "Reframe only facts already in the bullet.")
        elif v.ok and drops_only(original, v.text):
            note = DROP_NOTE
        if note:
            v = draft(note)
        if "meta" in v.reasons:  # the model talked about the bullet instead of writing it: it found nothing to change
            v.reasons = ["unchanged"]
        # Returned as written although the bullet shares terms with the requirement: if a shared term already leads,
        # the honest answer is that it already covers it (no call); else one retry names the terms to lead with. Not
        # after a repair round: a click costs two model calls at most.
        if not note and _idle(original, v):
            shared = shared_terms(original, reqs[requirement])
            if shared and _leads(original, shared):
                v.reasons = ["already_covers"]
            elif shared:
                late = [w for w in shared if not _leads(original, [w])] or shared  # name what sits late in the bullet
                v = draft(LEAD_NOTE.format(terms=", ".join(late[:4])))
                if "meta" in v.reasons:
                    v.reasons = ["unchanged"]
        # Nothing honest to change: the bullet repeated, or only cut. Say so; keep nothing.
        if v.ok and (tailoring._one_line(v.text).casefold() == tailoring._one_line(original).casefold()
                     or drops_only(original, v.text)):
            v.reasons.append("unchanged")
        if v.ok:
            d.store.merge_tailoring(uid, did, {"live_pending": {bullet_id: {"text": v.text, "requirement": requirement,
                                                                            "state": "drafted"}}})
            return {**_result(original, v.text, mode, ok=True, claim_ok=None, reasons=[], pending=True),
                    **({"covers": covers} if covers else {})}
    if v.ok:
        d.store.merge_tailoring(uid, did, {"live": {bullet_id: {"text": v.text, "mode": mode, "requirement": requirement}}})
    return _result(original, v.text, mode, ok=v.ok, claim_ok=v.claim_ok, reasons=v.reasons, new_tokens=v.new_tokens,
                   unsupported=v.unsupported)


def _idle(original: str, v: Version) -> bool:
    """The draft is the bullet as written (or the model's refusal to change it)."""
    return "unchanged" in v.reasons or (v.ok and tailoring._one_line(v.text).casefold()
                                         == tailoring._one_line(original).casefold())


def shared_terms(bullet: str, requirement: str) -> list[str]:
    """The bullet's own words (in its order) that the requirement also names, by skill or content stem."""
    rq, rs = _terms(requirement), skills_in(requirement)
    out: list[str] = []
    for w in re.findall(r"[A-Za-z0-9][A-Za-z0-9+#.\-]*[A-Za-z0-9+#]|[A-Za-z0-9]", bullet):
        lw = w.casefold()
        if lw in STOP or len(lw) < 3 and not TOOLISH.search(lw):
            continue
        if (lw[:5] in rq or lw in rq or skills_in(w) & rs) and w not in out:
            out.append(w)
    return out


def _leads(bullet: str, shared: list[str]) -> bool:
    head = {w.casefold() for w in re.findall(r"[A-Za-z0-9][A-Za-z0-9+#.\-]*[A-Za-z0-9+#]|[A-Za-z0-9]", bullet)[:LEADS_WITHIN]}
    return 2 * sum(w.casefold() in head for w in shared) >= len(shared)


def _adopt(d: Deps, uid: str, did: str, t: dict, bullet_id: str) -> dict | None:
    """A CV bullet the tailoring left out, taken in so a chip can steer it (the web offers it when it holds the only
    evidence for the chip). Only the owner's own profile bullet, and only one their cv.tex still carries: its text is
    theirs, so every check grounds the rewrite in their CV. It joins as a plain row (rung 0, the bullet as written,
    with its cosine to each requirement) and no line budget, so /render prints a kept draft like any other."""
    profile = d.store.get_profile(uid) or {}
    pb = next((x for x in profile.get("bullets") or [] if x.get("id") == bullet_id and x.get("text")), None)
    tex = d.blob.get(f"private/{uid}/cv.tex")
    if pb is None or tex is None or bullet_id not in texedit.locate(tex.decode(errors="replace")):
        return None
    reqs = t.get("requirements") or []
    try:
        vecs = d.embedder.embed(list(reqs) + [pb["text"]])
        cover = [round(tailoring._cos(vecs[-1], q), 3) for q in vecs[:-1]]
    except Exception as e:
        log.warning("steer adopt cover: %s", type(e).__name__)
        cover = []
    row = {"bullet_id": bullet_id, "original": pb["text"], "adopted": True, "lines_budget": 0,
           "ladder": [{"text": pb["text"], "why": "your original", "adds_facts": False, "addresses": [],
                       "fit": max(cover, default=0.0), "cover": cover,
                       "guard": {"ok": True, "new_tokens": [], "claim_ok": True, "reasons": []}}]}
    # Appended in a transaction against the doc as it is now, not this call's read: an overlapping adopt keeps its row.
    got = d.store.update_bullets(uid, did, lambda bs: bs if any(b.get("bullet_id") == bullet_id for b in bs) else [*bs, row])
    if got is None:
        return None
    t["bullets"] = got
    return next(b for b in got if b.get("bullet_id") == bullet_id)


def _claim(d: Deps, original: str, v: Version) -> None:
    ok, unsupported = tailoring._claims(d.llm, {"live": (original, v.text)}).get("live", (False, []))
    v.claim_ok, v.unsupported = ok, unsupported
    if not ok:
        v.reasons.append("claim_check")


def _settle(d: Deps, uid: str, did: str, bullet_id: str, original: str, requirement: int, text: str, draft) -> dict:
    """The second call for a shown steer draft: the claim check on Gemini. A pass is kept for /render. A fail gets one
    repair round (a new draft told what not to add, the local guard, the claim check again); the web swaps the shown
    draft for the repaired one, or puts the bullet back with the first refusal's reason. Either way the pending draft is
    spent."""
    v = Version(text=text, why="live", adds_facts=False, addresses=[requirement])
    _claim(d, original, v)
    if not v.ok:
        terms = ", ".join(v.unsupported[:4]) or "anything the bullet does not say"
        r = draft(REPAIR_NOTE.format(terms=terms))
        honest = r.ok and "meta" not in r.reasons and not drops_only(original, r.text) \
            and tailoring._one_line(r.text).casefold() != tailoring._one_line(original).casefold()
        if honest:
            _claim(d, original, r)
            if r.ok:
                v, text = r, r.text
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


def _backfill(d: Deps, uid: str, did: str, t: dict) -> dict[str, list[float]] | None:
    """Each bullet's cosine to every requirement when the tailoring was made before they were kept (or for other
    requirements): computed now on the embedder, stored on the tailoring, and returned so the web can rank with them.
    None when nothing was missing, or the embedder failed (then the cosine stays unknown, never "no evidence")."""
    reqs, bullets = t.get("requirements") or [], [dict(b) for b in t.get("bullets") or []]
    if not reqs or all(len(((b.get("ladder") or [{}])[0] or {}).get("cover") or []) == len(reqs) for b in bullets):
        return None
    try:
        vecs = d.embedder.embed(list(reqs) + [b["original"] for b in bullets])
    except Exception as e:
        log.warning("steer cover backfill: %s", type(e).__name__)
        return None
    qv, out = vecs[:len(reqs)], {}
    for b, v in zip(bullets, vecs[len(reqs):]):
        out[b["bullet_id"]] = [round(tailoring._cos(v, q), 3) for q in qv]

    def put(bs: list[dict]) -> list[dict]:  # in a transaction: rows another steer added meanwhile stay
        for b in bs:
            if b.get("bullet_id") in out and b.get("ladder"):
                b["ladder"] = [{**b["ladder"][0], "cover": out[b["bullet_id"]]}, *b["ladder"][1:]]
        return bs
    d.store.update_bullets(uid, did, put)
    return out


def evidence(bullet: str, requirement: str) -> bool:
    """True when the bullet shares a content term or a skill (or a synonym) with the requirement. A cosine alone is not
    evidence: on bge-small nearly every bullet clears any useful floor (live 2026-12-06, 0.45 let all through), and a
    bullet with nothing in common only comes back unchanged or padded."""
    return bool(_terms(bullet) & _terms(requirement)) or bool(skills_in(bullet) & skills_in(requirement))


# Requirement kinds (web/src/lib/tailorv2.ts kindOf: keep the two in step). A background ask (degree, years, right to
# work, location) is an info chip, never steered. A skill ask steers only bullets that name one of its skills.
BACKGROUND = re.compile(
    r"\b(?:degree|bachelor'?s?|masters?|bsc|msc|beng|meng|phd|doctorate|stem|graduate|graduated|graduating|undergraduate|"
    r"academic|qualifications?|right to work|visa|sponsorship|citizenship|security clearance|relocat\w*|located|location|"
    r"based in|on-?site|commut\w*)\b|\b\d+\s*(?:\+|–|-|to)?\s*\d*\s*\+?\s*years?\b|\byears? of (?:\w+ )?experience\b", re.I)
# canonical skill -> how a CV or a job may name it
SKILLS: dict[str, tuple[str, ...]] = {
    "python": ("python", "pytest", "pandas", "numpy", "django", "flask", "fastapi", "pyspark"),
    "pytorch": ("pytorch", "torch"), "tensorflow": ("tensorflow", "keras"),
    "ml": ("machine learning", "ml", "pytorch", "tensorflow", "scikit-learn", "sklearn", "classifier", "model training"),
    "java": ("java",), "javascript": ("javascript", "node.js", "nodejs"), "typescript": ("typescript",),
    "go": ("golang",), "c++": ("c++", "cpp"), "c#": ("c#", ".net"), "rust": ("rust",), "scala": ("scala",),
    "sql": ("sql", "postgresql", "postgres", "mysql", "sqlite"), "aws": ("aws", "amazon web services"),
    "gcp": ("gcp", "google cloud"), "azure": ("azure",), "kubernetes": ("kubernetes", "k8s"),
    "docker": ("docker", "containerised", "containerized", "containers"), "react": ("react",),
    "spark": ("spark", "pyspark"), "mapreduce": ("mapreduce", "hadoop", "spark"), "hpc": ("hpc", "slurm", "gpu cluster"),
    "kafka": ("kafka",), "redis": ("redis",), "terraform": ("terraform",), "linux": ("linux",), "grpc": ("grpc",),
}
_SKILL_RE = {k: re.compile("|".join(r"(?<![\w+#.])" + re.escape(n) + r"(?![\w+#])" for n in names), re.I)
             for k, names in SKILLS.items()}
_GO = re.compile(r"(?<![\w-])Go(?![\w-])")  # "Go" the language is capitalised; "go" is a verb


def skills_in(text: str) -> set[str]:
    found = {k for k, r in _SKILL_RE.items() if r.search(text)}
    return found | ({"go"} if _GO.search(text) else set())


def kind(requirement: str) -> str:
    if BACKGROUND.search(requirement):
        return "background"
    return "skill" if skills_in(requirement) else "other"
