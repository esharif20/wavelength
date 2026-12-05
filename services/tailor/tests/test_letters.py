"""Cover v3 part B: the day is metered in letters (cover-spend.md), and a busy usage counter never ends a stream."""
import datetime as dt
import json

import cover
import deps
from tests.test_cover import NOTE, StreamLLM, run
from tests.test_tailoring import EID, UID, env  # noqa: F401  (fixture)
from tests.test_variants import variants

LETTERS = f"cover_letters_{UID}_{dt.date.today():%Y-%m-%d}"


class Aborted(Exception):
    """What Firestore raises on cross-transaction contention (google.api_core.exceptions.Aborted)."""


def test_a_draft_and_a_regenerate_are_letters_and_a_rewrite_is_not(env):
    run(env, StreamLLM(NOTE))
    run(env, StreamLLM(NOTE))  # Regenerate: nothing kept, a new letter
    run(env, StreamLLM(NOTE), prefix="I build payment systems in Go. ")  # a rewrite past the knob
    assert env.store.calls[LETTERS] == 2


def test_letters_run_out_before_any_output(env):
    env.store.calls[LETTERS] = 15
    env.cover_llm = deps.Budgeted(StreamLLM(NOTE), env.store, 100, name="cover")
    events = cover.stream(cover.Note(env, UID, EID, {}, ""))
    try:
        next(events)
        raise AssertionError("a letter past the limit was written")
    except deps.LettersSpent:
        pass
    # A rewrite of kept text still runs: it is not a letter.
    assert run(env, StreamLLM(NOTE), prefix="I build payment systems in Go. ")[-1][0] == "done"


def test_contention_on_the_counter_is_tried_again(env, monkeypatch):
    real = env.store.reserve
    fails = {"n": 2}

    def flaky(*a, **k):
        if fails["n"]:
            fails["n"] -= 1
            raise Aborted("Aborted due to cross-transaction contention")
        return real(*a, **k)

    monkeypatch.setattr(env.store, "reserve", flaky)
    monkeypatch.setattr(deps.time, "sleep", lambda s: None)
    done = run(env, StreamLLM(NOTE))[-1]
    assert done[0] == "done" and fails["n"] == 0


def test_a_counter_that_stays_busy_marks_checks_and_never_kills_the_stream(env, monkeypatch):
    # cover-spend 12:31:31: a check's reserve hit contention and the error ended the stream mid-letter.
    calls = {"n": 0}
    real = env.store.reserve

    def busy_after_the_stream(*a, **k):
        calls["n"] += 1
        if calls["n"] > 1:
            raise Aborted("Aborted due to cross-transaction contention")
        return real(*a, **k)

    monkeypatch.setattr(env.store, "reserve", busy_after_the_stream)
    monkeypatch.setattr(deps.time, "sleep", lambda s: None)
    ev = run(env, StreamLLM(NOTE))
    assert ev[-1][0] == "done"
    assert all(c["unsupported"] == ["not checked"] for c in ev[-1][1]["checks"])


def test_variants_without_the_fast_model_yield_under_half_the_letters(env):
    env.fast = None
    env.store.calls[LETTERS] = 8
    llm = StreamLLM(["served 2k payments a second."])
    ev = variants(env, llm)
    assert llm.prompts == [] and ev[0][1]["variants"] == [] and ev[0][1]["reason"] == "cap"


def _events(env, llm, fresh=False):
    env.cover_llm = deps.Budgeted(llm, env.store, 100, name="cover")
    out = []
    for raw in cover.stream(cover.Note(env, UID, EID, {}, "", fresh=fresh)):
        name, data = raw.split("\n", 1)
        out.append((name.removeprefix("event: "), json.loads(data.removeprefix("data: "))))
    return out


def test_a_reopened_job_serves_its_stored_letter_and_regenerate_writes_a_new_one(env):
    from tailoring import doc_id
    text = "I build payment systems in Go.\n\nI would welcome a chat."
    env.store.docs["tailorings/" + doc_id(UID, EID)] = {"cover": {
        "text": text, "checks": [{"text": "I build payment systems in Go.", "supported": True, "unsupported": []},
                                 {"text": "I would welcome a chat.", "supported": False, "unsupported": ["chat"]}],
        "letter": {"header": ["A"], "salutation": "Dear team,", "sign_off": ["B"], "words": 9, "lint": []}}}
    llm = StreamLLM(NOTE)
    ev = _events(env, llm)
    assert llm.prompts == [] and LETTERS not in env.store.calls  # no model call, no letter
    assert "".join(d["text"] for n, d in ev if n == "chunk") == text
    checks = [c for n, d in ev if n == "check" for c in d["sentences"]]
    assert [c["supported"] for c in checks] == [True, False] and checks[1]["unsupported"] == ["chat"]
    name, done = ev[-1]
    assert name == "done" and done["served"] is True and done["text"] == text and done["letter"]["salutation"] == "Dear team,"
    # Regenerate (fresh): a new letter, counted.
    ev = _events(env, StreamLLM(NOTE), fresh=True)
    assert ev[-1][0] == "done" and "served" not in ev[-1][1] and env.store.calls[LETTERS] == 1


