import json
import os
import time

import pytest

import cover
import deps
import fast
from tests.test_cover import NOTE, StreamLLM, run
from tests.test_tailoring import UID, env  # noqa: F401  (fixture)

CONTACT = {"name": "Alex Example", "email": "alex@example.org", "phone": "07700 900000", "links": ["github.com/alex-example"]}


def test_redact_strips_contact_links_and_addresses():
    t = ("Alex Example built it; mail alex@example.org or a.n.other@corp.co.uk, call 07700 900000 or +44 20 7946 0958, "
         "see https://github.com/alex-example/repo and www.alex.dev, at 12 Baker Street, London NW1 6XE. Shipped 2,000 req/s in 2024.")
    r = fast.redact(t, CONTACT)
    for gone in ("Alex Example", "alex@example.org", "a.n.other@corp.co.uk", "07700 900000", "+44 20 7946 0958",
                 "github.com", "www.alex.dev", "12 Baker Street", "NW1 6XE"):
        assert gone not in r, gone
    assert "2,000 req/s in 2024" in r  # numbers that are not contact details stay


class FastLLM:
    """A Cerebras stand-in: scripted pieces, or a 429."""
    model = "qwen-3.8-27b"
    reports_usage = True

    def __init__(self, pieces=("Faster: I like Go.",), status=None, limits=None):
        self.pieces, self.status, self.prompts, self.systems = list(pieces), status, [], []
        self.limits = limits or {}

    def stream(self, prompt, system="", max_output=1024, usage=None, temperature=0.7):
        self.prompts.append(prompt)
        self.temps = getattr(self, "temps", []) + [temperature]
        self.systems.append(system)
        if usage is not None and self.limits:
            usage["limits"] = dict(self.limits)
        if self.status == 429:
            raise fast.RateLimited("cerebras 429")

        def gen():
            if usage is not None:
                usage.update({"in": 1000, "out": 100})
            yield from self.pieces
        return gen()


def with_fast(env, f, daily=200, monthly=1_000_000, rpm=5, per_second=100, user_share=1.0, clock=None):
    env.fast = fast.Gate(f, env.store, daily=daily, monthly_micro_usd=monthly, rpm=rpm, per_second=per_second,
                         user_share=user_share, **({"clock": clock} if clock else {}))
    return env


def test_first_draft_stays_on_gemini_and_a_rewrite_goes_fast_redacted(env):
    f = FastLLM()
    with_fast(env, f)
    first = run(env, StreamLLM(NOTE))
    assert f.prompts == [] and first[-1][1]["provider"] == "gemini"
    shown = first[-1][1]["text"].split("\n\n")[0] + "\n\n"
    ev = run(env, StreamLLM(["unused"]), prefix=shown)
    assert len(f.prompts) == 1
    done = ev[-1][1]
    assert done["provider"] == "cerebras" and done["model"] == "qwen-3.8-27b" and "Faster: I like Go." in done["text"]
    for private in ("Alex Example", "alex@example.org", "07700 900000", "github.com/alex-example"):
        assert private not in f.prompts[0] and private not in f.systems[0]
    # The claim check still ran, on the new paragraph.
    assert not any(n == "check" for n, _ in ev)  # checked once the letter settles, not per pass
    assert done["timing"]["first_ms"] >= 0 and done["timing"]["total_ms"] >= done["timing"]["first_ms"]


def test_a_429_falls_back_to_flash_lite_and_is_counted(env):
    f = FastLLM(status=429)
    with_fast(env, f)
    g = StreamLLM(["Slower but here."])
    ev = run(env, g, prefix="I build payment systems.\n\n")
    assert ev[-1][1]["provider"] == "gemini" and ev[-1][1]["fallback"] == "rate_limited"
    assert "Slower but here." in ev[-1][1]["text"] and env.fast.rate_limited == 1


def test_the_daily_cap_and_the_per_minute_limit_fall_back(env):
    f = FastLLM()
    with_fast(env, f, daily=1)
    run(env, StreamLLM(["x."]), prefix="A.\n\n")
    ev = run(env, StreamLLM(["Second."]), prefix="A.\n\n")
    assert ev[-1][1]["fallback"] == "cap" and len(f.prompts) == 1
    f2 = FastLLM()
    with_fast(env, f2, rpm=2)
    for _ in range(3):
        ev = run(env, StreamLLM(["y."]), prefix="B.\n\n")
    assert len(f2.prompts) == 2 and ev[-1][1]["fallback"] == "rate_limited"


