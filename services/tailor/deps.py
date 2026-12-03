"""What the tailoring consumer talks to: Firestore, GCS, the embedder, the latex service and
the truth guard. Each is a small protocol so tests pass in-memory fakes (tests/fakes.py).
"""
from __future__ import annotations

import datetime as dt
import os
from typing import Protocol

import httpx

from llm import LLM, LLMError


class Store(Protocol):
    def get_profile(self, uid: str) -> dict | None: ...
    def get_tailoring(self, doc_id: str) -> dict | None: ...
    def put_tailoring(self, uid: str, doc_id: str, data: dict) -> bool: ...
    def set_application_state(self, doc_id: str, from_states: set[str], to: str) -> None: ...
    def merge_tailoring(self, uid: str, doc_id: str, fields: dict) -> bool: ...
    def claim_tailoring(self, uid: str, doc_id: str, data: dict, now: dt.datetime,
                        lease: dt.timedelta) -> str: ...
    def take_call(self, key: str, cap: int) -> bool: ...


class Blob(Protocol):
    def get(self, key: str) -> bytes | None: ...


class Embedder(Protocol):
    def embed(self, texts: list[str]) -> list[list[float]]: ...


class Latex(Protocol):
    def measure(self, tex: str, bullet_ids: list[str]) -> dict: ...
    def compile(self, tex: str) -> bytes: ...


class Guard(Protocol):
    def __call__(self, source_bullet: str, rewrite: str, job_text: str) -> dict: ...


def next_attempt(cur: dict | None, data: dict) -> int:
    """Runs of this request so far, plus this one. Counted on the doc because the Pub/Sub
    emulator sends no deliveryAttempt; a different CV or job, or a finished run, starts at 1."""
    same = bool(cur) and cur.get("status") == "pending" and cur.get("cv_hash") == data["cv_hash"] \
        and cur.get("job_hash") == data["job_hash"]
    return int(cur.get("attempts") or 1) + 1 if same else 1


def live_lease(cur: dict | None, data: dict, now: dt.datetime) -> bool:
    """A pending run for the same CV and job whose lease has not expired."""
    return bool(cur) and cur.get("status") == "pending" and cur.get("cv_hash") == data["cv_hash"] \
        and cur.get("job_hash") == data["job_hash"] and cur.get("lease_until") is not None \
        and cur["lease_until"] > now


class LatexError(RuntimeError):
    """The CV did not compile. Carries the latex service's code, never its text."""


class BudgetExceeded(LLMError):
    pass


class Budgeted:
    """Counts every Gemini call against a daily cap (UTC day) before making it, and fails
    closed when the count is spent: the money rule outranks a tailoring or a note. `name`
    keeps separate caps apart (tailoring and /parse share "gemini"; cover notes have "cover")."""

    def __init__(self, llm: LLM, store: Store, cap: int, now=lambda: dt.datetime.now(dt.UTC),
                 name: str = "gemini"):
        self.llm, self.store, self.cap, self.now, self.name = llm, store, cap, now, name
        self.model = llm.model

    def _take(self):
        if not self.store.take_call(f"{self.name}_{self.now().strftime('%Y-%m-%d')}", self.cap):
            raise BudgetExceeded(f"daily {self.name} call budget spent")

    def json(self, prompt: str, schema: dict, system: str = "") -> dict:
        self._take()
        return self.llm.json(prompt, schema, system)

    def stream(self, prompt: str, system: str = "", max_output: int = 1024):
        self._take()  # before the generator exists, so a spent cap fails before any output
        return self.llm.stream(prompt, system, max_output)


# A full day at the cap must cost at most £0.10 (README.md has the arithmetic): 14 calls of the
# worst case, 4096 output and 8k input tokens on gemini-3.1-flash-lite, is $0.13 = £0.10.
DEFAULT_DAILY_CALLS = 14


# Cover notes get £0.05 a day ($0.0635): the worst call (8k input, 1024 output) is $0.0039.
DEFAULT_COVER_CALLS = 16


def cover_cap() -> int:
    return int(os.environ.get("COVER_DAILY_CALLS", str(DEFAULT_COVER_CALLS)))


def daily_cap() -> int:
    return int(os.environ.get("GEMINI_DAILY_CALLS", str(DEFAULT_DAILY_CALLS)))


# --- real implementations


