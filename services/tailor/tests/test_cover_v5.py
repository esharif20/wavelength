"""Cover v5 part 2: a first draft on Cerebras when today's letters are spent. Never a letter, redacted, checked on
Gemini within COVER_DAILY_CHECKS, marked "Fast draft", and bounded by the user's Cerebras day share."""
import datetime as dt
import json

from fastapi.testclient import TestClient

import app as appmod
import cover
import deps
from tests.test_cover import NOTE, StreamLLM
from tests.test_fast import FastLLM, with_fast
from tests.test_tailoring import EID, UID, env  # noqa: F401  (fixture)

DAY = f"{dt.date.today():%Y-%m-%d}"
LETTERS = f"cover_letters_{UID}_{DAY}"
CHECKS = f"covercheck_{UID}_{DAY}"


def _run(env, gemini, fast=True):
    env.cover_llm = deps.Budgeted(gemini, env.store, 100, name="cover")
    out = []
    for raw in cover.stream(cover.Note(env, UID, EID, {}, "", fresh=True, fast=fast)):
        name, data = raw.split("\n", 1)
        out.append((name.removeprefix("event: "), json.loads(data.removeprefix("data: "))))
    return out


def test_a_fast_draft_runs_when_letters_are_spent_takes_none_and_is_checked_on_gemini(env):
    env.store.calls[LETTERS] = 15
    f = FastLLM(NOTE)
    with_fast(env, f)
    gemini = StreamLLM(["never written by gemini"], false={"Google"})
    ev = _run(env, gemini)
    done = ev[-1][1]
    assert ev[0] == ("source", {"provider": "cerebras"})
    assert done["provider"] == "cerebras" and done["fast_draft"] is True and done["letter"]["fast_draft"] is True
    assert env.store.calls[LETTERS] == 15  # not a letter
    assert len(f.prompts) >= 1 and "jake" not in f.prompts[0].lower()  # redacted before it leaves
    assert all(not p.startswith("never") for p in gemini.prompts)
    assert any(not c["supported"] for c in done["checks"] if "Google" in c["text"])  # Gemini checked the claims
    assert done["fast_micro_usd"] > 0


def test_a_fast_draft_with_checks_spent_marks_sentences_not_checked(env):
    env.store.calls[LETTERS] = 15
    env.store.calls[CHECKS] = cover.DEFAULT_DAILY_CHECKS
    with_fast(env, FastLLM(NOTE))
    done = _run(env, StreamLLM([]))[-1][1]
    assert done["checks"] and all(c["unsupported"] == ["not checked: budget"] for c in done["checks"])


def test_a_spent_share_raises_before_any_event_and_takes_no_letter(env):
    env.store.calls[LETTERS] = 15
    with_fast(env, FastLLM(NOTE), user_share=0.0)
    gemini = StreamLLM(NOTE)
    try:
        _run(env, gemini)
        raise AssertionError("a fast draft past the share was written")
    except cover.fastmod.Fallback:
        pass
    assert gemini.prompts == [] and env.store.calls[LETTERS] == 15


def test_without_fast_a_spent_day_is_still_letters(env):
    env.store.calls[LETTERS] = 15
    with_fast(env, FastLLM(NOTE))
    try:
        _run(env, StreamLLM(NOTE), fast=False)
        raise AssertionError("a letter past the limit was written")
    except deps.LettersSpent:
        pass


def test_the_route_answers_fast_unavailable_when_the_share_is_spent(env):
    env.store.calls[LETTERS] = 15
    with_fast(env, FastLLM(NOTE), user_share=0.0)
    env.cover_llm = deps.Budgeted(StreamLLM(NOTE), env.store, 100, name="cover")
    appmod.app.dependency_overrides[appmod.get_deps] = lambda: env
    try:
        r = TestClient(appmod.app).post("/cover/stream", json={"uid": UID, "event_id": EID, "fresh": True, "fast": True})
    finally:
        appmod.app.dependency_overrides.clear()
    assert r.status_code == 429 and r.json()["code"] == "fast_unavailable"