def test_the_monthly_dollar_cap_counts_tokens_times_price(env):
    f = FastLLM()
    # 1000 in and 100 out on qwen: 1000 * 0.99 + 100 * 1.49 = 1139 micro-USD; the worst case is reserved first.
    with_fast(env, f, monthly=10_000, rpm=100)
    run(env, StreamLLM(["x."]), prefix="A.\n\n")
    month = next(v for k, v in env.store.months.items() if k.startswith("cerebras_month_"))
    assert month["micro_usd"] == 1139
    ev = None
    for _ in range(10):
        ev = run(env, StreamLLM(["x."]), prefix="A.\n\n")
    assert ev[-1][1]["fallback"] == "cap"
    assert next(v for k, v in env.store.months.items() if k.startswith("cerebras_month_"))["micro_usd"] <= 10_000


def test_prefetch_goes_fast_at_the_lowest_priority(env):
    # Rate no longer binds (450 a minute): a dwell pre-write may use the fast model, but only while 60% of the caps
    # is unspent (pre priority).
    f = FastLLM()
    with_fast(env, f)
    env.cover_llm = deps.Budgeted(StreamLLM(["P."]), env.store, 100, name="cover")
    ev = list(cover.stream(cover.Note(env, UID, "ev1", {}, "A.\n\n", mode="prefetch")))
    assert len(f.prompts) == 1 and '"provider": "cerebras"' in ev[-1]


def test_from_env_needs_the_key():
    assert fast.from_env(None, environ={}) is None
    g = fast.from_env(None, environ={"CEREBRAS_API_KEY": "k", "CEREBRAS_MODEL": "gpt-oss-120b"})
    # Money binds, not rate: USD 1.00 a month, 60 a minute, 5 a second, a user's day 11.5% of it.
    assert g.llm.model == "gpt-oss-120b" and g.monthly == 1_000_000 and g.rpm == 60 and g.per_second == 5
    assert round(g.monthly * g.user_share) == 115_000 and g.daily == 2000


@pytest.mark.live
@pytest.mark.skipif(not os.environ.get("CEREBRAS_API_KEY") or os.environ.get("WAVELENGTH_LIVE_FAST") != "1",
                    reason="set WAVELENGTH_LIVE_FAST=1 and CEREBRAS_API_KEY")
def test_live_fast_rewrite_timing():
    """Times a rewrite of the fictional sample letter's tail on Cerebras (one call)."""
    c = fast.Cerebras()
    prompt = ("Job: Backend Engineer at Acme, Go payment APIs.\nCV bullets: Built a Go payment service at 2k req/s.\n"
              "The note so far: \"I am applying for the Backend Engineer role at Acme.\" Continue it with one paragraph.")
    t0 = time.monotonic()
    first = None
    text = ""
    for p in c.stream(prompt, "Write the body of a cover letter.", 400):
        if first is None:
            first = time.monotonic() - t0
        text += p
    print(f"\ncerebras {c.model}: first {first:.2f} s, total {time.monotonic() - t0:.2f} s, {len(text.split())} words")
    assert text.strip()


@pytest.mark.live
@pytest.mark.skipif(not os.environ.get("CEREBRAS_API_KEY") or os.environ.get("WAVELENGTH_LIVE_FAST") != "1",
                    reason="set WAVELENGTH_LIVE_FAST=1, CEREBRAS_API_KEY and Vertex credentials")
def test_live_rewrite_both_providers(env):
    """The same live rewrite (fictional CV and job, first paragraph kept) on Cerebras and on Gemini Flash-Lite:
    time to first word and to the end of the rewrite, the claim check excluded (it runs on Gemini either way)."""
    from llm import Gemini

    env.cover_llm = deps.Budgeted(Gemini(), env.store, 100, name="cover")
    prefix = ("I am applying for the Backend Engineer role at Acme, where Go payment services are the core of the work. "
              "My experience building low-latency services in Go is a close match.\n\n")
    for name, gate in (("cerebras", fast.Gate(fast.Cerebras(), env.store, rpm=5)), ("gemini", None)):
        env.fast = gate
        note = cover.Note(env, UID, "ev1", {}, prefix)
        t0 = time.monotonic()
        pieces, first = cover._write(note, note.prompt(), cover.MAX_OUTPUT_TOKENS)
        t_first = time.monotonic() - t0
        text = first + "".join(pieces)
        t_all = time.monotonic() - t0
        print(f"\n{name} ({note.provider}, fallback {note.fallback}): first word {t_first:.2f} s, "
              f"rewrite {t_all:.2f} s, {len(text.split())} words, em dash {'—' in text}")
        assert note.provider == name and text.strip()


