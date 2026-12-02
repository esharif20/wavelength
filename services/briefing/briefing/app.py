"""HTTP + WebSocket surface of the briefing service (contract: plan.md "Briefing WebSocket").

Browsers can't set headers on a WebSocket, so identity comes from query parameters:
  ?token=<Firebase ID token>   (AUTH_MODE=firebase)
  ?dev_user=<uid>              (AUTH_MODE=dev)
Allowlisted users brief their own subscriptions. Everyone else is a visitor: limited to
SANDBOX_BRIEFINGS_PER_DAY and to deliveries marked sandbox == true.
"""

from __future__ import annotations

import asyncio
import contextlib
import logging
import os
import threading
from dataclasses import dataclass

from fastapi import FastAPI, WebSocket, WebSocketDisconnect

from .engine import Engine
from .guard import GpuGuard, Limits
from .prompt import build_messages, load_fixture
from .store import FirestoreStore, MemoryStore, Store

log = logging.getLogger(__name__)
MAX_TOKENS_CAP = int(os.environ.get("BRIEFING_MAX_TOKENS", "400"))
START_TIMEOUT_S = 30


@dataclass
class Viewer:
    uid: str | None
    allowlisted: bool
    visitor_id: str


class AuthError(Exception):
    pass


def default_store() -> Store:
    if os.environ.get("STORE", "") == "memory":
        return MemoryStore()
    if os.environ.get("FIRESTORE_EMULATOR_HOST") or os.environ.get("K_SERVICE"):
        return FirestoreStore()
    return MemoryStore()


def verify_firebase(token: str) -> str:
    import google.auth.transport.requests
    from google.oauth2 import id_token

    project = os.environ.get("GOOGLE_CLOUD_PROJECT")
    claims = id_token.verify_firebase_token(token, google.auth.transport.requests.Request(), audience=project)
    return claims["sub"]


