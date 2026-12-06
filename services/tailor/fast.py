"""Cover v2 part 4: a fast model for live rewrites, behind limits, with the CV redacted first.

The owner approved CV text going to Cerebras for live rewrites (the text written again past the knob). The first
draft, prefetches and every claim check stay on Gemini. The provider is any OpenAI-compatible chat API; the model is
config (CEREBRAS_MODEL), so a swap is a redeploy, not code.

Before any call the prompt is redacted: the owner's name, email, phone and links (known from the CV header), any other
email, phone number, URL, street address or UK postcode. The letter's header is made locally (letter.frame), so
nothing needs putting back.

Limits, all fail closed to Gemini Flash-Lite. Money binds, not rate (the owner's Cerebras console and the response
headers, 2026-12-04: 450 requests and 150k uncached tokens a minute; about USD 0.002 a call, prepaid, no auto-recharge):
- FAST_MONTHLY_MICRO_USD (the one cap: USD 1.00 by default, set by the owner on 2026-12-04; Cerebras is ~USD 0.006 of a letter) counted as the response's token usage x price, through the
  same reserve and settle transaction as the Gemini budget (usage/cerebras_month_*);
- each user's day may spend FAST_USER_DAILY_SHARE of it (0.115: about USD 0.12; usage/cerebras_user_*), so one user cannot drain it;
- priority: a live rewrite may spend to the cap, the scrubber to 85% of it and a pre-write to 60%, so speculative
  calls stop first;
- rate: the x-ratelimit-* headers of the last response (remaining requests and tokens this minute), CEREBRAS_RPM
  (60) as a ceiling when there are none, and at most CEREBRAS_PER_SECOND (5) a second. A 429 is counted and logged as
  rate-limited. FAST_DAILY_CALLS stays as a backstop on calls.

A live call may wait (stream(wait=True), the tailor's chip steer): busy is not failure. It queues for a per-second slot
(at most QUEUE waiting per process, at most 2 s) and, on a 429, waits Retry-After (when at most RETRY_CAP
seconds) or 0.8 to 1.5 s with jitter, then tries once more (live 2026-12-06: two steers got 429 right after the
share reset, from back-to-back clicks, not the day share).
"""
from __future__ import annotations

import collections
import datetime as dt
import json
import logging
import math
import os
import random
import re
import threading
import time
import uuid
from typing import Iterator

from llm import LLMError

log = logging.getLogger("tailor.fast")

# micro-USD per token (= USD per 1M tokens): (input, output). Cerebras pricing page, read 2026-12-03.
PRICES: dict[str, tuple[float, float]] = {
    "qwen-3.8-27b": (0.99, 1.49),
    "gpt-oss-120b": (0.35, 0.75),
}
DEFAULT_MODEL = "qwen-3.8-27b"
DEFAULT_BASE = "https://api.cerebras.ai/v1"


class RateLimited(LLMError):
    pass


class Fallback(Exception):
    """The fast model is not used for this call; `reason` says why (cap, rate_limited, error)."""

    def __init__(self, reason: str):
        super().__init__(reason)
        self.reason = reason


# --- redaction

_EMAIL = re.compile(r"[\w.+-]+@[\w-]+(?:\.[\w-]+)+")
_URL = re.compile(r"\b(?:https?://|www\.)\S+|\b(?:github\.com|gitlab\.com|linkedin\.com|x\.com|twitter\.com)/\S*", re.I)
_PHONE = re.compile(r"(?<![\w.,])\+?\(?\d[\d ()-]{7,16}\d(?!\w|[.,]\d)")
_POSTCODE = re.compile(r"\b[A-Z]{1,2}\d[A-Z\d]? ?\d[A-Z]{2}\b")
_STREET = re.compile(r"\b\d{1,4}[A-Za-z]? [A-Z][a-z]+(?: [A-Z][a-z]+)? (?:Street|St|Road|Rd|Avenue|Ave|Lane|Ln|Close|Drive|Dr|"
                     r"Way|Place|Pl|Square|Sq|Court|Ct|Gardens|Crescent|Terrace|Row|Hill|Park|Mews)\b\.?")