class Clock:
    def __init__(self):
        self.t = 1000.0

    def __call__(self):
        return self.t


def test_the_gate_follows_the_providers_headers_not_its_ceiling(env):
    clock = Clock()
    f = FastLLM(limits={"remaining-requests-minute": 1, "remaining-tokens-minute": 150000, "limit-requests-minute": 450})
    with_fast(env, f, rpm=60, clock=clock)
    assert env.fast.spare() == 60  # nothing heard yet: the ceiling
    run(env, StreamLLM(["x."]), prefix="A.\n\n")
    assert env.fast.spare() == 1  # the headers said one left this minute
    f.limits = {"remaining-requests-minute": 0, "remaining-tokens-minute": 150000}
    run(env, StreamLLM(["x."]), prefix="A.\n\n")
    ev = run(env, StreamLLM(["x."]), prefix="A.\n\n")
    assert ev[-1][1]["fallback"] == "rate_limited" and len(f.prompts) == 2
    clock.t += 61  # that minute is over: the old headers no longer hold
    assert env.fast.spare() == 60  # and the calls of that minute have left the window
    ev = run(env, StreamLLM(["x."]), prefix="A.\n\n")
    assert ev[-1][1]["provider"] == "cerebras"


def test_too_few_tokens_left_this_minute_falls_back(env):
    f = FastLLM(limits={"remaining-requests-minute": 400, "remaining-tokens-minute": 50})
    with_fast(env, f, rpm=60)
    run(env, StreamLLM(["x."]), prefix="A.\n\n")
    ev = run(env, StreamLLM(["x."]), prefix="A.\n\n")
    assert ev[-1][1]["fallback"] == "rate_limited" and len(f.prompts) == 1


def test_calls_are_smoothed_to_a_few_a_second(env):
    clock = Clock()
    f = FastLLM()
    with_fast(env, f, rpm=60, per_second=2, clock=clock)
    for _ in range(3):
        ev = run(env, StreamLLM(["x."]), prefix="A.\n\n")
    assert len(f.prompts) == 2 and ev[-1][1]["fallback"] == "rate_limited"
    clock.t += 1.01
    assert run(env, StreamLLM(["x."]), prefix="A.\n\n")[-1][1]["provider"] == "cerebras"


def test_a_429_blocks_for_its_retry_after(env):
    clock = Clock()
    f = FastLLM(status=429)
    with_fast(env, f, rpm=60, clock=clock)
    f.stream_err = None
    orig = f.stream

    def stream(*a, **k):
        if f.status == 429:
            f.prompts.append(a[0])
            raise fast.RateLimited("cerebras 429 retry-after=7")
        return orig(*a, **k)
    f.stream = stream
    run(env, StreamLLM(["x."]), prefix="A.\n\n")
    f.status = None
    assert env.fast.spare() == 0
    assert run(env, StreamLLM(["x."]), prefix="A.\n\n")[-1][1]["fallback"] == "rate_limited"
    clock.t += 7.5
    assert run(env, StreamLLM(["x."]), prefix="A.\n\n")[-1][1]["provider"] == "cerebras"


def test_priority_spends_less_of_the_cap_the_more_speculative_the_call():
    from tests.fakes import MemStore
    store = MemStore()
    g = fast.Gate(FastLLM(), store, monthly_micro_usd=100_000, user_share=1.0, per_second=1000, rpm=1000)
    # Each call reserves its worst case (here about 3,000 micro-USD) before it runs.
    spent = lambda: next((v["micro_usd"] for k, v in store.months.items() if k.startswith("cerebras_month_")), 0)
    for priority, share in (("pre", 0.5), ("scrub", 0.5), ("live", 1.0)):
        while True:
            try:
                list(g.stream("p" * 1000, "s", 1024, uid="u1", priority=priority))
            except fast.Fallback as e:
                assert e.reason == "cap"
                break
        # Settled at the real usage (1,139 each): a kind stops once its next worst case would pass its share.
        assert spent() <= 100_000 * share
    assert spent() > 100_000 * 0.85  # live may spend the rest


