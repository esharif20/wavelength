"""Cover feel D (brief cover-feel-1206): a saved letter showed a "Version 1" line and its first sentence twice. Serve,
save and the draft guard drop meta lines and a sentence that repeats one before it. Fictional fixtures."""
import cover
import letter
from tests.test_cover import StreamLLM, run, run_mode
from tests.test_draft_guard import serve, shown_of, text_of
from tests.test_tailoring import EID, UID, env  # noqa: F401  (fixture)

FIRST = "I developed a shipment tracker for Larkspur Freight that cut late deliveries by 12%."


def test_near_repeat_is_the_same_sentence_with_a_word_or_two_changed():
    a, b = letter.norm(FIRST), letter.norm(FIRST.replace("developed", "built"))
    assert letter.near(a, a) and letter.near(a, b)
    assert letter.near(a, letter.norm(FIRST.rstrip(".") + " in 2024."))
    assert not letter.near(a, letter.norm("I would welcome a conversation about the platform team at Larkspur Freight."))
    assert not letter.near(letter.norm("Thank you."), letter.norm("Thank you all."))  # short lines are not judged


def test_tidy_drops_labels_meta_and_a_repeated_sentence():
    saved = (f"Version 1\n\n{FIRST} {FIRST}\n\nThis draft keeps every fact.\n\n"
             "I led a team of four engineers on the routing service for the northern depots. "
             "I led a team of four engineers on the routing services for the northern depots.\n\n"
             "I would welcome a conversation.")
    assert cover.tidy(saved) == (f"{FIRST}\n\nI led a team of four engineers on the routing service for the northern depots.\n\nI would welcome a conversation.")


def test_tidy_drops_a_repeat_across_a_paragraph_break():
    assert cover.tidy(f"{FIRST}\n\n{FIRST}\n\nI would welcome a conversation.") == f"{FIRST}\n\nI would welcome a conversation."


def test_tidy_keeps_a_clean_letter_as_it_is():
    clean = f"{FIRST}\n\nI would welcome a conversation."
    assert cover.tidy(clean) == clean


def test_a_saved_letter_that_repeats_its_first_sentence_is_served_once(env):
    ev = serve(env, f"Version 1\n\n{FIRST} {FIRST.replace('developed', 'built')}\n\nI would welcome a conversation.")
    assert text_of(ev) == f"{FIRST}\n\nI would welcome a conversation."
    assert "Version" not in shown_of(ev)


def test_a_kept_letter_is_saved_without_labels_or_repeats(env):
    ev = run_mode(env, StreamLLM([]), "restore", prefix=f"Version 1\n\n{FIRST} {FIRST}\n\nI would welcome a conversation.")
    assert text_of(ev) == f"{FIRST}\n\nI would welcome a conversation."


def test_the_draft_guard_refuses_a_near_repeat(env):
    llm = StreamLLM([f"{FIRST} {FIRST.replace('developed', 'built')} I would welcome a conversation."])
    assert " ".join(text_of(run(env, llm)).split()) == f"{FIRST} I would welcome a conversation."
    assert letter.problem(FIRST.replace("developed", "built"), set(), {letter.norm(FIRST)}) == "repeat"


def test_a_paragraph_version_that_says_a_sentence_twice_says_it_once(env):
    import deps
    raw = f"{FIRST} {FIRST.replace('developed', 'built')}\n---\nI would welcome a conversation about the depot routing work."
    env.cover_llm = deps.Budgeted(StreamLLM([raw]), env.store, 100, name="cover")
    note = cover.Note(env, UID, EID, {}, "", mode="alts", after="")
    note.para = "I wrote the depot routing service in Go for Larkspur Freight across two regions."
    import json
    ev = [json.loads(r.split("data: ", 1)[1]) for r in cover.stream(note)]
    assert FIRST in ev[-1]["alts"]


def test_tidy_drops_a_near_repeat_anywhere_in_the_letter():
    later = "Earlier on, I built a self-hosted shipment tracker for Larkspur Freight that cut late deliveries by 12%."
    first = "In my last role I built a self-hosted shipment tracker for Larkspur Freight that cut late deliveries by 12%."
    text = f"{first} I led the routing team.\n\nI wrote the depot scheduler in Go.\n\n{later} I would welcome a conversation."
    assert cover.tidy(text) == f"{first} I led the routing team.\n\nI wrote the depot scheduler in Go.\n\nI would welcome a conversation."


def test_the_draft_guard_drops_a_near_repeat_two_paragraphs_on(env):
    first = "In my last role I built a self-hosted shipment tracker for Larkspur Freight that cut late deliveries by 12%."
    later = "Earlier on, I built a self-hosted shipment tracker for Larkspur Freight that cut late deliveries by 12%."
    llm = StreamLLM([f"{first}\n\nI wrote the depot scheduler in Go.\n\n{later} I would welcome a conversation."])
    assert "Earlier on" not in text_of(run(env, llm))
