# Cover feel 3 F (owner's recording 2026-12-06): steered passes restated the letter, seams read "This I ..." and
# "... and This setup ...", and paragraph 1 ran to about 200 words.
import cover
from tests.test_cover import StreamLLM, run
from tests.test_tailoring import env  # noqa: F401  (fixture)

PREFIX = ("I build payment systems in Go at a small bank. My service reconciles 2k card payments per second.\n\n"
          "Last year I moved our ledger onto streams, and")


def test_a_continuation_is_told_what_is_already_said_and_which_cv_evidence_is_unused():
    said = cover.already_said(PREFIX)
    assert said == ["I build payment systems in Go at a small bank.", "My service reconciles 2k card payments per second."]
    bullets = ["Built payment systems in Go reconciling 2k card payments per second", "Cut ledger p99 by 38% with Redis",
               "Led a team of 4 engineers on the Kafka migration"]
    assert cover.unused_evidence(bullets, PREFIX) == bullets[1:]


def test_the_prompt_of_a_steered_continuation_lists_already_said_and_unused_evidence(env):
    llm = StreamLLM([" this cut settlement time by a third."])
    run(env, llm, prefix=PREFIX)
    prompt = llm.prompts[0]
    assert "ALREADY SAID (do not restate" in prompt
    assert "- My service reconciles 2k card payments per second." in prompt
    assert "CV evidence the letter has not used yet" in prompt
    assert f"about {cover.PARA_MAX_WORDS} words" in prompt
    # After the prefix: the bytes before it stay the same between passes.
    assert prompt.index("The note so far") < prompt.index("ALREADY SAID")


def test_a_pass_joining_mid_sentence_lowercases_a_common_opener():
    assert cover.seam("Last year I moved our ledger onto streams, and", "This setup cut settlement by a third.") == \
        "this setup cut settlement by a third."
    assert cover.seam("Last year I moved our ledger onto streams, and", "I cut settlement by a third.") == "I cut settlement by a third."
    assert cover.seam("Last year I moved our ledger onto streams.", "This cut settlement.") == "This cut settlement."
    assert cover.seam("I use", "Kafka daily.") == "Kafka daily."


def test_the_stream_joins_a_mid_sentence_prefix_cleanly(env):
    ev = run(env, StreamLLM([" This setup cut settlement time by a third. I would like to talk."]), prefix=PREFIX)
    text = "".join(d["text"] for n, d in ev if n == "chunk")
    assert text.startswith(" this setup cut settlement time by a third.")


def test_paragraphs_close_near_90_words_and_at_a_new_topic():
    long = ["One two three four five six seven eight nine ten eleven twelve thirteen fourteen fifteen."] * 6  # 90 words
    assert cover.breaks_para(long, "Another sentence here.")
    assert not cover.breaks_para(long[:3], "Another sentence here.")
    assert cover.breaks_para(long[:3], "Before that, I built a Go service.")
    assert not cover.breaks_para(long[:2], "Before that, I built a Go service.")


def test_a_long_first_draft_paragraph_is_split(env):
    tools = ["Go", "Rust", "Kafka", "Redis", "Postgres", "Python", "Terraform"]
    body = " ".join(f"In project {k} I used {t} to cut a nightly batch job from {k + 3} hours down to {k} minutes." for k, t in enumerate(tools, 1))
    ev = run(env, StreamLLM([body + "\n\nThanks for reading."]))
    done = ev[-1][1]["text"]
    paras = done.split("\n\n")
    assert len(done.split()) > 100 and len(paras) >= 3
    assert all(len(p.split()) <= cover.PARA_MAX_WORDS for p in paras), [len(p.split()) for p in paras]
