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

    def __init__(self, pieces=("Faster: I like Go.",), status=None):
        self.pieces, self.status, self.prompts, self.systems = list(pieces), status, [], []

    def stream(self, prompt, system="", max_output=1024, usage=None):
        self.prompts.append(prompt)
        self.systems.append(system)
        if self.status == 429:
            raise fast.RateLimited("cerebras 429")

        def gen():
            if usage is not None:
                usage.update({"in": 1000, "out": 100})
            yield from self.pieces
        return gen()


def with_fast(env, f, daily=200, monthly=1_000_000, rpm=5):
    env.fast = fast.Gate(f, env.store, daily=daily, monthly_micro_usd=monthly, rpm=rpm)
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
    assert any(n == "check" for n, _ in ev)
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


def test_prefetch_never_goes_fast(env):
    f = FastLLM()
    with_fast(env, f)
    env.cover_llm = deps.Budgeted(StreamLLM(["P."]), env.store, 100, name="cover")
    list(cover.stream(cover.Note(env, UID, "ev1", {}, "A.\n\n", mode="prefetch")))
    assert f.prompts == []


def test_from_env_needs_the_key():
    assert fast.from_env(None, environ={}) is None
    g = fast.from_env(None, environ={"CEREBRAS_API_KEY": "k", "CEREBRAS_MODEL": "gpt-oss-120b"})
    assert g.llm.model == "gpt-oss-120b" and g.daily == 200 and g.monthly == 1_000_000 and g.rpm == 5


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
