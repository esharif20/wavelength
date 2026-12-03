"""Latex service: POST /compile (tex -> pdf), POST /measure (page count and per-bullet line counts)."""
import os

from fastapi import FastAPI, Request
from fastapi.exceptions import RequestValidationError
from fastapi.responses import JSONResponse, Response
from pydantic import BaseModel

import guard
import runner
from runner import LatexError


class CompileRequest(BaseModel):
    tex: str


class MeasureRequest(BaseModel):
    tex: str
    bullet_ids: list[str] = []


def _err(code: str, message: str, status: int) -> JSONResponse:
    return JSONResponse({"code": code, "message": message}, status_code=status)


def create_app() -> FastAPI:
    app = FastAPI(title="wavelength-latex")

    @app.exception_handler(LatexError)
    async def _latex(_: Request, e: LatexError):
        return _err(e.code, e.message, e.status)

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
            raise LatexError("invalid", str(e), 400)

    # Sync endpoints run in the threadpool, so a blocked compile never stalls the event loop.
    @app.post("/compile")
    def compile_(req: CompileRequest):
        _checked(req.tex)
        return Response(runner.run(req.tex).pdf, media_type="application/pdf")

    @app.post("/measure")
    def measure(req: MeasureRequest):
        _checked(req.tex)
        res = runner.run(req.tex, want_lines=True)
        wanted = set(req.bullet_ids)
        return {"pages": res.pages,
                "lines": {k: v for k, v in res.lines.items() if k in wanted},
                "overflow": res.pages > 1}

    return app


app = create_app()

if __name__ == "__main__":
    import uvicorn
    uvicorn.run(app, host="0.0.0.0", port=int(os.environ.get("PORT", "8006")))
