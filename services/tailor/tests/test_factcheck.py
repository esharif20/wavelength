"""Cover improve I3: steered text invents no number or name."""
import json

import cover
import deps
import factcheck
from tests.test_cover import StreamLLM
from tests.test_tailoring import EID, UID, env  # noqa: F401  (fixture)

CORPUS = "I cut ledger p99 by 38% with Redis at Acme in 2023. We build payment APIs in Go."


def test_numbers_and_names_must_be_in_the_corpus():
    ok = factcheck.unsupported
    assert ok("I cut ledger p99 by 38% with Redis.", CORPUS) is None
    assert "40%" in ok("I cut ledger p99 by 40%.", CORPUS)
    assert "2019" in ok("I joined in 2019.", CORPUS)
    assert "Kafka" in ok("I also ran Kafka at scale.", CORPUS)
    assert ok("Building payment systems is what I enjoy.", CORPUS) is None  # a sentence-initial word is not a name
    assert ok("I worked at Acme on Go services.", CORPUS) is None
    assert ok("It would be a pleasure to talk on Monday.", CORPUS) is None
    assert ok("I handled 2,000 requests.", "We handled 2000 requests.") is None  # commas do not matter


def stream(env, pieces, **kw):
    env.cover_llm = deps.Budgeted(StreamLLM(pieces), env.store, 100, name="cover")
    out = []
    for raw in cover.stream(cover.Note(env, UID, EID, {}, "I build payment systems in Go. ", **kw)):
        name, data = raw.split("\n", 1)
        out.append((name.removeprefix("event: "), json.loads(data.removeprefix("data: "))))
    return out


STEER = {"controls": [{"dimension": "tone", "value": "warm", "strength": "strong"}]}


def test_a_steered_pass_that_invents_a_number_is_trimmed_before_that_sentence(env):
    ev = stream(env, ["I cut ledger p99 by 38% with Redis. ", "I also cut costs by 40%. ", "I would welcome a chat."], **STEER)
    text = "".join(d["text"] for n, d in ev if n == "chunk")
    assert "38%" in text and "40%" not in text and "welcome a chat" not in text  # trimmed back, later sentences too
    trimmed = [d for n, d in ev if n == "trimmed"]
    assert len(trimmed) == 1 and "40%" in trimmed[0]["reason"]
    assert "40%" not in ev[-1][1]["text"]


def test_a_cv_number_passes_and_an_unsteered_pass_is_untouched(env):
    ev = stream(env, ["I cut ledger p99 by 38% with Redis. ", "I would welcome a chat."], **STEER)
    assert not [1 for n, _ in ev if n == "trimmed"] and "welcome a chat" in ev[-1][1]["text"]
    ev = stream(env, ["I cut costs by 40%. "])
    assert not [1 for n, _ in ev if n == "trimmed"]
