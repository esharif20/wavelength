"""tailor service (port 8005): POST /parse (CV to profile fields), POST /push/tailor (the
tailor.requests consumer) and POST /render (a tailored CV as a PDF)."""
from __future__ import annotations

import os
import time
import threading
import re
from functools import lru_cache
from typing import Annotated, Literal

import base64
import json
import logging

from fastapi import Depends, FastAPI
from fastapi.responses import JSONResponse, Response, StreamingResponse
from pydantic import BaseModel, Field, StrictBool, StringConstraints, model_validator

import axes as axes_mod
import steer as steer_mod
import cover
import decisions as decisions_mod
import parity
import research
import selectsteer
import letter
import fast as fastmod
import cvparse
import cvprofile
import deps
import tailoring
from llm import LLM, Gemini

log = logging.getLogger("tailor")
# Live 2026-12-04: Cloud Logging showed only warnings (the root logger had no handler, so Python's last resort, at
# WARNING, printed them), and the per-call "cover fast call mode=..." lines the cost split needs never arrived.
if not logging.getLogger().handlers:
    logging.basicConfig(format="%(levelname)s %(name)s: %(message)s")
log.setLevel(logging.INFO)

MAX_TEX_BYTES = 200 * 1024

app = FastAPI()


@lru_cache(maxsize=1)
def _store() -> deps.FirestoreStore:
    return deps.FirestoreStore()


@lru_cache(maxsize=1)
def _gemini() -> LLM:
    # Every Gemini call, /parse included, counts against the daily cap.
    return deps.Budgeted(Gemini(), _store(), deps.daily_cap())


def get_llm() -> LLM:
    return _gemini()


def _fast():
    """The Cerebras gate when its key is set (one per process: its per-minute window is in memory)."""
    return fastmod.from_env(_store())


@lru_cache(maxsize=1)
def _deps() -> tailoring.Deps:
    return tailoring.Deps(store=_store(), blob=deps.GCSBlob(), embedder=deps.HTTPEmbedder(),
                          latex=deps.HTTPLatex(), llm=_gemini(), guard=deps.truth_guard,
                          cover_llm=deps.Budgeted(Gemini(), _store(), deps.cover_cap(), name="cover"),
                          fast=_fast(), decisions=decisions_mod.from_env(_store()))


def get_deps() -> tailoring.Deps:
    return _deps()


def error(status: int, code: str, message: str) -> JSONResponse:
    return JSONResponse(status_code=status, content={"code": code, "message": message})


@app.get("/healthz")
@app.get("/health")
def health():
    return {"ok": True}


@app.get("/warm")
def warm():
    """The Cover tab opened (api POST /cover/warm): build the clients and open the connections a rewrite needs, with
    no model call. The first stream of a fresh process waited 4.3 s for these (cover-budget, 2026-12-04)."""
    t0 = time.monotonic()
    d = get_deps()
    try:
        d.store.calls_today("warm")  # opens the Firestore channel
    except Exception as e:
        log.warning("warm store: %s", type(e).__name__)
    if d.fast is not None:
        d.fast.llm.warm()
    # Cover v6: the embedder scales to zero, and a first axes build on a cold one took 45.2 s (live 2026-12-05). One
    # short embed here starts it while the owner reads the job, before the draft asks for the axes.
    t1 = time.monotonic()
    try:
        d.embedder.embed(["warm"])
    except Exception as e:
        log.warning("warm embedder: %s", type(e).__name__)
    return {"ok": True, "ms": int((time.monotonic() - t0) * 1000), "embed_ms": int((time.monotonic() - t1) * 1000)}


class ResearchIn(BaseModel):
    uid: str
    event_id: str


_EVENT_ID = re.compile(r"[A-Za-z0-9_-]{1,64}")


