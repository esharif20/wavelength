"""What the tailoring consumer talks to: Firestore, GCS, the embedder, the latex service and
the truth guard. Each is a small protocol so tests pass in-memory fakes (tests/fakes.py).
"""
from __future__ import annotations

import copy
import datetime as dt
import json as _json
import logging
import os
import random
import time
import uuid
from typing import Protocol

import httpx

import llm as llmmod
from llm import LLM, LLMError

log = logging.getLogger("tailor")



# Fields of a tailoring doc that belong to the cover note: a CV tailoring's full write keeps them.
COVER_FIELDS = ("cover",)

class Store(Protocol):
    def get_profile(self, uid: str) -> dict | None: ...
    def get_tailoring(self, doc_id: str) -> dict | None: ...
    def get_evidence(self, uid: str) -> dict: ...
    def put_tailoring(self, uid: str, doc_id: str, data: dict) -> bool: ...
    def set_application_state(self, doc_id: str, from_states: set[str], to: str) -> None: ...
    def merge_tailoring(self, uid: str, doc_id: str, fields: dict) -> bool: ...
    def update_bullets(self, uid: str, doc_id: str, fn) -> list | None: ...
    def claim_tailoring(self, uid: str, doc_id: str, data: dict, now: dt.datetime,
                        lease: dt.timedelta) -> str: ...
    def reserve(self, day_key: str, cap: int, month_key: str, worst: int, ceiling: int,
                call_id: str) -> str: ...
    def settle(self, month_key: str, call_id: str, actual: int) -> None: ...
    def calls_today(self, day_key: str) -> int: ...
    def take_letter(self, day_key: str, cap: int) -> bool: ...
    def give_back_letter(self, day_key: str) -> None: ...
    def get_research(self, key: str) -> dict | None: ...
    def put_research(self, key: str, data: dict) -> None: ...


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


class MonthlyBudgetExceeded(BudgetExceeded):
    """The month's Gemini spend would pass GEMINI_MONTHLY_MICRO_USD."""


class LettersSpent(BudgetExceeded):
    """Today's letters (COVER_DAILY_LETTERS) are used; `limit` is how many the day allows."""

    def __init__(self, msg: str, limit: int = 0):
        super().__init__(msg)
        self.limit = limit


class CounterBusy(LLMError):
    """The usage counter stayed contended after a few tries. Never a reason to stop a letter: a check
    that cannot reserve is marked not checked, like a spent cap."""


def _contended(e: Exception) -> bool:
    # Firestore reports transaction contention as ABORTED (gRPC) or 409 (REST); both are worth one more try.
    name = type(e).__name__
    return name in ("Aborted", "Conflict") or "ABORTED" in str(getattr(e, "code", "")) or "contention" in str(e)


