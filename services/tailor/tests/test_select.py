"""Cover v7: select to steer. A selection in the letter or the job ad rewrites one or two sentences on the fast model,
streamed; an ad phrase with no evidence asks the gap question instead; locked text holds; UK spelling as it streams."""
import json

import cover
import deps
import selectsteer
from tests.test_cover import StreamLLM
from tests.test_fast import FastLLM, with_fast
from tests.test_tailoring import EID, UID, env  # noqa: F401  (fixture)

LETTER = ("I would like to join the payments team.\n\n"
          "I built a Go service that reconciled card payments with exactly-once writes. "
          "I also cut the latency of a ledger API with a Redis read-through cache.\n\n"
          "I would welcome a chat.")


def _run(env, pieces, prefix, para="", after="", themes=(), locked=None):
    env.cover_llm = deps.Budgeted(StreamLLM([]), env.store, 100, name="cover")
    f = FastLLM(pieces)
    with_fast(env, f)
    note = cover.Note(env, UID, EID, {}, prefix, mode="select", para=para, after=after, themes=list(themes), locked=locked)
    out = []
    for raw in cover.stream(note):
        name, data = raw.split("\n", 1)
        out.append((name.removeprefix("event: "), json.loads(data.removeprefix("data: "))))
    return out, f


def test_spans_split_sentences_with_offsets_and_paragraphs():
    got = selectsteer.spans(LETTER)
    assert [LETTER[a:b] for a, b, _ in got][:2] == ["I would like to join the payments team.",
                                                    "I built a Go service that reconciled card payments with exactly-once writes."]
    assert [p for _, _, p in got] == [0, 1, 1, 2]


def test_letter_words_rewrite_the_sentence_at_the_selection_streamed_in_uk_spelling(env):
    a = LETTER.index("I also cut")
    b = LETTER.index("\n\nI would welcome")
    para = LETTER[a:b]
    ev, f = _run(env, ["I specia", "lized in cutting ", "ledger latency with a Redis ", "read-through cache."],
                 LETTER[:a], para, LETTER[b:], themes=[{"span": "Redis read-through cache", "source": "letter"}])
    names = [n for n, _ in ev]
    assert names[0] == "scope" and ev[0][1] == {"start": a, "end": b}
    chunks = [d["text"] for n, d in ev if n == "chunk"]
    assert len(chunks) >= 2 and "specialised" in "".join(chunks) and "specialized" not in "".join(chunks)
    done = ev[-1][1]
    assert done["text"] == "I specialised in cutting ledger latency with a Redis read-through cache."
    assert done["scope"] == {"start": a, "end": b} and done["provider"] == "cerebras"
    assert isinstance(done["timing"]["first_ms"], int) and "micro_usd" in done
    p = f.prompts[0]
    # The fixed part (job and CV) leads, so the prompt cache can hit across selections; the task comes last.
    assert p.startswith("Job ad and CV bullets") and p.index("SENTENCES:") > p.index("Job ad and CV bullets")
    assert '"Redis read-through cache"' in p and "keep the marked words themselves" in p and "THEMES" not in p
    assert "jake" not in p.lower()  # redacted


def test_an_ad_phrase_without_evidence_asks_the_gap_question_and_calls_no_model(env):
    ev, f = _run(env, ["never"], LETTER, themes=[{"span": "Spanish fluency", "source": "ad"}])
    assert ev == [("done", {"gap": {"requirement": "Spanish fluency"}})]
    assert f.prompts == []


def test_an_ad_phrase_picks_the_nearest_sentence_of_a_finished_letter_and_uses_its_evidence(env):
    ev, f = _run(env, ["I added a Redis read-through cache that cut ledger API latency by 38%."], LETTER,
                 themes=[{"span": "Redis read-through cache for API latency", "source": "ad"}])
    start, end = ev[0][1]["start"], ev[0][1]["end"]
    assert ev[0][0] == "scope" and "Redis" in LETTER[start:end] and "payments team" not in LETTER[start:end]
    done = ev[-1][1]
    assert done["evidence"] and "38%" in done["text"]
    assert "using only this evidence" in f.prompts[0] and "Redis read-through cache" in f.prompts[0]


def test_locked_sentences_are_never_picked(env):
    locked = ["I also cut the latency of a ledger API with a Redis read-through cache."]
    ev, _ = _run(env, ["New sentence."], LETTER, themes=[{"span": "Redis read-through cache for API latency", "source": "ad"}],
                 locked=locked)
    s, e = ev[0][1]["start"], ev[0][1]["end"]
    assert "Redis" not in LETTER[s:e]
    a = LETTER.index("I also cut")
    ev, _ = _run(env, ["x"], LETTER[:a], locked[0], LETTER[a + len(locked[0]):],
                 themes=[{"span": "Redis", "source": "letter"}], locked=locked)
    assert ev == [("done", {"refused": "locked"})]


def test_an_unchanged_sentence_is_refused_not_shown_as_a_rewrite(env):
    a = LETTER.index("I also cut")
    b = LETTER.index("\n\nI would welcome")
    para = LETTER[a:b]
    ev, f = _run(env, [para], LETTER[:a], para, LETTER[b:], themes=[{"span": "Redis read-through cache", "source": "letter"}])
    assert ev[-1] == ("done", {"refused": "no change"})
    assert "never return them unchanged" in f.prompts[0] and "lead with them" in f.prompts[0]


def test_an_ad_phrase_on_a_finished_letter_costs_one_embedder_call_then_none(env):
    selectsteer._VECS.clear()
    calls = []
    real = env.embedder.embed
    env.embedder.embed = lambda texts: calls.append(len(texts)) or real(texts)
    themes = [{"span": "Redis read-through cache for API latency", "source": "ad"}]
    _run(env, ["I added a Redis read-through cache that cut ledger API latency by 38%."], LETTER, themes=themes)
    first = [c for c in calls]
    calls.clear()
    _run(env, ["I added a Redis read-through cache that cut ledger API latency by 38%."], LETTER, themes=themes)
    # One call for the selection's texts (phrase, requirements, letter sentences) and one for the CV bullets (the
    # fixture stores no bullet vectors); the second time only the bullets (a fresh note), never the letter again.
    assert len(first) == 2 and 6 in first
    assert calls == [6]


def test_a_research_hook_picks_the_nearest_sentence_as_an_angle_not_a_claim(env):
    ev, f = _run(env, ["Acme moves card payments for 4,000 shops, which is why I built reconciliation that never drops one."],
                 LETTER, themes=[{"span": "Acme reconciles card payments for 4,000 shops", "source": "research"}])
    s, e = ev[0][1]["start"], ev[0][1]["end"]
    assert ev[0][0] == "scope" and "card payments" in LETTER[s:e]
    assert "as understanding, never as something the applicant did" in f.prompts[0]
    assert ev[-1][1].get("text")


def test_warm_embeds_the_letter_so_the_first_ad_phrase_embeds_only_the_phrase(env):
    selectsteer._VECS.clear()
    note = cover.Note(env, UID, EID, {}, LETTER, mode="select")
    selectsteer.warm(note, LETTER)
    calls = []
    real = env.embedder.embed
    env.embedder.embed = lambda texts: calls.append(list(texts)) or real(texts)
    _run(env, ["I added a Redis read-through cache that cut ledger API latency by 38%."], LETTER,
         themes=[{"span": "a Redis read-through cache to cut API latency", "source": "ad"}])
    sel = [c for c in calls if "a Redis read-through cache to cut API latency" in c]
    assert sel == [["a Redis read-through cache to cut API latency"]]
