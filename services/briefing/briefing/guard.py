"""GPU spend guard: the briefing is the only service that costs real money per minute.

Usage is the wall time of each stream, prefill included. Concurrent streams each count
their full time, so the counter over-reports GPU time rather than under-reports it. A
stream is also cut off when it would cross the remaining budget, so overshoot is bounded
by one token. Any store error counts as "no budget left" (fail closed: an outage costs a
demo, not money).
"""

from __future__ import annotations

import datetime as dt
import hashlib
import logging
import os
import time
from dataclasses import dataclass

from .store import Store

log = logging.getLogger(__name__)


@dataclass
class Limits:
    day_s: float = 10 * 60
    month_s: float = 180 * 60
    visitor_per_day: int = 3

    @classmethod
    def from_env(cls) -> "Limits":
        return cls(
            day_s=float(os.environ.get("GPU_MIN_PER_DAY", "10")) * 60,
            month_s=float(os.environ.get("GPU_MIN_PER_MONTH", "180")) * 60,
            visitor_per_day=int(os.environ.get("SANDBOX_BRIEFINGS_PER_DAY", "3")),
        )


class GpuGuard:
    def __init__(self, store: Store, limits: Limits, clock=time.time):
        self.store, self.limits, self.clock = store, limits, clock

    def _keys(self) -> tuple[str, str]:
        now = dt.datetime.fromtimestamp(self.clock(), dt.timezone.utc)
        return f"day-{now:%Y-%m-%d}", f"month-{now:%Y-%m}"

    def remaining_s(self) -> float:
        try:
            day, month = self.store.usage_seconds(list(self._keys()))
        except Exception:
            log.exception("gpu usage read failed; treating budget as spent")
            return 0.0
        return max(0.0, min(self.limits.day_s - day, self.limits.month_s - month))

    def admit_visitor(self, visitor_id: str) -> bool:
        day = dt.datetime.fromtimestamp(self.clock(), dt.timezone.utc).strftime("%Y-%m-%d")
        key = f"{day}__{hashlib.sha256(visitor_id.encode()).hexdigest()[:16]}"
        try:
            return self.store.incr_visitor(key) <= self.limits.visitor_per_day
        except Exception:
            log.exception("visitor count failed; refusing")
            return False

    def record(self, seconds: float) -> None:
        try:
            self.store.add_usage_seconds(list(self._keys()), seconds)
        except Exception:
            log.exception("gpu usage write failed (%.1f s not recorded)", seconds)