class Budgeted:
    """Guards every Gemini call with two limits, both fail closed: a daily call count per
    `name` (tailoring and /parse share "gemini"; cover notes have "cover"), and one monthly
    spend ceiling shared by all of them.

    Before the call, one transaction counts the daily call and reserves the call's worst case
    on usage/gemini_month_{YYYY-MM}.micro_usd; it refuses if that would pass the ceiling, so
    concurrent calls can never overshoot it together. After the call the reservation is
    settled to the actual cost from the response's usage metadata. A call that fails, or a
    stream closed before its usage arrived, keeps the worst case: Vertex may have billed it."""

    def __init__(self, llm: LLM, store: Store, cap: int, now=lambda: dt.datetime.now(dt.UTC),
                 name: str = "gemini", ceiling: int | None = None, letters: int | None = None):
        self.llm, self.store, self.cap, self.now, self.name = llm, store, cap, now, name
        self.ceiling = monthly_ceiling() if ceiling is None else ceiling
        self.model = llm.model
        self.uid = ""
        # Cover v3: the owner's unit is a letter (a first draft or a Regenerate), counted once by take_letter.
        # The calls inside one (its stream, research and paragraph checks) then skip the daily call count; the
        # monthly money ceiling still sees every one. `cap` stays as the daily guard on calls outside letters.
        self.letters = cover_letters() if letters is None else letters
        self.in_letter = False

    def for_uid(self, uid: str) -> "Budgeted":
        """The same guard counting the daily cap for one user, so a test account's calls never
        spend the owner's. The monthly ceiling stays shared: it is the money guard."""
        b = copy.copy(self)
        b.uid = uid
        return b

    def worst_case(self, prompt: str, system: str, schema: dict | None, max_output: int) -> int:
        """An upper bound on the call's cost. Gemini tokens are at least one byte, so the
        prompt, system text and schema in UTF-8 bytes bound the input tokens; the output
        (thinking included) is capped by max_output_tokens."""
        n_in = len(prompt.encode()) + len(system.encode())
        if schema is not None:
            n_in += len(_json.dumps(schema).encode())
        return llmmod.cost_micro_usd(self.model, n_in, max_output)

    def _day_key(self, what: str = "") -> str:
        who = f"{self.uid}_" if self.uid else ""
        return f"{self.name}{what}_{who}{self.now().strftime('%Y-%m-%d')}"

    def letter(self) -> "Budgeted":
        """The same guard for the calls of one letter already counted: no daily call count, the money ceiling as ever."""
        b = copy.copy(self)
        b.in_letter = True
        return b

    def take_letter(self):
        """Counts one letter for today, or raises LettersSpent. One small transaction per letter, so the calls of a
        letter no longer fight over the day counter."""
        for i in range(3):
            try:
                if self.store.take_letter(self._day_key("_letters"), self.letters):
                    return
                raise LettersSpent(f"today's {self.letters} letters are used", self.letters)
            except LettersSpent:
                raise
            except Exception as e:
                if not _contended(e) or i == 2:
                    raise CounterBusy("letter counter busy") from None

    def give_back_letter(self):
        """A letter that wrote nothing (the model failed before its first piece) is not one: the count goes back.
        Never raises: a refund that cannot be made leaves the count high, which errs on the side of money."""
        for i in range(3):
            try:
                self.store.give_back_letter(self._day_key("_letters"))
                return
            except Exception as e:
                if not _contended(e) or i == 2:
                    log.warning("letter refund failed: %s", type(e).__name__)
                    return

    def letters_left(self) -> dict:
        """This user's letters left today (a read, for the client and the background rule)."""
        try:
            used = int(self.store.calls_today(self._day_key("_letters")))
        except Exception:  # a hint only: unknown reads as spent, so nothing runs in the background
            used = self.letters
        return {"left": max(0, self.letters - used), "limit": self.letters}

    def left_today(self) -> dict:
        """This user's calls left today under this cap (read, not reserved: a hint for the client)."""
        try:
            used = int(self.store.calls_today(self._day_key()))
        except Exception:  # a hint only: unknown reads as spent, so the client does not prefetch
            used = self.cap
        return {"left": max(0, self.cap - used), "limit": self.cap}

    def _reserve(self, worst: int) -> tuple[str, str]:
        now = self.now()
        call_id = uuid.uuid4().hex
        month = f"gemini_month_{now.strftime('%Y-%m')}"
        day = None if self.in_letter else self._day_key()
        # Five paragraph checks reserve at once (cover-spend, 12:31:31): contention on the shared month doc is tried
        # again, and if it persists the caller sees an LLMError (a check marks "not checked"), never a crash.
        for i in range(3):
            try:
                got = self.store.reserve(day, self.cap, month, worst, self.ceiling, call_id)
                break
            except Exception as e:
                if not _contended(e) or i == 2:
                    raise CounterBusy("usage counter busy") from None
                time.sleep(0.05 * (i + 1) + random.random() * 0.05)
        if got == "month":
            raise MonthlyBudgetExceeded("monthly gemini budget spent")
        if got != "ok":
            raise BudgetExceeded(f"daily {self.name} call budget spent")
        return month, call_id

    def _settle(self, month: str, call_id: str, worst: int, usage: dict):
        actual = worst
        if "in" in usage and "out" in usage:
            actual = llmmod.cost_micro_usd(self.model, usage["in"], usage["out"])
            actual += int(usage.get("queries", 0)) * llmmod.SEARCH_MICRO_USD
        try:
            self.store.settle(month, call_id, actual)
        except Exception as e:  # the worst case stays charged: over-counting is the safe side
            log.warning("gemini usage settle failed: %s", type(e).__name__)

    def _priced(self):
        if self.model not in llmmod.PRICES:
            raise BudgetExceeded(f"no price for model {self.model}")

    def _kw(self, usage: dict) -> dict:
        return {"usage": usage} if getattr(self.llm, "reports_usage", False) else {}

    def json(self, prompt: str, schema: dict, system: str = "") -> dict:
        self._priced()
        worst = self.worst_case(prompt, system, schema,
                                getattr(self.llm, "max_output", llmmod.MAX_OUTPUT_TOKENS))
        month, call_id = self._reserve(worst)
        usage: dict = {}
        try:
            return self.llm.json(prompt, schema, system, **self._kw(usage))
        finally:
            self._settle(month, call_id, worst, usage)

    def research(self, prompt: str, system: str = "") -> dict:
        """A search-grounded call (Cover v2 part 3), counted as one call; its worst case includes the most searches
        it may run, settled to the searches it did."""
        self._priced()
        worst = (self.worst_case(prompt, system, None, llmmod.RESEARCH_MAX_OUTPUT)
                 + llmmod.RESEARCH_MAX_QUERIES * llmmod.SEARCH_MICRO_USD)
        month, call_id = self._reserve(worst)
        usage: dict = {}
        try:
            got = self.llm.research(prompt, system, **self._kw(usage))
            got["usage"] = usage  # settled below; research.py logs the cost
            return got
        finally:
            self._settle(month, call_id, worst, usage)

    def stream(self, prompt: str, system: str = "", max_output: int = 1024):
        # Checked before the generator exists, so a spent cap fails before any output.
        self._priced()
        worst = self.worst_case(prompt, system, None, max_output)
        month, call_id = self._reserve(worst)
        usage: dict = {}
        try:
            it = self.llm.stream(prompt, system, max_output, **self._kw(usage))
        except BaseException:
            self._settle(month, call_id, worst, usage)
            raise

        def gen():
            try:
                yield from it
            finally:
                self._settle(month, call_id, worst, usage)
        return gen()


