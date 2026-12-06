"""Cover parity: Gemini Decisions (AI Studio) for the rail, keyword relevance and realisation, behind a meter.

Owner approved on 2026-12-06 (CV text redacted as fast.redact does; the key is the Secret Manager secret
wl-ai-studio-key, env AI_STUDIO_KEY, read here and never sent to the browser). The API is the one upstream
Spaceship calls: POST /v1beta/decisions with questions of type score or noul, answers by key and usage.total_tokens.

Money: tokens x an assumed price (DECISIONS_MICRO_USD_PER_MTOKEN, 300000 = USD 0.30 per million, until the real price
is known) against DECISIONS_MONTHLY_MICRO_USD (500000 by default), through the same reserve and settle transaction as
fast.Gate. A user's day may spend DECISIONS_USER_DAILY_SHARE of it. Every refusal or error is a fast.Fallback, which the
caller answers with the bge embedder (influence, relevance) or Cerebras (realisation): never an error for the owner.
"""
from __future__ import annotations

import datetime as dt
import logging
import math
import os
import threading
import uuid

from fast import Fallback
from llm import LLMError

log = logging.getLogger("tailor.decisions")

URL = "https://generativelanguage.googleapis.com/v1beta/decisions"
MODEL = "gemini-decision-1"
OUT_TOKENS_PER_QUESTION = 40  # an answer carries probabilities and a legend: an upper bound for the reservation


class Refused(LLMError):
    """The API answered with an error status: it did not run the questions, so nothing is billed. Any other failure (a
    timeout, a dropped connection, an unreadable 200) may have been billed, and the meter charges the reserved worst
    case for it."""


class Decisions:
    """The Decisions API over httpx. ask() returns (answers, total_tokens); total_tokens is None when the reply carries
    no usage."""

    def __init__(self, key: str, url: str = URL, timeout: float = 6.0):
        self.key, self.url, self.timeout = key, url, timeout
        self._client = None

    def _http(self):
        import httpx
        if self._client is None:
            self._client = httpx.Client(timeout=httpx.Timeout(self.timeout, connect=2.0))
        return self._client

    def ask(self, text: str, questions: dict) -> tuple[dict, int | None]:
        try:
            r = self._http().post(self.url, headers={"x-goog-api-key": self.key},
                                  json={"model": MODEL, "input": text, "questions": questions})
        except Exception as e:
            raise LLMError(f"decisions request failed: {type(e).__name__}") from None
        if r.status_code != 200:
            raise Refused(f"decisions {r.status_code}")  # never the body: it may echo the input
        try:
            body = r.json()
            tokens = (body.get("usage") or {}).get("total_tokens")
            return dict(body.get("answers") or {}), int(tokens) if tokens else None
        except (ValueError, TypeError):
            raise LLMError("decisions answer unreadable") from None


class Meter:
    """Decisions behind its caps. ask() raises Fallback when it must not be used or failed."""

    def __init__(self, client, store, monthly_micro_usd: int = 500_000, user_share: float = 0.115,
                 micro_per_mtoken: float = 300_000.0, now=lambda: dt.datetime.now(dt.UTC)):
        self.client, self.store, self.monthly, self.user_share = client, store, monthly_micro_usd, user_share
        self.price, self.now = micro_per_mtoken / 1_000_000, now
        self._spent: dict[tuple[str, str], bool] = {}
        self._lock = threading.Lock()

    def _micro(self, tokens: int) -> int:
        return math.ceil(tokens * self.price)

    def ask(self, uid: str, text: str, questions: dict) -> dict:
        tokens_in = len(text.encode()) // 3 + 1 + sum(len(str(q).encode()) // 3 + 1 for q in questions.values())
        worst = self._micro(tokens_in + OUT_TOKENS_PER_QUESTION * len(questions))
        now = self.now()
        day, call_id = now.strftime("%Y-%m-%d"), uuid.uuid4().hex
        user_key, month_key = f"decisions_user_{day}_{uid}", f"decisions_month_{now.strftime('%Y-%m')}"
        scopes = [(f"user:{uid}", day)] if uid else []
        scopes.append(("month", now.strftime("%Y-%m")))
        if any(self._spent.get(s) for s in scopes):
            raise Fallback("cap")  # found spent earlier this period: no store round trip
        held: list[str] = []
        try:
            if uid:
                if self.store.reserve(None, 0, user_key, worst, int(self.monthly * self.user_share), call_id) != "ok":
                    self._mark(scopes[0])
                    raise Fallback("cap")
                held.append(user_key)
            if self.store.reserve(None, 0, month_key, worst, self.monthly, call_id) != "ok":
                self._mark(scopes[-1])
                raise Fallback("cap")
            held.append(month_key)
        except Fallback:
            self._settle(held, call_id, 0)
            raise
        except Exception as e:
            log.warning("decisions reserve: %s", type(e).__name__)
            self._settle(held, call_id, 0)
            raise Fallback("error") from None
        try:
            answers, tokens = self.client.ask(text, questions)
        except Refused as e:  # an error status: the questions did not run
            log.warning("cover decisions: %s", e)
            self._settle(held, call_id, 0)
            raise Fallback("error") from None
        except Exception as e:  # a timeout or an unreadable answer may still be billed: keep the worst case charged
            log.warning("cover decisions: %s", type(e).__name__)
            self._settle(held, call_id, worst)
            raise Fallback("error") from None
        # No usage in the reply: charge the worst case, never 0 (a missing count must not make calls free).
        actual = worst if tokens is None else self._micro(tokens)
        self._settle(held, call_id, actual)
        log.info("cover decisions questions=%d total_tokens=%s micro_usd=%d", len(questions), tokens, actual)
        return answers

    def _mark(self, scope):
        with self._lock:
            if len(self._spent) > 10000:
                self._spent.clear()
            self._spent[scope] = True

    def _settle(self, held, call_id, actual):
        for key in held:
            try:
                self.store.settle(key, call_id, actual)
            except Exception as e:  # the worst case stays charged: the safe side
                log.warning("decisions settle: %s", type(e).__name__)


def from_env(store, environ=os.environ) -> Meter | None:
    key = environ.get("AI_STUDIO_KEY", "")
    if not key:
        return None
    return Meter(Decisions(key), store,
                 monthly_micro_usd=int(environ.get("DECISIONS_MONTHLY_MICRO_USD", "500000")),
                 user_share=float(environ.get("DECISIONS_USER_DAILY_SHARE", "0.115")),
                 micro_per_mtoken=float(environ.get("DECISIONS_MICRO_USD_PER_MTOKEN", "300000")))
