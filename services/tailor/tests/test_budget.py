"""JR-33: the monthly Gemini ceiling. Every call reserves its worst case against
usage/gemini_month_{YYYY-MM}.micro_usd in the transaction that counts the daily call, and
settles to the actual cost from the response's usage metadata."""
import datetime as dt


import pytest
from fastapi.testclient import TestClient

import app as appmod
import deps
import llm as llmmod
import tailoring
from llm import LLMError
from tests.fakes import MemStore
from tests.test_tailoring import DID, EID, UID, env  # noqa: F401  (fixture)

DEC = dt.datetime(2026, 12, 15, 12, tzinfo=dt.UTC)
MONTH = "gemini_month_2026-12"


class UsageLLM:
    """Reports token usage like Gemini does, through the usage dict Budgeted passes in."""
    model = "gemini-3.1-flash-lite"
    reports_usage = True
    max_output = 4096

    def __init__(self, usage=(1000, 500), error=None, pieces=("a", "b")):
        self.usage, self.error, self.pieces, self.calls = usage, error, pieces, 0

    def json(self, prompt, schema, system="", usage=None):
        self.calls += 1
        if self.error:
            raise self.error
        if usage is not None and self.usage:
            usage.update({"in": self.usage[0], "out": self.usage[1]})
        return {"ok": True}

    def stream(self, prompt, system="", max_output=1024, usage=None):
        self.calls += 1

        def gen():
            yield from self.pieces
            if usage is not None and self.usage:
                usage.update({"in": self.usage[0], "out": self.usage[1]})
        return gen()


def budgeted(llm, store, now=DEC, cap=100, ceiling=5_000_000, name="gemini"):
    return deps.Budgeted(llm, store, cap, now=lambda: now, name=name, ceiling=ceiling)


def month(store, key=MONTH):
    return store.months.get(key, {"micro_usd": 0, "pending": {}})


def test_price_table_and_cost():
    p = llmmod.PRICES["gemini-3.1-flash-lite"]
    assert p == (0.275, 1.65)  # micro-USD per token = USD per 1M tokens (README table)
    assert llmmod.cost_micro_usd("gemini-3.1-flash-lite", 1000, 500) == 275 + 825
    assert llmmod.cost_micro_usd("gemini-3.1-flash-lite", 1, 0) == 1  # rounds up, never down


def test_default_ceiling_is_five_dollars(monkeypatch):
    monkeypatch.delenv("GEMINI_MONTHLY_MICRO_USD", raising=False)
    assert deps.monthly_ceiling() == 5_000_000
    monkeypatch.setenv("GEMINI_MONTHLY_MICRO_USD", "123")
    assert deps.monthly_ceiling() == 123


def test_actual_cost_is_added_and_the_reservation_released():
    s = MemStore()
    assert budgeted(UsageLLM(), s).json("p", {}) == {"ok": True}
    assert month(s) == {"micro_usd": 1100, "pending": {}}
    assert s.calls["gemini_2026-12-15"] == 1


def test_ceiling_reached_mid_month_refuses_before_calling():
    s, llm = MemStore(), UsageLLM()
    s.months[MONTH] = {"micro_usd": 4_995_000, "pending": {}}
    b = budgeted(llm, s)
    with pytest.raises(deps.MonthlyBudgetExceeded):
        b.json("p" * 100, {})  # worst case (4096 output tokens alone) is 6.8k micro-USD
    assert llm.calls == 0
    assert month(s)["micro_usd"] == 4_995_000
    assert "gemini_2026-12-15" not in s.calls  # a refused call does not use the daily count
    assert issubclass(deps.MonthlyBudgetExceeded, deps.BudgetExceeded)


def test_ceiling_counts_the_worst_case_not_the_typical_one():
    s = MemStore()
    b = budgeted(UsageLLM(usage=(10, 10)), s, ceiling=8000)
    b.json("p", {})  # worst ~6.8k fits under 8000; actual is 10*0.275+10*1.65 -> 20
    assert month(s)["micro_usd"] == 20
    b.json("p", {})
    assert month(s)["micro_usd"] == 40


def test_month_rollover_resets():
    s, llm = MemStore(), UsageLLM()
    s.months[MONTH] = {"micro_usd": 5_000_000, "pending": {}}
    with pytest.raises(deps.MonthlyBudgetExceeded):
        budgeted(llm, s).json("p", {})
    jan = dt.datetime(2027, 1, 1, 0, 0, 1, tzinfo=dt.UTC)
    budgeted(llm, s, now=jan).json("p", {})
    assert month(s, "gemini_month_2027-01")["micro_usd"] == 1100
    assert month(s)["micro_usd"] == 5_000_000


