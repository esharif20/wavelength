"""Embedder service: POST /embed (sync, used by api), POST /push (events.raw -> events.embedded)."""
import base64
import json
import logging
import os
from pathlib import Path

from fastapi import FastAPI, HTTPException, Request
from fastapi.responses import JSONResponse
from pydantic import BaseModel

from cache import VectorCache, seed_from_snapshot
from embedding import PermanentError, embed_event
from model import DIM, MODEL_ID

log = logging.getLogger("embedder")
MAX_TEXTS = 256


class EmbedRequest(BaseModel):
    texts: list[str]


def create_app(model=None, publisher=None, cache: VectorCache | None = None, snapshot_dir: str | None = None) -> FastAPI:
    """Dependencies are injectable; defaults load bge-small lazily and publish to Pub/Sub."""
    app = FastAPI(title="wavelength-embedder")
    cache = cache if cache is not None else VectorCache()
    state = {"model": model, "publisher": publisher}
    sd = snapshot_dir if snapshot_dir is not None else os.environ.get("SNAPSHOT_DIR", "/snapshot")
    seeded = seed_from_snapshot(cache, Path(sd))
    log.info("cache seeded with %d snapshot vectors", seeded)

    def get_model():
        if state["model"] is None:
            from model import Model
            state["model"] = Model()
        return state["model"]

    def get_publisher():
        if state["publisher"] is None:
            from publisher import PubSubPublisher
            state["publisher"] = PubSubPublisher()
        return state["publisher"]

    @app.get("/health")
    @app.get("/healthz")
    def healthz():
        return {"ok": True}

    @app.post("/embed")
    def embed(req: EmbedRequest):
        if not req.texts or len(req.texts) > MAX_TEXTS:
            raise HTTPException(400, {"code": "invalid", "message": f"texts must have 1..{MAX_TEXTS} items"})
        vecs = get_model().encode(req.texts)
        return {"model": MODEL_ID, "dim": DIM, "vectors": [[float(x) for x in v] for v in vecs]}

    @app.post("/push")
    async def push(request: Request):
        try:
            body = await request.json()
            event = json.loads(base64.b64decode(body["message"]["data"]))
            out = embed_event(event, get_model(), cache)
        except (PermanentError, KeyError, ValueError, TypeError) as e:
            # Malformed message: ack so it is not retried forever.
            log.warning("dropping bad push message: %s", e)
            return JSONResponse({"ok": False, "dropped": str(e)}, status_code=200)
        try:
            get_publisher().publish(out)
        except Exception:
            log.exception("publish to events.embedded failed")
            return JSONResponse({"ok": False}, status_code=503)  # transient: Pub/Sub retries
        return {"ok": True}

    app.state.cache = cache
    return app


def main() -> None:
    import uvicorn
    from model import Model
    # Load the model before the port opens: Cloud Run's startup CPU boost then covers the slow torch import, and no request
    # waits on it. Loaded lazily, concurrent first requests each built their own copy on one CPU (33-44 s, 2026-12-05).
    model = Model()
    model.encode(["warm"])
    uvicorn.run(create_app(model=model), host="0.0.0.0", port=int(os.environ.get("PORT", "8001")))


if __name__ == "__main__":
    main()