@app.post("/cover/research")
def cover_research(body: ResearchIn, d: tailoring.Deps = Depends(get_deps)):
    """A job was opened (api POST /cover/{id}/research): search its company now, so the Cover's first word does not
    wait the 3 to 3.5 s the search takes. Answers at once, the search runs behind; it is cached 7 days and counted as
    one cover call, so it starts only while over half of the user's cover calls today are left."""
    if not _EVENT_ID.fullmatch(body.event_id):
        return error(400, "invalid", "bad job id")
    profile = d.store.get_profile(body.uid)
    raw = d.blob.get(f"archive/jobs/{body.event_id}.json")
    if profile is None or profile.get("status") == "deleting" or raw is None:
        return error(404, "not_found", "no profile or job")
    job = json.loads(raw)
    company = letter.company_of(job)
    if not company:
        return {"state": "none"}
    if research.cached(d.store, company) is not None:
        return {"state": "cached"}
    if research.running(company):
        return {"state": "running"}
    du = d.for_uid(body.uid)
    # Background work: only while over half of today's letters are left, and never counted as a letter.
    left = getattr(du.cover_llm, "letters_left", None) or getattr(du.cover_llm, "left_today", None)
    cap = left() if left else None
    if not cap or cap["left"] * 2 <= cap["limit"]:
        return {"state": "cap"}
    threading.Thread(target=research.find, args=(du, company, _one(job.get("title")), letter.place_of(job)),
                     daemon=True).start()
    return {"state": "started"}


def _one(v) -> str:
    return " ".join(str(v or "").split())


class ParseIn(BaseModel):
    tex: str


@app.post("/parse")
def parse(body: ParseIn, llm: LLM = Depends(get_llm)):
    if not body.tex.strip():
        return error(400, "invalid", "tex is empty")
    if len(body.tex.encode()) > MAX_TEX_BYTES:
        return error(400, "invalid", "tex is larger than 200 KB")
    try:
        return cvprofile.parse(body.tex, llm)
    except cvparse.ParseError as e:
        return error(400, "invalid", str(e))


class PushIn(BaseModel):
    message: dict
    deliveryAttempt: int | None = None


@app.post("/push/tailor")
def push_tailor(body: PushIn, d: tailoring.Deps = Depends(get_deps)):
    """Pub/Sub push. 2xx acks; a 500 makes Pub/Sub retry (DLQ after 5 attempts). A malformed
    message is acked: retrying it cannot help."""
    try:
        req = json.loads(base64.b64decode(body.message.get("data") or ""))
        uid, event_id = str(req["uid"]), str(req["event_id"])
        if not uid or not event_id or "/" in uid + event_id:
            raise ValueError
    except (ValueError, KeyError, TypeError):
        log.warning("tailor.requests: malformed message %s", body.message.get("messageId"))
        return {"outcome": "malformed"}
    try:
        outcome = tailoring.handle(d, uid, event_id, body.deliveryAttempt or 1)
    except tailoring.Leased:
        return error(503, "leased", "another delivery of this request is running")
    return {"outcome": outcome}


class RenderIn(BaseModel):
    uid: str
    event_id: str
    # null is read as {}: a Go client marshals a nil map as null (e2e-live P0 #1).
    choices: dict[str, int] | None = None
    # Which of the chosen rung's alternatives, per bullet; absent means the rung's first.
    alts: dict[str, int] | None = None


@app.post("/render")
def render(body: RenderIn, d: tailoring.Deps = Depends(get_deps)):
    try:
        pdf, pages, overflow = tailoring.render(d, body.uid, body.event_id, body.choices or {}, body.alts or {})
    except LookupError:
        return error(404, "not_found", "no ready tailoring for this job")
    except ValueError as e:
        return error(400, "invalid", str(e))
    except deps.LatexError as e:
        return error(422, "invalid", f"the tailored CV did not compile ({e})")
    return Response(pdf, media_type="application/pdf",
                    headers={"X-Pages": str(pages), "X-Overflow-Lines": str(overflow)})


class RenderCVIn(BaseModel):
    uid: str


@app.post("/render-cv")
def render_cv(body: RenderCVIn, d: tailoring.Deps = Depends(get_deps)):
    try:
        pdf, pages = tailoring.render_cv(d, body.uid)
    except LookupError:
        return error(404, "not_found", "no CV uploaded")
    except deps.LatexError as e:
        return error(422, "invalid", f"your CV did not compile ({e})")
    return Response(pdf, media_type="application/pdf", headers={"X-Pages": str(pages)})


class Lead(BaseModel):
    phrase: str = Field(max_length=200)
    keyword: str = Field(max_length=40)
    # Cover feel 2 D: "ad" for a phrase the owner selected in the job ad ("emphasise: <phrase>"), "cv" for a CV
    # evidence line ("draw on: <line>").
    source: Literal["letter", "ad", "cv"] = "letter"