def test_one_user_cannot_spend_the_months_cap():
    from tests.fakes import MemStore
    store = MemStore()
    g = fast.Gate(FastLLM(), store, monthly_micro_usd=100_000, user_share=0.1, per_second=1000, rpm=1000)
    n = 0
    while True:
        try:
            list(g.stream("p" * 1000, "s", 1024, uid="greedy"))
            n += 1
        except fast.Fallback:
            break
    # 10,000 micro-USD a day for this user, about 1,139 a call: 8 calls, and the rest of the month is untouched.
    assert 5 <= n <= 9
    list(g.stream("p" * 1000, "s", 1024, uid="other"))
    users = {k: v["micro_usd"] for k, v in store.months.items() if k.startswith("cerebras_user_")}
    assert sum(1 for k in users if k.endswith("_greedy")) == 1 and users[next(k for k in users if k.endswith("_greedy"))] <= 10_000


def test_a_spent_cap_is_remembered_so_the_next_refusal_costs_no_store_call():
    from tests.fakes import MemStore
    store = MemStore()
    g = fast.Gate(FastLLM(), store, monthly_micro_usd=3_000, user_share=1.0, per_second=1000, rpm=1000)
    with pytest.raises(fast.Fallback):
        list(g.stream("p" * 1000, "s", 1024, uid="u1", priority="pre"))
    calls = []
    store.reserve = lambda *a: calls.append(a) or "ok"
    with pytest.raises(fast.Fallback) as e:
        list(g.stream("p" * 1000, "s", 1024, uid="u1", priority="pre"))
    assert e.value.reason == "cap" and calls == []


def test_a_live_call_waits_its_turn_for_a_per_second_slot_instead_of_failing(env):
    clock = Clock()
    f = FastLLM()
    with_fast(env, f, rpm=60, per_second=2, clock=clock)
    slept = []

    def sleep(s):
        slept.append(s)
        clock.t += s
    env.fast.sleep = sleep
    for _ in range(3):
        list(env.fast.stream("p", "s", 10, uid="u", wait=True))
    assert len(f.prompts) == 3 and slept and sum(slept) <= 1.1  # the third waited about a second, then ran
    # Without wait (speculative calls) the same burst still refuses at once.
    with pytest.raises(fast.Fallback):
        for _ in range(3):
            list(env.fast.stream("p", "s", 10, uid="u"))


def test_a_long_retry_after_is_not_waited_out_inside_a_request(env):
    f = FastLLM(status=429)
    orig = f.stream

    def stream(*a, **k):
        f.prompts.append(a[0])
        raise fast.RateLimited("cerebras 429 retry-after=30")
    f.stream = stream
    with_fast(env, f, rpm=60)
    env.fast.sleep = lambda s: (_ for _ in ()).throw(AssertionError("slept"))
    with pytest.raises(fast.Fallback) as e:
        env.fast.stream("p", "s", 10, uid="u", wait=True)
    assert e.value.reason == "rate_limited" and len(f.prompts) == 1


def test_a_reserve_that_aborts_on_contention_is_tried_again(env):
    f = FastLLM()
    with_fast(env, f, rpm=60)
    env.fast.sleep = lambda s: None
    real, fails = env.store.reserve, {"n": 2}

    def reserve(*a):
        if fails["n"]:
            fails["n"] -= 1
            raise RuntimeError("Aborted")
        return real(*a)
    env.store.reserve = reserve
    assert "".join(env.fast.stream("p", "s", 10, uid="u", wait=True))
    fails["n"] = 99
    with pytest.raises(fast.Fallback) as e:
        env.fast.stream("p", "s", 10, uid="u", wait=True)
    assert e.value.reason == "error"


def test_a_stream_closed_early_settles_an_estimate_not_the_worst_case():
    from tests.fakes import MemStore
    store = MemStore()
    g = fast.Gate(FastLLM(pieces=["Some words. "] * 5), store, monthly_micro_usd=10_000_000, user_share=1.0,
                  per_second=1000, rpm=1000)
    prompt = "p" * 6000
    worst = fast.cost_micro_usd(g.model, len(prompt.encode()) + 1, 1400)
    month = lambda: next(v["micro_usd"] for k, v in store.months.items() if k.startswith("cerebras_month_"))
    it = g.stream(prompt, "s", 1400, uid="u1")
    for _ in range(3):
        next(it)
    it.close()  # the scrubber moved on before the usage chunk
    assert month() < worst * 0.25
    # A completed stream still settles its reported usage (1000 in, 100 out).
    before = month()
    list(g.stream("p", "s", 1400, uid="u1"))
    assert month() - before == fast.cost_micro_usd(g.model, 1000, 100)
