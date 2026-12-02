"""Persistence for the briefing service: deliveries in, usage counters and cached text out.

Collections written here are server-only (the Admin SDK bypasses rules; clients get no access):
  gpu_usage/{day-YYYY-MM-DD | month-YYYY-MM} {seconds}
  briefing_visitors/{YYYY-MM-DD}__{sha256(visitor)[:16]} {count, expires_at}  (no raw IPs stored)
  briefings/{sub_id} and briefings/_last {text, weights, created_at}
"""

from __future__ import annotations

import datetime as dt
from typing import Protocol

LAST = "_last"


def _sort_recent(docs: list[dict], limit: int) -> list[dict]:
    return sorted(docs, key=lambda d: str(d.get("event", {}).get("published_at", "")), reverse=True)[:limit]


class Store(Protocol):
    def get_user(self, uid: str) -> dict | None: ...
    def get_subscription(self, sub_id: str) -> dict | None: ...
    def recent_deliveries(self, sub_id: str, owner_uid: str | None, limit: int) -> list[dict]: ...
    def usage_seconds(self, keys: list[str]) -> list[float]: ...
    def add_usage_seconds(self, keys: list[str], seconds: float) -> None: ...
    def incr_visitor(self, key: str) -> int: ...
    def get_cached_briefing(self, sub_id: str) -> str | None: ...
    def put_cached_briefing(self, sub_id: str, text: str, weights: dict) -> None: ...


class MemoryStore:
    """In-process store for tests and for running without the Firestore emulator."""

    def __init__(self, users=None, subscriptions=None, deliveries=None):
        self.users: dict[str, dict] = dict(users or {})
        self.subscriptions: dict[str, dict] = dict(subscriptions or {})
        self.deliveries: list[dict] = list(deliveries or [])
        self.usage: dict[str, float] = {}
        self.visitors: dict[str, int] = {}
        self.briefings: dict[str, str] = {}

    def get_user(self, uid):
        return self.users.get(uid)

    def get_subscription(self, sub_id):
        return self.subscriptions.get(sub_id)

    def recent_deliveries(self, sub_id, owner_uid, limit):
        out = [d for d in self.deliveries if d.get("sub_id") == sub_id]
        out = [d for d in out if d.get("owner_uid") == owner_uid] if owner_uid else [d for d in out if d.get("sandbox") is True]
        return _sort_recent(out, limit)

    def usage_seconds(self, keys):
        return [self.usage.get(k, 0.0) for k in keys]

    def add_usage_seconds(self, keys, seconds):
        for k in keys:
            self.usage[k] = self.usage.get(k, 0.0) + seconds

    def incr_visitor(self, key):
        self.visitors[key] = self.visitors.get(key, 0) + 1
        return self.visitors[key]

    def get_cached_briefing(self, sub_id):
        return self.briefings.get(sub_id) or self.briefings.get(LAST)

    def put_cached_briefing(self, sub_id, text, weights):
        self.briefings[sub_id] = text
        self.briefings[LAST] = text


class FirestoreStore:
    def __init__(self, client=None):
        from google.cloud import firestore

        self._fs = firestore
        self.db = client or firestore.Client()

    def get_user(self, uid):
        s = self.db.collection("users").document(uid).get()
        return s.to_dict() if s.exists else None

    def get_subscription(self, sub_id):
        s = self.db.collection("subscriptions").document(sub_id).get()
        return s.to_dict() if s.exists else None

    def recent_deliveries(self, sub_id, owner_uid, limit):
        from google.cloud.firestore_v1.base_query import FieldFilter

        q = self.db.collection("deliveries").where(filter=FieldFilter("sub_id", "==", sub_id))
        if owner_uid:
            q = q.where(filter=FieldFilter("owner_uid", "==", owner_uid))
        else:
            q = q.where(filter=FieldFilter("sandbox", "==", True))
        # Equality-only filters need no composite index; sort the small result here.
        return _sort_recent([d.to_dict() for d in q.limit(50).stream()], limit)

    def usage_seconds(self, keys):
        refs = [self.db.collection("gpu_usage").document(k) for k in keys]
        snaps = {s.id: s for s in self.db.get_all(refs)}
        return [float((snaps[k].to_dict() or {}).get("seconds", 0.0)) if k in snaps and snaps[k].exists else 0.0 for k in keys]

    def add_usage_seconds(self, keys, seconds):
        batch = self.db.batch()
        for k in keys:
            batch.set(self.db.collection("gpu_usage").document(k), {"seconds": self._fs.Increment(seconds)}, merge=True)
        batch.commit()

    def incr_visitor(self, key):
        ref = self.db.collection("briefing_visitors").document(key)
        expires = dt.datetime.now(dt.timezone.utc) + dt.timedelta(days=2)
        ref.set({"count": self._fs.Increment(1), "expires_at": expires}, merge=True)
        return int(ref.get().to_dict()["count"])

    def get_cached_briefing(self, sub_id):
        for key in (sub_id, LAST):
            s = self.db.collection("briefings").document(key).get()
            if s.exists and s.to_dict().get("text"):
                return s.to_dict()["text"]
        return None

    def put_cached_briefing(self, sub_id, text, weights):
        doc = {"text": text, "weights": weights, "created_at": dt.datetime.now(dt.timezone.utc)}
        batch = self.db.batch()
        batch.set(self.db.collection("briefings").document(sub_id), doc)
        batch.set(self.db.collection("briefings").document(LAST), doc)
        batch.commit()
