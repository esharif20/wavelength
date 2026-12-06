"""Lane clen: a cover letter is finite. Live wl-e2e: the saved letter grew to 794 words with no closing after repeated
sessions, as each top-up continued a letter that had already ended. Fictional fixtures only."""
import json

import pytest

import cover
import letter
from tests.test_cover import StreamLLM, run
from tests.test_prewrite import fresh_cache  # noqa: F401  (fixture)
from tests.test_fast import FastLLM, with_fast
from tests.test_tailoring import EID, UID, env  # noqa: F401  (fixture)

WORDS = ["harbour", "ledger", "orchid", "lantern", "meadow", "copper", "willow", "falcon", "quarry", "ember", "glacier",
         "thistle", "pebble", "saffron", "beacon", "juniper", "marble", "nettle", "otter", "tundra"]


def sentence(i: int) -> str:
    """Ten words, each sentence different (the guard drops a sentence the letter already has)."""
    a, b, c = WORDS[i % 20], WORDS[(i // 20) % 20], WORDS[(i * 7 + 3) % 20]
    return f"I mapped the {a} queue and {b} index near {c}."


def body(n_words: int) -> str:
    return " ".join(sentence(i) for i in range(n_words // 10))


def test_the_target_is_the_structure_total_and_the_cap_is_15_percent_over():
    assert letter.target(0.5) == 500 and letter.cap(0.5) == 575
    assert letter.target(0.0) == 380 and letter.target(1.0) == 620  # structure() asks for the same top
    assert f"{letter.target(1.0)} words" in letter.structure(1.0)


def test_a_letter_at_its_target_gets_no_continuation_and_no_model_call(env):
    llm = StreamLLM(["I would also like to add more. "])
    full = body(500)
    ev = run(env, llm, prefix=full)
    assert llm.prompts == [] and [n for n, _ in ev] == ["done"]
    done = ev[-1][1]
    assert done["full"] is True and done["text"] == full.strip()
    assert done["letter"]["target"] == 500 and done["letter"]["cap"] == 575


def test_a_continuation_stops_at_the_cap_and_never_sends_a_sentence_past_it(env):
    prefix = body(480) + " "
    llm = StreamLLM([sentence(100 + i) + " " for i in range(30)])
    ev = run(env, llm, prefix=prefix)
    done = ev[-1][1]
    assert letter.words(done["text"]) <= 575 and letter.words(done["text"]) > 560
    assert done["full"] is True
    assert llm.closed  # the model stream was closed once the cap was reached, not read to its end
    assert llm.pulled < 30


def test_a_continuation_is_asked_to_close_within_the_words_left(env):
    llm = StreamLLM(["I would welcome a conversation."])
    ev = run(env, llm, prefix=body(300) + " ")
    p = llm.prompts[0]
    assert "at most 200 more words" in p and "closing paragraph" in p
    assert ev[-1][1]["full"] is False


def test_a_prewrite_of_a_full_letter_makes_no_call(env):
    f = FastLLM(pieces=["More words."])
    with_fast(env, f)
    out = list(cover.stream(cover.Note(env, UID, EID, {}, body(520), mode="prewrite")))
    assert json.loads(out[0].split("data: ", 1)[1]) == {"prewritten": False, "reason": "full"} and f.prompts == []


@pytest.mark.parametrize("length", [0.0, 1.0])
def test_the_cap_follows_the_length_dial(env, length):
    llm = StreamLLM([sentence(200 + i) + " " for i in range(80)])
    ev = run(env, llm, prefix=body(100) + " ", dials={"length": length})
    assert letter.words(ev[-1][1]["text"]) <= letter.cap(length)
