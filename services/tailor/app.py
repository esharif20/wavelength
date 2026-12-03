"""tailor service (port 8005): POST /parse (CV to profile fields), POST /push/tailor (the
tailor.requests consumer) and POST /render (a tailored CV as a PDF)."""
from __future__ import annotations

import os
from functools import lru_cache

import base64
import json
import logging

from fastapi import Depends, FastAPI
from fastapi.responses import JSONResponse, Response
from pydantic import BaseModel

import cvparse
import cvprofile
import deps
import tailoring
from llm import LLM, Gemini

log = logging.getLogger("tailor")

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


@lru_cache(maxsize=1)
def _deps() -> tailoring.Deps:
    return tailoring.Deps(store=_store(), blob=deps.GCSBlob(), embedder=deps.HTTPEmbedder(),
                          latex=deps.HTTPLatex(), llm=_gemini(), guard=deps.truth_guard)


def get_deps() -> tailoring.Deps:
    return _deps()


def error(status: int, code: str, message: str) -> JSONResponse:
    return JSONResponse(status_code=status, content={"code": code, "message": message})


@app.get("/healthz")
@app.get("/health")
def health():
    return {"ok": True}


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
    outcome = tailoring.handle(d, uid, event_id, body.deliveryAttempt or 1)
    return {"outcome": outcome}


class RenderIn(BaseModel):
    uid: str
    event_id: str
    choices: dict[str, int] = {}


@app.post("/render")
def render(body: RenderIn, d: tailoring.Deps = Depends(get_deps)):
    try:
        pdf, pages, overflow = tailoring.render(d, body.uid, body.event_id, body.choices)
    except LookupError:
        return error(404, "not_found", "no ready tailoring for this job")
    except ValueError as e:
        return error(400, "invalid", str(e))
    except deps.LatexError as e:
        return error(422, "invalid", f"the tailored CV did not compile ({e})")
    return Response(pdf, media_type="application/pdf",
                    headers={"X-Pages": str(pages), "X-Overflow-Lines": str(overflow)})


if __name__ == "__main__":
    import uvicorn

    uvicorn.run(app, host="0.0.0.0", port=int(os.environ.get("PORT", "8005")))
