"""tailor service (port 8005): CV parsing now; the tailoring consumer joins in JR-9."""
from __future__ import annotations

import os
from functools import lru_cache

from fastapi import Depends, FastAPI
from fastapi.responses import JSONResponse
from pydantic import BaseModel

import cvparse
import cvprofile
from llm import LLM, Gemini

MAX_TEX_BYTES = 200 * 1024

app = FastAPI()


@lru_cache(maxsize=1)
def _gemini() -> Gemini:
    return Gemini()


def get_llm() -> LLM:
    return _gemini()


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


if __name__ == "__main__":
    import uvicorn

    uvicorn.run(app, host="0.0.0.0", port=int(os.environ.get("PORT", "8005")))
