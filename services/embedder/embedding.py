"""Embedding logic with explicit inputs: no Pub/Sub or HTTP here."""
from datetime import datetime, timezone

from cache import VectorCache
from model import MODEL_ID


class PermanentError(Exception):
    """Bad message: retrying cannot help, so the push handler acks it and logs."""


def now_rfc3339() -> str:
    return datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%S.%fZ")


def embed_event(event: dict, model, cache: VectorCache, now=now_rfc3339) -> dict:
    """Returns the Event with vector, embed_model and trace.embedded_at set.
    Idempotent: the same event embeds to the same vector, so redelivery is harmless."""
    for f in ("event_id", "content_hash", "title", "text"):
        if not isinstance(event.get(f), str):
            raise PermanentError(f"missing field {f}")
    vec = cache.get(event["content_hash"])
    if vec is None:
        vec = model.encode([event["title"] + "\n" + event["text"]])[0]
        cache.put(event["content_hash"], vec)
    out = dict(event)
    out["vector"] = [float(x) for x in vec]
    out["embed_model"] = MODEL_ID
    out["trace"] = {**(event.get("trace") or {}), "embedded_at": now()}
    return out