class Control(BaseModel):
    dimension: str = Field(max_length=32)
    value: str = Field(max_length=32)
    strength: Literal["slight", "moderate", "strong"]


class CoverIn(BaseModel):
    uid: str
    event_id: str
    dials: dict[str, float] = {}
    prefix: str = ""
    mode: str = "note"
    after: str = ""
    fresh: bool = False  # Cover v3: a Regenerate; without it a draft from nothing serves the stored letter
    # lean (Cover v3 C2+C3): the paragraph between prefix and after, the axis id and the pull (-1 to 1).
    para: str = ""
    axis: int = -1
    pull: float = 0.0
    # aim (cover v4, the bar #2): the evidence the span (para) is rewritten with: "bullet:<id>" or "fact:<n>".
    evidence: str = ""
    # the bar #7: bullet ids the owner swapped into earlier letters (a first draft leads with them).
    prefer: list[str] = []
    # D1: the outline the owner settled on: one entry per paragraph (requirement, bullet id, fact index or -1).
    plan: list[dict] = []
    # F emphasis: the owner's themes ({span, gist, source, weight, low, high}), at most 6; gist/meter modes.
    themes: list[dict] = []
    # Cover v5: a first draft on Cerebras when today's letters are spent (mode note, no prefix). Never a letter.
    fast: bool = False
    # Cover v7 select: the owner's locked sentences (never rewritten), at most 20.
    locked: list[str] = []
    # Spaceship parity: key phrases and controls for a note continuation (rendered as KEY PHRASES and CONTROLS).
    leads: list[Lead] = Field(default=[], max_length=5)
    controls: list[Control] = Field(default=[], max_length=3)


@app.post("/cover/stream")
def cover_stream(body: CoverIn, d: tailoring.Deps = Depends(get_deps)):
    arrived = time.monotonic()
    if len(body.prefix) > (cover.MAX_LETTER if body.mode in ("restore", "meter", "select") else cover.MAX_PREFIX) or any(not 0 <= v <= 1 for v in body.dials.values()):
        return error(400, "invalid", "dials are 0 to 1 and the note so far is at most 4000 characters")
    if (body.mode not in cover.MODES or len(body.after) > (cover.MAX_LETTER if body.mode == "select" else cover.MAX_PREFIX)
            or len(body.locked) > 20 or any(len(x) > 600 for x in body.locked)
            or (body.mode == "select" and not (body.themes and (body.para.strip() or any(t.get("source") in ("ad", "research") for t in body.themes)))) or len(body.para) > cover.MAX_PREFIX
            or not -1 <= body.pull <= 1 or (body.mode == "restore" and not body.prefix.strip())
            or len(body.evidence) > 160 or (body.mode == "aim" and not (body.para.strip() and body.evidence))
            or (body.mode == "alts" and not body.para.strip())
            or len(body.prefer) > 5 or any(not 0 < len(p) <= 64 for p in body.prefer) or len(body.plan) > 4
            or len(body.themes) > 6 or any(len(str(t.get("span") or "")) > 300 or len(str(t.get("gist") or "")) > 200
                                           or t.get("source") not in cover.THEME_SOURCES for t in body.themes)
            or (body.mode == "gist" and not (body.para.strip() and len(body.para) <= 300))
            or (body.mode == "spokes" and not body.prefix.strip())):
        return error(400, "invalid", "mode is note, prefetch, sentence, restore, variants, prewrite, lean, aim or alts "
                     "(restore needs the text; pull is -1 to 1; aim needs the span and the evidence)")
    try:
        note = cover.Note(d, body.uid, body.event_id, body.dials, body.prefix, mode=body.mode, after=body.after, arrived=arrived,
                          fresh=body.fresh, para=body.para, axis=body.axis, pull=body.pull, evidence=body.evidence,
                          prefer=body.prefer, plan=body.plan, themes=body.themes, fast=body.fast, locked=body.locked,
                          leads=[x.model_dump() for x in body.leads], controls=[x.model_dump() for x in body.controls])
    except LookupError:
        return error(404, "not_found", "no profile or job for this note")
    events = cover.stream(note)
    try:
        # The first event runs the cap check and the model's first token, so a spent cap or a
        # dead model is an HTTP error the api can map, not a half-open stream.
        first = next(events)
    except fastmod.Fallback:
        return error(429, "fast_unavailable", "the fast model's share for today is spent")
    except deps.MonthlyBudgetExceeded:
        return error(429, "budget_exhausted", "this month's model budget is spent")
    except deps.LettersSpent as e:
        return JSONResponse({"code": "letters", "message": "today's letters are used", "limit": e.limit}, status_code=429)
    except deps.BudgetExceeded:
        return error(429, "budget", "the daily cover note budget is spent")
    except deps.LLMError:
        return error(502, "error", "the model is unavailable")
    except StopIteration:
        return error(502, "error", "the model wrote nothing")

    def rest():
        yield first
        yield from events

    return StreamingResponse(rest(), media_type="text/event-stream",
                             headers={"Cache-Control": "no-cache", "X-Accel-Buffering": "no"})


