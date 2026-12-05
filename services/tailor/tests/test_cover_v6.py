"""Cover v6: one call per knob rest writes one continuation per fan spoke, each with different material."""
import json

import cover
import deps
import spokes
from tests.test_cover import StreamLLM
from tests.test_fast import FastLLM, with_fast
from tests.test_tailoring import EID, UID, env  # noqa: F401  (fixture)

BEFORE = "Dear team,\n\nI build payment systems in Go. "
REST = "I would welcome a chat."


def _spokes(env, fast_pieces, **kw):
    env.cover_llm = deps.Budgeted(StreamLLM([]), env.store, 100, name="cover")
    f = FastLLM(fast_pieces)
    with_fast(env, f)
    out = []
    note = cover.Note(env, UID, EID, {}, BEFORE, mode="spokes", para=REST, after="", **kw)
    for raw in cover.stream(note):
        name, data = raw.split("\n", 1)
        out.append((name.removeprefix("event: "), json.loads(data.removeprefix("data: "))))
    return out, f, note


def test_materials_are_unused_lines_an_answer_first_and_labelled(env):
    env.store.docs["profile_evidence/" + UID] = {"answers": {"a1b2c3d4e5f60718": {
        "text": "Ran the weekly on-call rota for the payments team", "requirement": "on-call", "created_at": "2026-12-04"}}}
    note = cover.Note(env, UID, EID, {}, BEFORE, mode="spokes", para=REST)
    import axes
    mats = spokes.materials(note, axes.cached(note), BEFORE + REST)
    assert 0 < len(mats) <= spokes.SPOKES
    assert mats[0]["kind"] == "answer"
    assert all(len(m["label"].split()) <= 3 for m in mats) and len({m["label"] for m in mats}) == len(mats)
    assert len({m["id"] for m in mats}) == len(mats)


def test_one_fast_call_gives_one_continuation_per_spoke_redacted_and_measured(env):
    env.fast = None
    note0 = cover.Note(env, UID, EID, {}, BEFORE, mode="spokes", para=REST)
    import axes
    n = len(spokes.materials(note0, axes.cached(note0), BEFORE + REST))
    pieces = ["\n---\n".join(f"{k + 1}. Version {k} about Kubernetes clusters, Redis caches and {k} ledgers." for k in range(n))]
    ev, f, _ = _spokes(env, pieces)
    done = ev[-1][1]
    assert ev[-1][0] == "done" and len(f.prompts) == 1  # one call for every spoke
    assert "MATERIAL:" in f.prompts[0] and "jake" not in f.prompts[0].lower()
    assert n >= 2 and len(done["spokes"]) >= 1 and len(done["spokes"]) + done["dropped"] == n
    for s in done["spokes"]:
        assert s["text"] and not s["text"].startswith(("1.", "2.")) and isinstance(s["values"], dict)
    assert done["best"] == (done["spokes"][0]["id"] if done["spokes"] else None)


def test_a_spoke_that_does_not_move_the_paragraph_is_dropped(env):
    ev, _, _ = _spokes(env, ["\n---\n".join([REST] * spokes.SPOKES)])
    done = ev[-1][1]
    assert done["spokes"] == [] and done["dropped"] >= 1 and done["refused"]


def test_no_fast_model_refuses_without_a_call(env):
    env.cover_llm = deps.Budgeted(StreamLLM([]), env.store, 100, name="cover")
    env.fast = None
    ev = [r for r in cover.stream(cover.Note(env, UID, EID, {}, BEFORE, mode="spokes", para=REST))]
    assert '"refused": "off"' in ev[-1]


def test_company_material_is_the_best_hook_and_a_role_fact_not_yet_in_the_letter(env):
    note = cover.Note(env, UID, EID, {}, BEFORE, mode="spokes", para=REST)
    req = (note.reqs or ["Build payment services in Go"])[0]
    note.reqs = [req]
    note.facts = [
        {"section": "competitors", "text": f"Unlike its rivals it lets teams {req.lower()}", "sources": ["https://example.com/a"]},
        {"section": "role", "text": "The team owns the card ledger end to end", "sources": ["https://example.com/b"]},
        {"section": "news", "text": "Opened an office in Lisbon", "sources": ["https://example.com/c"]},
    ]
    got = spokes.company_materials(note, BEFORE + REST)
    assert [(m["id"], m["label"]) for m in got] == [("fact:0", "Why here"), ("fact:1", "The role")]
    # Already said in the letter: not offered again.
    assert [m["id"] for m in spokes.company_materials(note, BEFORE + "The team owns the card ledger end to end.")] == ["fact:0"]


def test_a_line_used_elsewhere_in_the_letter_is_still_a_spoke_but_not_one_this_paragraph_says(env):
    import axes
    note = cover.Note(env, UID, EID, {}, BEFORE, mode="spokes", para=REST)
    ax = axes.cached(note)
    lines = [t for _, t, _ in note.bullet_vectors() if t.strip()]
    whole = BEFORE + " ".join(lines) + " " + REST  # a letter that uses every CV line
    assert spokes.materials(note, ax, whole, here=REST)  # used elsewhere: still offered
    here = " ".join(t.rstrip(".") + "." for t in lines)
    got = spokes.materials(note, ax, whole, here=here)
    assert all(m["kind"] != "cv" for m in got)  # every line is in the paragraph being rewritten


def test_an_empty_rest_asks_nothing(env):
    env.cover_llm = deps.Budgeted(StreamLLM([]), env.store, 100, name="cover")
    f = FastLLM([])
    with_fast(env, f)
    ev = list(cover.stream(cover.Note(env, UID, EID, {}, BEFORE, mode="spokes", para="")))
    assert '"refused": "nothing after the knob"' in ev[-1] and not f.prompts