# Review cover-v3-B (.tsf/review/cover-v3-B.md): each defect as a test.

def test_review1_a_draft_whose_model_fails_before_its_first_piece_gives_its_letter_back(env):
    # Gemini answers 502 on the first piece: nothing was written, so nothing is counted (it used to cost a letter, and
    # the writer's retry a second one).
    llm = StreamLLM(NOTE, fail_after=0)
    env.cover_llm = deps.Budgeted(llm, env.store, 100, name="cover")
    events = cover.stream(cover.Note(env, UID, EID, {}, ""))
    try:
        next(events)
        raise AssertionError("a failed first piece produced an event")
    except Exception as e:
        assert "gemini stream failed" in str(e)
    assert env.store.calls.get(LETTERS, 0) == 0
    # A draft that does write is one letter, as before.
    run(env, StreamLLM(NOTE))
    assert env.store.calls[LETTERS] == 1


def test_review2_endings_are_not_checked_on_gemini_under_half_the_letters(env):
    from tests.test_fast import FastLLM, with_fast
    with_fast(env, FastLLM(pieces=["served 2k payments a second.\nkept p99 low.\n"]))
    env.store.calls[LETTERS] = 8  # 7 of 15 left
    llm = StreamLLM(["unused"])
    ev = variants(env, llm)
    got = ev[0][1]["variants"]
    assert got and llm.checks == []  # no Gemini check
    assert all(v["unsupported"] == ["not checked"] and v["supported"] is False for v in got)


def test_review3_a_rewrite_never_starts_a_search_under_half_the_letters(env, monkeypatch):
    import research
    searched = []
    monkeypatch.setattr(research, "find", lambda d, *a, **k: searched.append(1) or None)
    monkeypatch.setattr(research, "cached", lambda store, company, now=None: None)
    env.store.calls[LETTERS] = 8
    run(env, StreamLLM(NOTE), prefix="I build payment systems in Go. ")
    assert searched == []
    # Cover v4: with most of the day left a rewrite still reads the cache only (a search per steer spent the call
    # cap); a letter always may search.
    env.store.calls[LETTERS] = 1
    run(env, StreamLLM(NOTE), prefix="I build payment systems in Go. ")
    assert searched == []
    run(env, StreamLLM(NOTE))
    assert searched == [1]


def test_review4_prefetch_never_falls_back_to_gemini_under_half_the_letters(env):
    env.fast = None
    env.store.calls[LETTERS] = 8
    llm = StreamLLM(NOTE)
    env.cover_llm = deps.Budgeted(llm, env.store, 100, name="cover")
    events = cover.stream(cover.Note(env, UID, EID, {}, "I build payment systems in Go. ", mode="prefetch"))
    try:
        next(events)
        raise AssertionError("a prefetch ran on Gemini with under half the letters left")
    except deps.BudgetExceeded:
        pass
    assert llm.prompts == []


def test_a_letter_stored_before_the_uk_pass_is_served_in_uk_spelling_with_its_checks(env):
    from tailoring import doc_id
    text = "I specialized in payment systems.\n\nThat work emphasized rigor."
    env.store.docs["tailorings/" + doc_id(UID, EID)] = {"cover": {
        "text": text, "checks": [{"text": "I specialized in payment systems.", "supported": True, "unsupported": []},
                                 {"text": "That work emphasized rigor.", "supported": False, "unsupported": ["rigor"]}],
        "letter": {"header": ["A"], "salutation": "Dear team,", "sign_off": ["B"], "words": 9, "lint": []}}}
    llm = StreamLLM(NOTE)
    ev = _events(env, llm)
    assert llm.prompts == []
    served = "".join(d["text"] for n, d in ev if n == "chunk")
    assert served == "I specialised in payment systems.\n\nThat work emphasised rigour."
    checks = [c for n, d in ev if n == "check" for c in d["sentences"]]
    assert [c["supported"] for c in checks] == [True, False]  # the checks still find their sentences