class CheckIn(BaseModel):
    uid: str
    event_id: str
    text: str


@app.post("/cover/check")
def cover_check(body: CheckIn, d: tailoring.Deps = Depends(get_deps)):
    if not body.text.strip() or len(body.text) > cover.MAX_LETTER:
        return error(400, "invalid", f"the letter is 1 to {cover.MAX_LETTER} characters")
    try:
        note = cover.Note(d, body.uid, body.event_id, {}, "")
    except LookupError:
        return error(404, "not_found", "no profile or job for this letter")
    try:
        checks = cover.check_letter(note, body.text)
    except deps.BudgetExceeded:
        return error(429, "budget", "the daily cover note budget is spent")
    except deps.LLMError:
        return error(503, "model_unavailable", "the model is unavailable")
    return {"checks": checks}


class SteerIn(BaseModel):
    uid: str = Field(min_length=1, max_length=128)
    event_id: str = Field(min_length=1, max_length=128)
    bullet_id: str = Field(min_length=1, max_length=128)
    requirement: int = Field(default=0, ge=0, le=64)
    mode: str = Field(default="steer", pattern="^(steer|shorten)$")


@app.post("/tailor/steer")
def tailor_steer(body: SteerIn, d: tailoring.Deps = Depends(get_deps)):
    """Tailor v2: one bullet toward one requirement, or shorter, on the fast model, checked. Off unless TAILOR_FAST=1."""
    try:
        return steer_mod.steer(d, body.uid, body.event_id, body.bullet_id, body.requirement, body.mode)
    except steer_mod.Off:
        return error(404, "off", "live bullet steering is off")
    except LookupError:
        return error(404, "not_found", "no such bullet or requirement")
    except fastmod.Fallback as e:
        # Busy is not failure: only a spent share is a 429 the web reports as "spent for today"; a provider still
        # busy after the in-call retry is a 503 the owner can try again shortly.
        if e.reason == "cap":
            return error(429, "fast_unavailable", "the fast model's share for today is spent")
        return error(503, "model_unavailable", "the fast model is busy; try again in a moment")
    except deps.BudgetExceeded:
        return error(429, "budget", "the daily budget for checks is spent")
    except deps.LLMError:
        return error(503, "model_unavailable", "the model is unavailable")


class LookaheadIn(BaseModel):
    uid: str
    event_id: str
    text: str = Field(max_length=cover.MAX_PREFIX)
    taken: list[Annotated[str, StringConstraints(max_length=64)]] = Field(default=[], max_length=9)
    reveal: StrictBool = False  # the owner's double click on the knob: a watched action, not a prefetch


class FocusIn(BaseModel):
    kind: Literal["tip", "box"]
    text: str = Field(max_length=300)


class LinksIn(BaseModel):
    uid: str
    event_id: str
    text: str = Field(max_length=cover.MAX_PREFIX)
    focus: FocusIn


class RelevanceIn(BaseModel):
    uid: str
    event_id: str
    text: str = Field(default="", max_length=cover.MAX_PREFIX)
    tip: str = Field(max_length=300)
    leads: list[Annotated[str, StringConstraints(max_length=200)]] = Field(max_length=5)


class SentenceIn(BaseModel):
    i: int = Field(ge=0)
    text: str = Field(max_length=400)