class FirestoreStore:
    def __init__(self, client=None):
        from google.cloud import firestore

        self._fs = firestore
        self.db = client or firestore.Client(project=os.environ.get("GOOGLE_CLOUD_PROJECT"))

    def get_profile(self, uid):
        s = self.db.collection("profiles").document(uid).get()
        return s.to_dict() if s.exists else None

    def get_tailoring(self, doc_id):
        s = self.db.collection("tailorings").document(doc_id).get()
        return s.to_dict() if s.exists else None

    def put_tailoring(self, uid, doc_id, data):
        prof = self.db.collection("profiles").document(uid)
        ref = self.db.collection("tailorings").document(doc_id)

        @self._fs.transactional
        def txn(t):
            # Reading the profile in the same transaction as the write: a DELETE marks the
            # profile "deleting" before it removes tailorings, so the write either lands
            # before the cascade (and is deleted by it) or sees the mark and is dropped.
            s = prof.get(transaction=t)
            if not s.exists or (s.to_dict() or {}).get("status") == "deleting":
                return False
            t.set(ref, data)
            return True

        return txn(self.db.transaction())

    def set_application_state(self, doc_id, from_states, to):
        ref = self.db.collection("applications").document(doc_id)

        @self._fs.transactional
        def txn(t):
            s = ref.get(transaction=t)
            if s.exists and (s.to_dict() or {}).get("state") in from_states:
                t.update(ref, {"state": to, "updated_at": dt.datetime.now(dt.UTC)})

        txn(self.db.transaction())

    def merge_tailoring(self, uid, doc_id, fields):
        prof = self.db.collection("profiles").document(uid)
        ref = self.db.collection("tailorings").document(doc_id)

        @self._fs.transactional
        def txn(t):
            s = prof.get(transaction=t)  # as in put_tailoring: never after a DELETE began
            if not s.exists or (s.to_dict() or {}).get("status") == "deleting":
                return False
            t.set(ref, fields, merge=True)
            return True

        return txn(self.db.transaction())

    def claim_tailoring(self, uid, doc_id, data, now, lease):
        prof = self.db.collection("profiles").document(uid)
        ref = self.db.collection("tailorings").document(doc_id)

        @self._fs.transactional
        def txn(t):
            p = prof.get(transaction=t)
            if not p.exists or (p.to_dict() or {}).get("status") == "deleting":
                return "no_profile"
            cur = ref.get(transaction=t)
            prev = cur.to_dict() if cur.exists else None
            if live_lease(prev, data, now):
                return "leased"
            t.set(ref, {**data, "lease_until": now + lease, "attempts": next_attempt(prev, data)})
            return "ok"

        return txn(self.db.transaction())

    def take_call(self, key, cap):
        ref = self.db.collection("usage").document(key)

        @self._fs.transactional
        def txn(t):
            s = ref.get(transaction=t)
            n = (s.to_dict() or {}).get("calls", 0) if s.exists else 0
            if n >= cap:
                return False
            t.set(ref, {"calls": n + 1})
            return True

        return txn(self.db.transaction())


class GCSBlob:
    def __init__(self, bucket: str | None = None):
        from google.cloud import storage  # honours STORAGE_EMULATOR_HOST locally

        self.bucket = storage.Client(project=os.environ.get("GOOGLE_CLOUD_PROJECT")).bucket(
            bucket or os.environ.get("GCS_BUCKET", "wavelength-local"))

    def get(self, key):
        from google.api_core.exceptions import NotFound

        try:
            return self.bucket.blob(key).download_as_bytes()
        except NotFound:
            return None


def _client(url: str, timeout: float) -> httpx.Client:
    """Cloud Run services are IAM-only, so calls carry an ID token for the target; local
    compose URLs (http://) need none."""
    headers = {}
    if url.startswith("https://"):
        import google.auth.transport.requests
        from google.oauth2 import id_token

        headers["Authorization"] = "Bearer " + id_token.fetch_id_token(
            google.auth.transport.requests.Request(), url)
    return httpx.Client(base_url=url, timeout=timeout, headers=headers)


class HTTPEmbedder:
    def __init__(self, url: str | None = None):
        self.url = url or os.environ.get("EMBEDDER_URL", "http://embedder:8001")

    def embed(self, texts):
        # The embedder scales to zero; a cold start loads the model.
        with _client(self.url, 60) as c:
            r = c.post("/embed", json={"texts": texts})
            r.raise_for_status()
            return r.json()["vectors"]


class HTTPLatex:
    def __init__(self, url: str | None = None):
        self.url = url or os.environ.get("LATEX_URL", "http://latex:8006")

    def _post(self, path, tex, **extra):
        with _client(self.url, 30) as c:
            r = c.post(path, json={"tex": tex, **extra})
        if r.status_code != 200:
            code = r.json().get("code", "error") if "json" in r.headers.get("content-type", "") else "error"
            raise LatexError(code)
        return r

    def measure(self, tex, bullet_ids):
        return self._post("/measure", tex, bullet_ids=bullet_ids).json()

    def compile(self, tex):
        return self._post("/compile", tex).content


def truth_guard(source_bullet: str, rewrite: str, job_text: str) -> dict:
    """The JR-9a truth guard (services/tailor/tailor/guard, lane jobs). Imported per call so the
    service starts without it; a missing guard fails every rewrite, never passes it."""
    try:
        from tailor.guard import check
    except ImportError:
        return {"ok": False, "new_tokens": [], "reasons": ["guard_unavailable"]}
    try:
        r = check(source_bullet, rewrite, job_text)
    except Exception as e:  # e.g. the skills taxonomy missing from the image: refuse, do not retry
        return {"ok": False, "new_tokens": [], "reasons": [f"guard_error:{type(e).__name__}"]}
    return r if isinstance(r, dict) else {"ok": bool(getattr(r, "ok", False)),
                                          "new_tokens": list(getattr(r, "new_tokens", [])),
                                          "reasons": list(getattr(r, "reasons", []))}