def test_settle_retried_is_counted_once():
    s = MemStore()
    assert s.reserve("gemini_d", 10, MONTH, 5000, 5_000_000, "c1") == "ok"
    s.settle(MONTH, "c1", 1200)
    s.settle(MONTH, "c1", 1200)  # a retried settle (or a redelivered one) is a no-op
    assert month(s) == {"micro_usd": 1200, "pending": {}}


def test_failed_call_keeps_the_worst_case_once():
    """Vertex may bill a call that errors; without usage the reservation is the charge."""
    s = MemStore()
    b = budgeted(UsageLLM(error=LLMError("gemini call failed: ServerError")), s)
    with pytest.raises(LLMError):
        b.json("p", {})
    m = month(s)
    assert m["pending"] == {} and m["micro_usd"] == b.worst_case("p", "", {}, 4096) > 0


def test_unknown_model_is_refused():
    s, llm = MemStore(), UsageLLM()
    llm.model = "gemini-9-ultra"
    with pytest.raises(deps.BudgetExceeded):
        budgeted(llm, s).json("p", {})
    assert llm.calls == 0 and s.months == {} and s.calls == {}


def test_daily_cap_still_applies_and_does_not_touch_the_month():
    s = MemStore()
    b = budgeted(UsageLLM(), s, cap=1)
    b.json("p", {})
    with pytest.raises(deps.BudgetExceeded) as e:
        b.json("p", {})
    assert not isinstance(e.value, deps.MonthlyBudgetExceeded)
    assert month(s)["micro_usd"] == 1100


def test_stream_settles_after_the_last_piece():
    s = MemStore()
    b = budgeted(UsageLLM(), s, name="cover")
    it = b.stream("p", "", 1024)
    assert month(s)["micro_usd"] == b.worst_case("p", "", None, 1024)  # reserved up front
    assert "".join(it) == "ab"
    assert month(s) == {"micro_usd": 1100, "pending": {}}
    assert s.calls["cover_2026-12-15"] == 1


def test_stream_closed_early_keeps_the_worst_case():
    s = MemStore()
    b = budgeted(UsageLLM(), s, name="cover")
    it = b.stream("p", "", 1024)
    next(it)
    it.close()
    assert month(s) == {"micro_usd": b.worst_case("p", "", None, 1024), "pending": {}}


def test_cover_and_tailoring_share_one_month():
    s = MemStore()
    budgeted(UsageLLM(), s).json("p", {})
    "".join(budgeted(UsageLLM(), s, name="cover").stream("p"))
    assert month(s)["micro_usd"] == 2200


def test_tailoring_fails_closed_with_reason_budget(env):  # noqa: F811
    env.store.months[MONTH] = {"micro_usd": 5_000_000, "pending": {}}
    env.llm = deps.Budgeted(env.fake, env.store, 300, now=lambda: DEC)
    assert tailoring.handle(env, UID, EID, 1) == "failed:budget"
    assert env.store.get_tailoring(DID)["reason"] == "budget"
    assert env.fake.calls == []


def test_cover_endpoint_429_budget_exhausted(env):  # noqa: F811
    from tests.test_cover import NOTE, StreamLLM
    env.store.months[MONTH] = {"micro_usd": 5_000_000, "pending": {}}
    env.cover_llm = deps.Budgeted(StreamLLM(NOTE), env.store, 100, now=lambda: DEC, name="cover")
    appmod.app.dependency_overrides[appmod.get_deps] = lambda: env
    try:
        r = TestClient(appmod.app).post("/cover/stream", json={"uid": UID, "event_id": EID})
    finally:
        appmod.app.dependency_overrides.clear()
    assert r.status_code == 429 and r.json()["code"] == "budget_exhausted"


def test_daily_cap_is_per_uid():
    """The daily call cap counts per user: a test account's calls never spend the owner's."""
    store = MemStore()
    b = deps.Budgeted(UsageLLM(), store, 1, now=lambda: DEC, ceiling=10**9)
    b.for_uid("alice").json("p", {})
    with pytest.raises(deps.BudgetExceeded):
        b.for_uid("alice").json("p", {})
    b.for_uid("bob").json("p", {})
    assert store.calls == {"gemini_alice_2026-12-15": 1, "gemini_bob_2026-12-15": 1}
    # The monthly spend ceiling stays shared: it is the money guard.
    assert list(store.months) == [MONTH]