def create_app(engine: Engine | None = None, store: Store | None = None, limits: Limits | None = None,
               auth_mode: str | None = None, verify=verify_firebase, seed: int | None = None) -> FastAPI:
    state: dict = {"engine": engine}
    store = store or default_store()
    guard = GpuGuard(store, limits or Limits.from_env())
    auth_mode = auth_mode or os.environ.get("AUTH_MODE", "dev")
    streams = asyncio.Semaphore(int(os.environ.get("BRIEFING_MAX_STREAMS", "4")))

    @contextlib.asynccontextmanager
    async def lifespan(app):
        # Load before serving so Cloud Run's startup probe only passes with the model in memory.
        if state["engine"] is None:
            state["engine"] = await asyncio.to_thread(Engine.from_env)
        yield

    app = FastAPI(lifespan=lifespan)

    @app.get("/health")
    @app.get("/healthz")
    async def healthz():
        return {"ok": True}

    def viewer_of(ws: WebSocket) -> Viewer:
        fwd = ws.headers.get("x-forwarded-for", "")
        visitor_id = fwd.split(",")[0].strip() if fwd else (ws.client.host if ws.client else "unknown")
        uid = None
        if auth_mode == "dev" and ws.query_params.get("dev_user"):
            return Viewer(ws.query_params["dev_user"], True, visitor_id)
        token = ws.query_params.get("token")
        if auth_mode == "firebase" and token:
            try:
                uid = verify(token)
            except Exception as e:
                raise AuthError(str(e)) from e
            user = store.get_user(uid) or {}
            return Viewer(uid, bool(user.get("allowlisted")), visitor_id)
        return Viewer(None, False, visitor_id)

    def prompt_for(sub_id: str, viewer: Viewer) -> list[dict]:
        sub_text, deliveries = None, []
        try:
            if viewer.allowlisted:
                sub = store.get_subscription(sub_id)
                if sub is not None:
                    if sub.get("owner_uid") != viewer.uid:
                        raise PermissionError
                    sub_text = sub.get("text")
                deliveries = store.recent_deliveries(sub_id, viewer.uid, 8)
            else:
                deliveries = store.recent_deliveries(sub_id, None, 8)
        except PermissionError:
            raise
        except Exception:
            log.exception("deliveries read failed; using the fixture")
        if not deliveries:
            sub_text, deliveries = load_fixture()
        return build_messages(sub_text, deliveries)

    async def fail(ws: WebSocket, code: str, message: str, text: str | None = None):
        frame = {"type": "error", "code": code, "message": message}
        if text:
            frame["text"] = text
        await ws.send_json(frame)
        await ws.close()

    @app.websocket("/ws")
    async def ws_endpoint(ws: WebSocket):
        await ws.accept()
        try:
            start = await asyncio.wait_for(ws.receive_json(), START_TIMEOUT_S)
        except (asyncio.TimeoutError, ValueError, WebSocketDisconnect):
            with contextlib.suppress(Exception):
                await fail(ws, "invalid", "expected a start message")
            return
        if start.get("type") != "start" or not isinstance(start.get("sub_id"), str):
            return await fail(ws, "invalid", "first message must be {type: start, sub_id, weights, max_tokens}")
        sub_id = start["sub_id"]
        weights = start.get("weights") or {}
        if not isinstance(weights, dict):
            return await fail(ws, "invalid", "weights must be an object")
        max_tokens = max(1, min(int(start.get("max_tokens") or 300), MAX_TOKENS_CAP))

        try:
            viewer = viewer_of(ws)
        except AuthError:
            return await fail(ws, "unauthenticated", "invalid token")

        remaining = await asyncio.to_thread(guard.remaining_s)
        if remaining <= 0:
            cached = await asyncio.to_thread(store.get_cached_briefing, sub_id)
            return await fail(ws, "budget_exhausted", "the GPU budget for today or this month is spent", cached)
        if not viewer.allowlisted and not await asyncio.to_thread(guard.admit_visitor, viewer.visitor_id):
            cached = await asyncio.to_thread(store.get_cached_briefing, sub_id)
            return await fail(ws, "rate_limited", f"visitors get {guard.limits.visitor_per_day} briefings a day", cached)
        try:
            messages = await asyncio.to_thread(prompt_for, sub_id, viewer)
        except PermissionError:
            return await fail(ws, "forbidden", "not your subscription")

        if streams.locked():
            return await fail(ws, "rate_limited", "too many briefings running; try again shortly")
        async with streams:
            await ws.send_json({"type": "budget", "remaining_s": round(remaining, 1)})
            await stream(ws, sub_id, messages, weights, max_tokens, remaining)

    async def stream(ws: WebSocket, sub_id: str, messages, weights: dict, max_tokens: int, remaining: float):
        engine: Engine = state["engine"]
        steering = engine.new_steering()
        steering.set_now(weights)
        loop = asyncio.get_running_loop()
        queue: asyncio.Queue = asyncio.Queue()
        stop = threading.Event()

        def emit(frame: dict):
            loop.call_soon_threadsafe(queue.put_nowait, frame)

        async def read_client():
            try:
                while True:
                    m = await ws.receive_json()
                    if m.get("type") == "weights" and isinstance(m.get("weights"), dict):
                        steering.request(m["weights"])
                    elif m.get("type") == "stop":
                        stop.set()
            except (WebSocketDisconnect, RuntimeError, ValueError):
                stop.set()

        async def produce():
            try:
                return await asyncio.to_thread(engine.run, messages, steering, max_tokens, emit, stop, remaining, seed)
            finally:
                emit({"type": "_end"})

        reader = asyncio.create_task(read_client())
        producer = asyncio.create_task(produce())
        try:
            while True:
                frame = await queue.get()
                if frame["type"] == "_end":
                    break
                with contextlib.suppress(Exception):
                    await ws.send_json(frame)
            result = await producer
        finally:
            reader.cancel()
        await asyncio.to_thread(guard.record, result.wall_s)
        if result.text and result.stopped in ("eos", "max_tokens"):
            await asyncio.to_thread(store.put_cached_briefing, sub_id, result.text, steering.weights)
        left = await asyncio.to_thread(guard.remaining_s)
        with contextlib.suppress(Exception):
            await ws.send_json({"type": "done", "tokens": result.tokens, "tok_per_s": round(result.stats.tok_per_s, 1)})
            await ws.send_json({"type": "budget", "remaining_s": round(left, 1)})
            await ws.close()

    return app