# A full day at the cap must cost at most £0.10 (README.md has the arithmetic): 14 calls of the
# worst case, 4096 output and 8k input tokens on gemini-3.1-flash-lite, is $0.13 = £0.10.
DEFAULT_DAILY_CALLS = 14


# Cover notes get £0.05 a day ($0.0635): the worst call (8k input, 1024 output) is $0.0039.
DEFAULT_COVER_CALLS = 16


def cover_cap() -> int:
    return int(os.environ.get("COVER_DAILY_CALLS", str(DEFAULT_COVER_CALLS)))


# Cover v3: letters a user may ask for in a day (a first draft or a Regenerate); the owner sets the number.
DEFAULT_COVER_LETTERS = 15


def cover_letters() -> int:
    return int(os.environ.get("COVER_DAILY_LETTERS", str(DEFAULT_COVER_LETTERS)))


# USD 5 (about GBP 4) a month across every Gemini call, cover notes included.
DEFAULT_MONTHLY_MICRO_USD = 5_000_000


def monthly_ceiling() -> int:
    return int(os.environ.get("GEMINI_MONTHLY_MICRO_USD", str(DEFAULT_MONTHLY_MICRO_USD)))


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

    def get_evidence(self, uid):
        """Cover v5: the owner's gap answers (profile_evidence/{uid}), id -> {text, requirement, section, created_at}."""
        s = self.db.collection("profile_evidence").document(uid).get()
        return dict((s.to_dict() or {}).get("answers") or {}) if s.exists else {}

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
            # The cover's fields share this doc and are written by others (the api saves the letter, the cover stream
            # its checks and axes). Live 2026-12-05: a CV tailoring that finished after a cover draft replaced the doc
            # and dropped them (the axes were built again; the letter only survived by being saved later).
            old = ref.get(transaction=t)
            keep = {k: v for k, v in (old.to_dict() or {}).items() if k.startswith(COVER_FIELDS)} if old.exists else {}
            t.set(ref, {**keep, **data})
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

    def update_bullets(self, uid, doc_id, fn):
        """The tailoring's bullets array, read and rewritten by fn in one transaction: two steers that each add or
        update a row (an adopted bullet, backfilled cosines) never drop the other's (review 3777793 #3). Returns the
        bullets written, or None when the doc or profile is gone."""
        prof = self.db.collection("profiles").document(uid)
        ref = self.db.collection("tailorings").document(doc_id)

        @self._fs.transactional
        def txn(t):
            s = prof.get(transaction=t)
            if not s.exists or (s.to_dict() or {}).get("status") == "deleting":
                return None
            cur = ref.get(transaction=t)
            if not cur.exists:
                return None
            bullets = fn([dict(b) for b in (cur.to_dict() or {}).get("bullets") or []])
            t.update(ref, {"bullets": bullets})
            return bullets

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
            # The cover's fields stay (as in put_tailoring): live 2026-12-05 the claim at a CV tailoring's start also
            # replaced the doc and dropped the axes built moments before.
            keep = {k: v for k, v in (prev or {}).items() if k.startswith(COVER_FIELDS)}
            t.set(ref, {**keep, **data, "lease_until": now + lease, "attempts": next_attempt(prev, data)})
            return "ok"

        return txn(self.db.transaction())

    def get_research(self, key):
        s = self.db.collection("company_research").document(key).get()
        return s.to_dict() if s.exists else None

    def put_research(self, key, data):
        self.db.collection("company_research").document(key).set(data)

    def calls_today(self, day_key):
        s = self.db.collection("usage").document(day_key).get()
        return int((s.to_dict() or {}).get("calls", 0)) if s.exists else 0

    def reserve(self, day_key, cap, month_key, worst, ceiling, call_id):
        # day_key None: a call inside a letter already counted (Budgeted.letter), so only the money is reserved.
        day = self.db.collection("usage").document(day_key) if day_key else None
        month = self.db.collection("usage").document(month_key)

        @self._fs.transactional
        def txn(t):
            # Both reads before any write (a Firestore transaction rule); a retried
            # transaction rereads, so the count and the reservation land exactly once.
            d = day.get(transaction=t) if day is not None else None
            m = month.get(transaction=t)
            n = (d.to_dict() or {}).get("calls", 0) if d is not None and d.exists else 0
            spent = (m.to_dict() or {}).get("micro_usd", 0) if m.exists else 0
            if day is not None and n >= cap:
                return "daily"
            if spent + worst > ceiling:
                return "month"
            if day is not None:
                t.set(day, {"calls": n + 1})
            t.set(month, {"micro_usd": spent + worst, "pending": {call_id: worst}}, merge=True)
            return "ok"

        return txn(self.db.transaction())

    def take_letter(self, day_key, cap):
        ref = self.db.collection("usage").document(day_key)

        @self._fs.transactional
        def txn(t):
            s = ref.get(transaction=t)
            n = (s.to_dict() or {}).get("calls", 0) if s.exists else 0
            if n >= cap:
                return False
            t.set(ref, {"calls": n + 1})
            return True

        return txn(self.db.transaction())

    def give_back_letter(self, day_key):
        ref = self.db.collection("usage").document(day_key)

        @self._fs.transactional
        def txn(t):
            s = ref.get(transaction=t)
            n = (s.to_dict() or {}).get("calls", 0) if s.exists else 0
            if n > 0:
                t.set(ref, {"calls": n - 1})

        txn(self.db.transaction())

    def settle(self, month_key, call_id, actual):
        month = self.db.collection("usage").document(month_key)

        @self._fs.transactional
        def txn(t):
            m = month.get(transaction=t)
            doc = (m.to_dict() or {}) if m.exists else {}
            worst = (doc.get("pending") or {}).get(call_id)
            if worst is None:
                return  # already settled: a retry adds nothing
            t.update(month, {"micro_usd": doc.get("micro_usd", 0) - worst + actual,
                             f"pending.{call_id}": self._fs.DELETE_FIELD})

        txn(self.db.transaction())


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
