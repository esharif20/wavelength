"""Cover v2 part 4: a fast model for live rewrites, behind limits, with the CV redacted first.

The owner approved CV text going to Cerebras for live rewrites (the text written again past the knob). The first
draft, prefetches and every claim check stay on Gemini. The provider is any OpenAI-compatible chat API; the model is
config (CEREBRAS_MODEL), so a swap is a redeploy, not code.

Before any call the prompt is redacted: the owner's name, email, phone and links (known from the CV header), any other
email, phone number, URL, street address or UK postcode. The letter's header is made locally (letter.frame), so
nothing needs putting back.

Limits, all fail closed to Gemini Flash-Lite: CEREBRAS_RPM calls a minute in this process (the free tier allows ~5),
FAST_DAILY_CALLS a day and FAST_MONTHLY_MICRO_USD a month, counted as tokens x price through the same reserve and
settle transaction as the Gemini budget (usage/fast_*, usage/cerebras_month_*). A 429 is counted and logged as
rate-limited.
"""
from __future__ import annotations

import collections
import datetime as dt
import json
import logging
import math
import os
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

    def stream(self, prompt: str, system: str = "", max_output: int = 1024, usage: dict | None = None) -> Iterator[str]:
        """Opens the request here, so a 429 or a refusal raises before any text; then yields text pieces."""
        import httpx

        body = {"model": self.model, "stream": True, "max_completion_tokens": max_output, "temperature": 0.7,
                "reasoning_effort": self.effort, "stream_options": {"include_usage": True},
                "messages": ([{"role": "system", "content": system}] if system else []) + [{"role": "user", "content": prompt}]}
        client = httpx.Client(timeout=self.timeout)
        try:
            req = client.build_request("POST", f"{self.base}/chat/completions", json=body,
                                       headers={"Authorization": f"Bearer {self.key}"})
            resp = client.send(req, stream=True)
        except Exception as e:
            client.close()
            raise LLMError(f"cerebras request failed: {type(e).__name__}") from None
        if resp.status_code == 429:
            resp.close()
            client.close()
            raise RateLimited("cerebras 429")
        if resp.status_code != 200:
            resp.close()
            client.close()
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
                        usage.update({"in": int(u.get("prompt_tokens") or 0), "out": int(u.get("completion_tokens") or 0)})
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
                client.close()
        return gen()


def cost_micro_usd(model: str, tokens_in: int, tokens_out: int) -> int:
    p_in, p_out = PRICES[model]
    return math.ceil(tokens_in * p_in + tokens_out * p_out)


class Gate:
    """The fast model behind its limits. stream() raises Fallback when it must not be used."""

    def __init__(self, llm, store, daily: int = 200, monthly_micro_usd: int = 1_000_000, rpm: int = 5,
                 now=lambda: dt.datetime.now(dt.UTC)):
        self.llm, self.store, self.daily, self.monthly, self.rpm, self.now = llm, store, daily, monthly_micro_usd, rpm, now
        self.model = llm.model
        self.rate_limited = 0  # 429s and per-minute refusals since start (logged with each)
        self._window: collections.deque[float] = collections.deque()
        self._lock = threading.Lock()

    def _limited(self, why: str):
        self.rate_limited += 1
        log.warning("cover fast rate-limited (%s), %d since start", why, self.rate_limited)
        raise Fallback("rate_limited")

    def spare(self) -> int:
        """Calls left in this minute's window (the scrubber asks only with some to spare)."""
        t = time.monotonic()
        with self._lock:
            while self._window and t - self._window[0] >= 60:
                self._window.popleft()
            return self.rpm - len(self._window)

    def _take_minute(self):
        t = time.monotonic()
        with self._lock:
            while self._window and t - self._window[0] >= 60:
                self._window.popleft()
            if len(self._window) >= self.rpm:
                self._limited("per-minute limit")
            self._window.append(t)

    def stream(self, prompt: str, system: str = "", max_output: int = 1024):
        if self.model not in PRICES:
            raise Fallback("cap")  # unpriced: never run against the monthly cap blind
        self._take_minute()
        now = self.now()
        worst = cost_micro_usd(self.model, len(prompt.encode()) + len(system.encode()), max_output)
        month, call_id = f"cerebras_month_{now.strftime('%Y-%m')}", uuid.uuid4().hex
        try:
            got = self.store.reserve(f"fast_{now.strftime('%Y-%m-%d')}", self.daily, month, worst, self.monthly, call_id)
        except Exception as e:
            log.warning("fast reserve: %s", type(e).__name__)
            raise Fallback("error") from None
        if got != "ok":
            raise Fallback("cap")
        usage: dict = {}

        def settle():
            actual = cost_micro_usd(self.model, usage["in"], usage["out"]) if "in" in usage and "out" in usage else worst
            try:
                self.store.settle(month, call_id, actual)
            except Exception as e:  # the worst case stays charged: the safe side
                log.warning("fast settle: %s", type(e).__name__)
        try:
            it = self.llm.stream(prompt, system, max_output, usage=usage)
        except RateLimited:
            usage.update({"in": 0, "out": 0})  # refused: nothing billed
            settle()
            self._limited("429")
        except LLMError as e:
            usage.update({"in": 0, "out": 0})
            settle()
            log.warning("cover fast: %s", e)
            raise Fallback("error") from None

        def gen():
            try:
                yield from it
            finally:
                settle()
        return gen()


def from_env(store, environ=os.environ) -> Gate | None:
    """The gate when CEREBRAS_API_KEY is set, else None (every rewrite stays on Gemini)."""
    if not environ.get("CEREBRAS_API_KEY"):
        return None
    return Gate(Cerebras(environ=environ), store,
                daily=int(environ.get("FAST_DAILY_CALLS", "200")),
                monthly_micro_usd=int(environ.get("FAST_MONTHLY_MICRO_USD", "1000000")),
                rpm=int(environ.get("CEREBRAS_RPM", "5")))