class RealizeIn(BaseModel):
    uid: str
    event_id: str
    controls: list[Control] = Field(max_length=3)
    sentences: list[SentenceIn] = Field(max_length=parity.MAX_SENTENCES)
    reqs: bool = False  # also score the job's top requirements (req_hits), in the same call

    @model_validator(mode="after")
    def _distinct(self):
        # Answers are keyed by sentence: a repeated i would collapse them and be paid for twice (both models).
        if len({s.i for s in self.sentences}) != len(self.sentences):
            raise ValueError("each sentence needs its own i")
        return self


@app.post("/cover/lookahead")
def cover_lookahead(body: LookaheadIn, d: tailoring.Deps = Depends(get_deps)):
    """Spaceship parity: the phrases the next words depend on and the menu of 5 dimensions, in one Cerebras call."""
    if not body.text.strip():  # nothing written yet: an empty menu, not an error (live 2026-12-06 a 400 at empty text)
        return {"phrases": [], "dims": []}
    return _parity_with(d, body, lambda n: parity.lookahead(n, body.text, body.taken, body.reveal))


@app.post("/cover/links")
def cover_links(body: LinksIn, d: tailoring.Deps = Depends(get_deps)):
    """Spaceship parity: how strongly each sentence before the focus connects to it (Decisions, bge as fallback)."""
    return _parity_with(d, body, lambda n: parity.links(n, body.text, body.focus.model_dump()))


@app.post("/cover/relevance")
def cover_relevance(body: RelevanceIn, d: tailoring.Deps = Depends(get_deps)):
    """Spaceship parity: how relevant each key phrase's keyword is to the tip sentence."""
    return _parity_with(d, body, lambda n: parity.relevance(n, body.text, body.tip, body.leads))


@app.post("/cover/realize")
def cover_realize(body: RealizeIn, d: tailoring.Deps = Depends(get_deps)):
    """Spaceship parity: whether each sentence delivers each control, in one batched call."""
    return _parity_with(d, body, lambda n: parity.realize(n, [c.model_dump() for c in body.controls],
                                                         [s.model_dump() for s in body.sentences], body.reqs))


def _parity_with(d, body, fn):
    try:
        note = cover.Note(d, body.uid, body.event_id, {}, "")
    except LookupError:
        return error(404, "not_found", "no profile or job for this letter")
    try:
        return fn(note)
    except parity.Unavailable as e:
        if str(e) in ("cap", "rate_limited"):
            return error(429, "fast_unavailable", "the fast model's share for today is spent")
        return error(503, "model_unavailable", "the model is unavailable")


@app.post("/cover/axes")
def cover_axes(body: CheckIn, d: tailoring.Deps = Depends(get_deps)):
    """Cover v3 C2+C3: the job's axes (built once, kept on the tailoring) and where this letter sits on each. The
    embedder only: no model call, so it is not metered."""
    # Cover v4 D1: no text asks for the outline before a letter is written (the same axes, no model call).
    if len(body.text) > cover.MAX_LETTER:
        return error(400, "invalid", f"the letter is at most {cover.MAX_LETTER} characters")
    try:
        note = cover.Note(d, body.uid, body.event_id, {}, "")
    except LookupError:
        return error(404, "not_found", "no profile or job for this letter")
    try:
        if not body.text.strip():
            return axes_mod.outline(note, axes_mod.cached(note))
        ax = axes_mod.cached(note)
        # Cover v6: rough labels (first open) are refined on a later reading, never in the call that built them.
        if ax.get("labels") == "rough" and time.time() - float(ax.get("built_at") or 0) > axes_mod.REFINE_AFTER_S:
            ax = axes_mod.refined(note)
        out = axes_mod.measure(note, ax, body.text)
        # The map is drawn from this reading and its rows are what the owner selects next: warm the select vectors.
        threading.Thread(target=selectsteer.warm, args=(note, body.text), daemon=True).start()
        # Cover v7 map: the strongest "why here" hook from cached research (no call), pinned and selectable to steer.
        hook = research.hooks(note.facts or [], note.reqs or [], 1)
        if hook:
            out["why_here"] = {"text": hook[0]["text"][:300]}
        return out
    except Exception as e:  # the embedder scales to zero and 429s under load: the bars wait, the letter does not
        log.warning("cover axes: %s", type(e).__name__)
        return error(503, "model_unavailable", "the embedder is unavailable")


if __name__ == "__main__":
    import uvicorn

    uvicorn.run(app, host="0.0.0.0", port=int(os.environ.get("PORT", "8005")))