def redact(text: str, contact: dict) -> str:
    """The text with contact details and addresses replaced by [brackets]."""
    out = text
    for key, tag in (("email", "[email]"), ("phone", "[phone]")):
        v = str(contact.get(key) or "").strip()
        if v:
            out = out.replace(v, tag)
    for link in contact.get("links") or []:
        if link:
            out = re.sub(r"(?:https?://)?(?:www\.)?" + re.escape(link) + r"\S*", "[link]", out)
    name = str(contact.get("name") or "").strip()
    if name:
        out = re.sub(re.escape(name), "[name]", out, flags=re.I)
        for part in name.split():
            if len(part) >= 3:
                out = re.sub(r"\b" + re.escape(part) + r"\b", "[name]", out)
    out = _EMAIL.sub("[email]", out)
    out = _URL.sub("[link]", out)
    out = _STREET.sub("[address]", out)
    out = _POSTCODE.sub("[postcode]", out)

    def phone(m: re.Match) -> str:
        return "[phone]" if len(re.sub(r"\D", "", m.group(0))) >= 9 else m.group(0)
    return _PHONE.sub(phone, out)


# --- the provider


class Cerebras:
    """OpenAI-compatible streaming chat completions (Cerebras by default)."""
    reports_usage = True

    def __init__(self, key: str | None = None, model: str | None = None, base: str | None = None,
                 effort: str | None = None, environ=os.environ, timeout: float = 30.0):
        self.key = key or environ.get("CEREBRAS_API_KEY", "")
        self.model = model or environ.get("CEREBRAS_MODEL", DEFAULT_MODEL)
        self.base = (base or environ.get("CEREBRAS_BASE_URL", DEFAULT_BASE)).rstrip("/")
        # The bake-off's choice: no reasoning, so the first word is not held up (gpt-oss takes "low" at least).
        self.effort = effort or environ.get("CEREBRAS_REASONING_EFFORT", "none" if self.model.startswith("qwen") else "low")
        self.timeout = timeout
        self._client = None  # one connection pool per process: no TLS handshake per rewrite

    def _http(self):
        import httpx
        if self._client is None:
            # Short connect and first-byte limits: a stuck Cerebras call must hand over to Gemini quickly, not hang.
            self._client = httpx.Client(timeout=httpx.Timeout(self.timeout, connect=2.0, read=4.0))
        return self._client

    def warm(self):
        """Opens the pooled connection (TLS included) with a free models list: no tokens, nothing billed."""
        try:
            self._http().get(f"{self.base}/models", headers={"Authorization": f"Bearer {self.key}"}).close()
        except Exception as e:
            log.warning("cerebras warm: %s", type(e).__name__)

    def stream(self, prompt: str, system: str = "", max_output: int = 1024, usage: dict | None = None,
               temperature: float = 0.7) -> Iterator[str]:
        """Opens the request here, so a 429 or a refusal raises before any text; then yields text pieces."""
        body = {"model": self.model, "stream": True, "max_completion_tokens": max_output, "temperature": temperature,
                "reasoning_effort": self.effort, "stream_options": {"include_usage": True},
                "messages": ([{"role": "system", "content": system}] if system else []) + [{"role": "user", "content": prompt}]}
        client = self._http()
        try:
            req = client.build_request("POST", f"{self.base}/chat/completions", json=body,
                                       headers={"Authorization": f"Bearer {self.key}"})
            resp = client.send(req, stream=True)
        except Exception as e:
            raise LLMError(f"cerebras request failed: {type(e).__name__}") from None
        if usage is not None:
            usage["limits"] = limits_of(resp.headers)
        if resp.status_code == 429:
            retry = resp.headers.get("retry-after", "")
            resp.close()
            raise RateLimited(f"cerebras 429 retry-after={retry[:8]}")
        if resp.status_code != 200:
            resp.close()
            # Never the body: it may echo the prompt.
            raise LLMError(f"cerebras {resp.status_code}")

        def gen():
            try:
                for line in resp.iter_lines():
                    if not line.startswith("data:"):
                        continue
                    data = line[5:].strip()
                    if data == "[DONE]":
                        break
                    try:
                        msg = json.loads(data)
                    except ValueError:
                        continue
                    u = msg.get("usage")
                    if u and usage is not None:
                        usage.update({"in": int(u.get("prompt_tokens") or 0), "out": int(u.get("completion_tokens") or 0),
                                      "cached": int((u.get("prompt_tokens_details") or {}).get("cached_tokens") or 0)})
                    for ch in msg.get("choices") or []:
                        piece = (ch.get("delta") or {}).get("content")
                        if piece:
                            yield piece
            except LLMError:
                raise
            except Exception as e:
                raise LLMError(f"cerebras stream failed: {type(e).__name__}") from None
            finally:
                resp.close()
        return gen()


