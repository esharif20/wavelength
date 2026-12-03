import json

import cover
import deps
import fast
from tests.test_cover import StreamLLM
from tests.test_fast import FastLLM, with_fast
from tests.test_tailoring import EID, UID, env  # noqa: F401  (fixture)

BEFORE = "I build payment systems. At Beta I built a Go service that "
AFTER = "handled 2k requests per second."


def variants(env, llm, before=BEFORE, after=AFTER, cap=100):
    env.cover_llm = deps.Budgeted(llm, env.store, cap, name="cover")
    out = []
    for raw in cover.stream(cover.Note(env, UID, EID, {}, before, mode="variants", after=after)):
        name, data = raw.split("\n", 1)
        out.append((name.removeprefix("event: "), json.loads(data.removeprefix("data: "))))
    return out


LINES = ["1. served 2k card payments a second with exactly-once writes.",
         "- handled 2k requests per second.",  # the original: dropped
         "cut p99 latency by 38% with Redis — and Kubernetes.",
         "",
         "ran at 2k requests per second for the ledger.",
         "processed card payments for Google at scale.",
         "an extra fifth line."]


def test_four_variants_from_the_knob_cleaned_checked_and_not_stored(env):
    f = FastLLM(pieces=["\n".join(LINES)])
    with_fast(env, f)
    g = StreamLLM([], false={"Google", "Kubernetes"})
    ev = variants(env, g)
    v = next(d for n, d in ev if n == "variants")
    texts = [x["text"] for x in v["variants"]]
    assert texts == ["served 2k card payments a second with exactly-once writes.",
                     "cut p99 latency by 38% with Redis, and Kubernetes.",
                     "ran at 2k requests per second for the ledger.",
                     "processed card payments for Google at scale."]
    assert [x["supported"] for x in v["variants"]] == [True, False, True, False]
    # The check reads each variant as the whole sentence it makes with the words before the knob.
    assert g.checks == [["At Beta I built a Go service that " + t for t in texts]]
    assert v["provider"] == "cerebras" and len(f.prompts) == 1
    assert json.dumps(BEFORE) in f.prompts[0] and json.dumps(AFTER) in f.prompts[0]
    assert "Alex Example" not in f.prompts[0]
    assert ev[-1][0] == "done" and "text" not in ev[-1][1]  # nothing for the api to store


def test_variants_wait_when_the_minute_budget_is_nearly_spent(env):
    f = FastLLM(pieces=["\n".join(LINES)])
    with_fast(env, f, rpm=5)
    for _ in range(4):
        env.fast._take_minute()
    ev = variants(env, StreamLLM([]))
    v = next(d for n, d in ev if n == "variants")
    assert v == {"variants": [], "reason": "rate_limited", "provider": None}
    assert f.prompts == []


def test_without_the_fast_model_gemini_writes_them(env):
    g = StreamLLM(["ran a ledger.\nshipped a cache.\n"])
    ev = variants(env, g)
    v = next(d for n, d in ev if n == "variants")
    assert [x["text"] for x in v["variants"]] == ["ran a ledger.", "shipped a cache."] and v["provider"] == "gemini"
