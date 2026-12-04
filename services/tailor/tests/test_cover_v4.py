"""Cover v4 root cause (tailor logs 2026-12-04): claim checks and a rewrite's research were counted against the
per-call daily cover cap, so once rewrites had spent it every sentence came back "not checked" with 14 of 15 letters
left. Checks now have their own daily count; a rewrite reads cached research only."""
import datetime as dt

import cover
import deps
from tests.test_cover import NOTE, StreamLLM, run
from tests.test_tailoring import EID, UID, env  # noqa: F401  (fixture)

DAY = f"{dt.date.today():%Y-%m-%d}"
CALLS = f"cover_{UID}_{DAY}"
CHECKS = f"covercheck_{UID}_{DAY}"


def test_a_spent_call_cap_does_not_stop_the_claim_check(env):
    env.store.calls[CALLS] = 16
    llm = StreamLLM([], false={"Rust"})
    env.cover_llm = deps.Budgeted(llm, env.store, 16, name="cover")
    got = cover.check_letter(cover.Note(env, UID, EID, {}, ""), "I build Go services. I have ten years of Rust.")
    assert [c["supported"] for c in got] == [True, False]
    assert got[1]["unsupported"] == ["Rust"]
    assert env.store.calls[CALLS] == 16 and env.store.calls[CHECKS] == 1


def test_checks_have_their_own_daily_ceiling(env, monkeypatch):
    monkeypatch.setenv("COVER_DAILY_CHECKS", "2")
    env.store.calls[CHECKS] = 2
    env.cover_llm = deps.Budgeted(StreamLLM([]), env.store, 16, name="cover")
    try:
        cover.check_letter(cover.Note(env, UID, EID, {}, ""), "I build Go services.")
        raise AssertionError("a check past its own ceiling ran")
    except deps.BudgetExceeded:
        pass


def test_a_rewrite_past_the_knob_spends_no_call_on_research(env, monkeypatch):
    found = []
    monkeypatch.setattr(cover.research, "find", lambda *a, **k: found.append(a) or None)
    run(env, StreamLLM(NOTE), prefix="I build payment systems in Go. ")
    assert found == []
