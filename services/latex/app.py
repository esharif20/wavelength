"""Latex service: POST /compile (tex -> pdf), POST /measure (page count and per-bullet line counts)."""
import logging
import os

from fastapi import FastAPI, Request
from fastapi.exceptions import RequestValidationError
from fastapi.responses import JSONResponse, Response
from pydantic import BaseModel

import guard
import runner
from runner import LatexError


# The "latex" logger's timing lines are INFO; uvicorn configures only its own loggers, so without
# a handler here they would be dropped and the compile times would not reach Cloud Logging.
_log = logging.getLogger("latex")
if not _log.handlers:
    _h = logging.StreamHandler()
    _h.setFormatter(logging.Formatter("%(levelname)s %(name)s %(message)s"))
    _log.addHandler(_h)
    _log.setLevel(logging.INFO)


class CompileRequest(BaseModel):
    tex: str


class MeasureRequest(BaseModel):
    tex: str
    bullet_ids: list[str] = []


def _err(code: str, message: str, status: int) -> JSONResponse:
    return JSONResponse({"code": code, "message": message}, status_code=status)


# JSON escaping can triple a .tex (backslashes double, non-ASCII becomes \\uXXXX), so the body
# cap sits above the 200 KB source limit; guard.check still enforces the exact one.
MAX_BODY_BYTES = 3 * guard.MAX_TEX_BYTES + 64 * 1024


class BodyLimit:
    """Refuses bodies over MAX_BODY_BYTES while they stream in, before anything buffers or parses
    them. Content-Length is checked first; chunked bodies are counted as they arrive."""

    def __init__(self, app):
        self.app = app

    async def __call__(self, scope, receive, send):
        if scope["type"] != "http":
            return await self.app(scope, receive, send)
        for k, v in scope.get("headers", []):
            if k == b"content-length" and v.isdigit() and int(v) > MAX_BODY_BYTES:
                return await _too_large(send)
        seen = 0
        replied = refused = False

        async def limited():
            nonlocal seen, refused
            msg = await receive()
            if msg["type"] == "http.request":
                seen += len(msg.get("body", b""))
                if seen > MAX_BODY_BYTES and not refused:
                    # Answer now, then tell the app the client went away: raising here would
                    # surface as FastAPI's generic 400 for an unreadable body.
                    refused = True
                    if not replied:
                        await _too_large(send)
                    return {"type": "http.disconnect"}
            return msg

        async def guarded_send(msg):
            nonlocal replied
            if refused:
                return  # the 413 already went out
            replied = True
            await send(msg)

        await self.app(scope, limited, guarded_send)


async def _too_large(send):
    body = b'{"code":"too_large","message":"request body is too large"}'
    await send({"type": "http.response.start", "status": 413,
                "headers": [(b"content-type", b"application/json"), (b"content-length", str(len(body)).encode())]})
    await send({"type": "http.response.body", "body": body})


def create_app() -> FastAPI:
    app = FastAPI(title="wavelength-latex")

    @app.exception_handler(LatexError)
    async def _latex(_: Request, e: LatexError):
        r = _err(e.code, e.message, e.status)
        if e.line is not None or e.errors:
            r = JSONResponse({"code": e.code, "message": e.message, "line": e.line, "errors": e.errors},
                             status_code=e.status)
        return r

    @app.exception_handler(RequestValidationError)
    async def _bad_body(_: Request, e: RequestValidationError):
        return _err("invalid", "request body must be JSON with a string 'tex'", 400)

    @app.get("/healthz")
    @app.get("/health")
    def health():
        return {"ok": True}

    def _checked(tex: str) -> None:
        try:
            guard.check(tex)
        except guard.Rejected as e:
            # Point the editor at the first use of a refused command, when the message names one.
            word = str(e).split(" ", 1)[0]
            at = tex.find(word) if word.startswith("\\") else -1
            raise LatexError("invalid", str(e), 400, line=tex[:at].count("\n") + 1 if at >= 0 else None)

    # Sync endpoints run in the threadpool, so a blocked compile never stalls the event loop.
    @app.post("/compile")
    def compile_(req: CompileRequest):
        _checked(req.tex)
        res = runner.run(req.tex)
        return Response(res.pdf, media_type="application/pdf", headers={"X-Compile-Ms": str(res.compile_ms)})

    @app.post("/measure")
    def measure(req: MeasureRequest):
        _checked(req.tex)
        res = runner.run(req.tex, want_lines=True)
        wanted = set(req.bullet_ids)
        return {"pages": res.pages,
                "lines": {k: v for k, v in res.lines.items() if k in wanted},
                "overflow": res.pages > 1}

    return app


app = BodyLimit(create_app())

if __name__ == "__main__":
    import uvicorn
    uvicorn.run(app, host="0.0.0.0", port=int(os.environ.get("PORT", "8006")))