def limits_of(headers) -> dict:
    """The x-ratelimit-* headers as numbers: {"remaining-requests-minute": 449, "limit-tokens-day": ...}."""
    out = {}
    for k, v in headers.items():
        k = k.lower()
        if k.startswith("x-ratelimit-"):
            try:
                out[k[len("x-ratelimit-"):]] = int(float(v))
            except ValueError:
                pass
    return out


def cost_micro_usd(model: str, tokens_in: int, tokens_out: int) -> int:
    p_in, p_out = PRICES[model]
    return math.ceil(tokens_in * p_in + tokens_out * p_out)


QUEUE = 8  # live calls waiting for a per-second slot in one process; more than this are refused
RETRY_CAP = 3.0
RESERVE_TRIES = 4  # a usage transaction that aborts on contention is tried again, with jitter  # seconds: a longer Retry-After is not waited out inside a request


# Cover v4 E2: endings and pre-writes are speculative, so they run only while over half the share is left.
PRIORITY = {"live": 1.0, "scrub": 0.5, "pre": 0.5}  # the share of each cap a call of this kind may spend to


class Gate:
    """The fast model behind its limits. stream() raises Fallback when it must not be used."""

    def __init__(self, llm, store, daily: int = 2000, monthly_micro_usd: int = 1_000_000, rpm: int = 60,
                 per_second: int = 5, user_share: float = 0.115, now=lambda: dt.datetime.now(dt.UTC), clock=time.monotonic,
                 sleep=time.sleep, jitter=lambda: random.uniform(0.8, 1.5)):
        self.llm, self.store, self.daily, self.monthly, self.rpm, self.now = llm, store, daily, monthly_micro_usd, rpm, now
        self.per_second, self.user_share, self.clock = per_second, user_share, clock
        self.sleep, self.jitter = sleep, jitter
        self._waiting = 0
        self.model = llm.model
        self.rate_limited = 0  # 429s and rate refusals since start (logged with each)
        self._window: collections.deque[float] = collections.deque()
        self._lock = threading.Lock()
        # The last response's x-ratelimit-* headers and when they were read; the minute they describe ends 60 s later.
        self.limits: dict = {}
        self._limits_at = -1e9
        self._blocked_until = -1e9
        # Caps found spent, remembered for their period so a refusal costs no Firestore round trip next time:
        # (scope, period) -> the largest share refused (any call at that share or less is refused too).
        self._spent: dict[tuple[str, str], float] = {}

    def _limited(self, why: str):
        self.rate_limited += 1
        log.warning("cover fast rate-limited (%s), %d since start", why, self.rate_limited)
        raise Fallback("rate_limited")

    def _fresh_limits(self, t: float) -> dict:
        return self.limits if t - self._limits_at < 60 else {}

    def spare(self) -> int:
        """Calls that may start this minute: the provider's remaining requests when its headers are fresh, else the
        ceiling's, and none while blocked (the scrubber asks only with some to spare)."""
        t = self.clock()
        with self._lock:
            while self._window and t - self._window[0] >= 60:
                self._window.popleft()
            if t < self._blocked_until:
                return 0
            mine = self.rpm - len(self._window)
            theirs = self._fresh_limits(t).get("remaining-requests-minute")
            return mine if theirs is None else min(mine, theirs)

    def _take(self, tokens: int, wait: bool = False):
        if wait:
            self._queue()
        t = self.clock()
        with self._lock:
            while self._window and t - self._window[0] >= 60:
                self._window.popleft()
            if t < self._blocked_until:
                self._limited("provider asked to wait")
            if len(self._window) >= self.rpm:
                self._limited("per-minute ceiling")
            if sum(1 for x in self._window if t - x < 1) >= self.per_second:
                self._limited("per-second smoothing")
            lim = self._fresh_limits(t)
            if lim.get("remaining-requests-minute", 1) <= 0 or lim.get("remaining-tokens-minute", tokens) < tokens:
                self._limited("provider minute spent")
            self._window.append(t)

    def _queue(self):
        """Waits (outside the lock) until a per-second slot is free and any provider block is over, up to a second
        each, so back-to-back live clicks run in turn rather than fail."""
        with self._lock:
            if self._waiting >= QUEUE:
                return  # a full queue: _take refuses as before
            self._waiting += 1
        try:
            waited = 0.0
            while waited < 2.0:
                t = self.clock()
                with self._lock:
                    while self._window and t - self._window[0] >= 60:
                        self._window.popleft()
                    recent = [x for x in self._window if t - x < 1]
                    delay = max(self._blocked_until - t if self._blocked_until - t <= RETRY_CAP else 0.0,
                                (1 - (t - recent[0])) if len(recent) >= self.per_second else 0.0)
                    if delay <= 0:
                        # A block longer than RETRY_CAP is not waited out: _take refuses it.
                        return
                step = min(delay, 1.0) + 0.01
                self.sleep(step)
                waited += step
        finally:
            with self._lock:
                self._waiting -= 1

    def _record(self, limits: dict):
        if not limits:
            return
        with self._lock:
            first = not self.limits
            self.limits, self._limits_at = limits, self.clock()
        if first:  # the real limits, once per process (no secrets in them)
            log.info("cerebras limits %s", json.dumps({k: v for k, v in sorted(limits.items()) if k.startswith("limit-")}))

    def stream(self, prompt: str, system: str = "", max_output: int = 1024, uid: str = "", priority: str = "live",
               cost: dict | None = None, wait: bool = False, temperature: float | None = None):
        """`cost`, if given, gains each settled call's micro-USD under "micro_usd" (a fast draft reports its own).
        `wait` queues for a slot and retries one 429 inside the call (live calls the owner is watching)."""
        if self.model not in PRICES:
            raise Fallback("cap")  # unpriced: never run against the monthly cap blind
        share = PRIORITY.get(priority, PRIORITY["pre"])
        tokens_in = len(prompt.encode()) + len(system.encode())  # bytes: an upper bound on tokens
        self._take(tokens_in + max_output, wait)
        now = self.now()
        worst = cost_micro_usd(self.model, tokens_in, max_output)
        day, call_id = now.strftime("%Y-%m-%d"), uuid.uuid4().hex
        month = f"cerebras_month_{now.strftime('%Y-%m')}"
        user = f"cerebras_user_{day}_{uid}" if uid else ""
        held: list[str] = []
        user_scope, month_scope = (f"user:{uid}", day), ("month", now.strftime("%Y-%m"))
        for scope in ((user_scope,) if user else ()) + (month_scope,):
            if self._spent.get(scope, -1) >= share:
                raise Fallback("cap")
        try:
            # The user's share of the day first (a refusal there touches nothing global), then the month.
            if user:
                got = self._reserve(f"fast_calls_{day}_{uid}", self.daily, user, worst,
                                    int(self.monthly * self.user_share * share), call_id)
                if got != "ok":
                    self._note_spent(user_scope, share)
                    raise Fallback("cap")
                held.append(user)
            got = self._reserve(f"fast_{day}", self.daily, month, worst, int(self.monthly * share), call_id)
            if got != "ok":
                self._note_spent(month_scope, share)
                raise Fallback("cap")
            held.append(month)
        except Fallback:
            self._release(held, call_id)
            raise
        except Exception as e:
            log.warning("fast reserve: %s", type(e).__name__)
            self._release(held, call_id)
            raise Fallback("error") from None
        usage: dict = {}
        extra = {} if temperature is None else {"temperature": temperature}  # fakes without the argument still work
        streamed = [0]  # characters yielded so far, for the estimate when a stream is closed before its usage chunk

        def settle():
            self._record(usage.get("limits") or {})
            if "in" in usage and "out" in usage:
                actual = cost_micro_usd(self.model, usage["in"], usage["out"])
            else:
                # Closed early (a scrub cancels often): charge an estimate, ~4 bytes a token in and ~4 characters a
                # token out, never more than the reserved worst case. The worst case billed a cancelled rewrite
                # about 3x what it used.
                actual = min(worst, cost_micro_usd(self.model, math.ceil(tokens_in / 4), math.ceil(streamed[0] / 4)))
            if cost is not None:
                cost["micro_usd"] = cost.get("micro_usd", 0) + actual
            for key in held:
                try:
                    self.store.settle(key, call_id, actual)
                except Exception as e:  # the worst case stays charged: the safe side
                    log.warning("fast settle: %s", type(e).__name__)
        try:
            try:
                it = self.llm.stream(prompt, system, max_output, usage=usage, **extra)
            except RateLimited as e:
                delay = _retry_after(str(e), None)
                if not wait or (delay is not None and delay > RETRY_CAP):
                    raise
                log.info("cerebras busy (429), retrying once in %.1f s", delay if delay is not None else -1)
                self.sleep(delay if delay is not None else self.jitter())
                with self._lock:
                    self._window.append(self.clock())
                it = self.llm.stream(prompt, system, max_output, usage=usage, **extra)
        except RateLimited as e:
            usage.update({"in": 0, "out": 0})  # refused: nothing billed
            settle()
            with self._lock:
                self._blocked_until = self.clock() + _retry_after(str(e))
            self._limited("429")
        except LLMError as e:
            usage.update({"in": 0, "out": 0})
            settle()
            log.warning("cover fast: %s", e)
            raise Fallback("error") from None
        self._record(usage.get("limits") or {})

        def gen():
            try:
                for piece in it:
                    streamed[0] += len(piece)
                    yield piece
            finally:
                settle()
        return gen()

    def _reserve(self, *args) -> str:
        """store.reserve, tried up to RESERVE_TRIES times: two bullets steered at once reserve on the same usage docs
        and one transaction aborts on contention (live 2026-12-06: every 429 and 503 a chip showed was "fast reserve:
        Aborted", not Cerebras). A reservation is one transaction, so a retry cannot count twice."""
        for n in range(RESERVE_TRIES):
            try:
                return self.store.reserve(*args)
            except Exception as e:
                if n == RESERVE_TRIES - 1:
                    raise
                log.info("fast reserve contended (%s), retrying", type(e).__name__)
                self.sleep(0.03 + 0.1 * random.random() * (n + 1))
        raise AssertionError("unreachable")

    def _note_spent(self, scope: tuple[str, str], share: float):
        with self._lock:
            if len(self._spent) > 10000:
                self._spent.clear()
            self._spent[scope] = max(self._spent.get(scope, -1), share)

    def _release(self, held: list[str], call_id: str):
        for key in held:
            try:
                self.store.settle(key, call_id, 0)
            except Exception as e:
                log.warning("fast release: %s", type(e).__name__)


def _retry_after(msg: str, default: float | None = 10.0) -> float | None:
    m = re.search(r"retry-after=([\d.]+)", msg)
    return min(60.0, float(m.group(1))) if m else default


def from_env(store, environ=os.environ) -> Gate | None:
    """The gate when CEREBRAS_API_KEY is set, else None (every rewrite stays on Gemini)."""
    if not environ.get("CEREBRAS_API_KEY"):
        return None
    return Gate(Cerebras(environ=environ), store,
                daily=int(environ.get("FAST_DAILY_CALLS", "2000")),
                monthly_micro_usd=int(environ.get("FAST_MONTHLY_MICRO_USD", "1000000")),
                rpm=int(environ.get("CEREBRAS_RPM", "60")),
                per_second=int(environ.get("CEREBRAS_PER_SECOND", "5")),
                user_share=float(environ.get("FAST_USER_DAILY_SHARE", "0.115")))
