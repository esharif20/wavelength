"""Spaceship parity, server half: steering blocks, lookahead, links, relevance, realize, the Decisions meter."""
import pytest
from fastapi.testclient import TestClient

import app as appmod
import cover
import decisions
import deps
import fast
import parity
from llm import LLMError
from tests.fakes import MemStore
from tests.test_cover import NOTE, StreamLLM
from tests.test_fast import FastLLM, with_fast
from tests.test_tailoring import EID, UID, env  # noqa: F401  (fixture)

LETTER = "I build payment systems in Go. My service reconciled 2k card payments per second. I would welcome a chat."


@pytest.fixture(autouse=True)
def _clear():
    for c in (parity._LOOK, parity._LINKS, parity._REL, parity._REAL):
        c.d.clear()


class FakeDecisions:
    """Decisions stand-in: scores by a function of the question key, counts tokens."""

    def __init__(self, fail=False, tokens=500, error=None):
        self.fail, self.tokens, self.calls, self.error = fail, tokens, [], error or decisions.Refused("decisions 500")

    def ask(self, text, questions):
        self.calls.append((text, questions))
        if self.fail:
            raise self.error
        out = {}
        for k, q in questions.items():
            out[k] = {"type": "score", "score": 3, "probabilities": {}, "legend": {}, "confidence": 1} \
                if q["type"] == "score" else {"type": "noul", "noul": 0.9, "confidence": 1}
        return out, self.tokens


def with_decisions(env, client, **kw):
    env.decisions = decisions.Meter(client, env.store, **kw)
    return env


def note(env):
    return cover.Note(env, UID, EID, {}, "")


# --- steering blocks

def test_steering_blocks_only_when_non_empty_and_control_line_is_golden(env):
    bare = cover.Note(env, UID, EID, {}, "I build systems.").prompt()
    assert "KEY PHRASES" not in bare and "CONTROLS" not in bare
    n = cover.Note(env, UID, EID, {}, "I build systems.",
                   leads=[{"phrase": "I [build] systems", "keyword": "build"}],
                   controls=[{"dimension": "tone", "value": "warm", "strength": "strong"},
                             {"dimension": "pace", "value": "brisk", "strength": "bogus"}])
    p = n.prompt()
    assert "KEY PHRASES" in p and "I [build] systems" in p and "CONTROLS" in p
    assert "tone: warm (strong)" in p and "pace: brisk (moderate)" in p  # strength snapped
    assert p.index("CONTROLS") < p.index("The note so far")  # steering before the changing prefix
    only_leads = cover.Note(env, UID, EID, {}, "I build.", leads=[{"phrase": "I [build]", "keyword": "build"}]).prompt()
    assert "KEY PHRASES" in only_leads and "CONTROLS" not in only_leads
    assert cover.control_line({"dimension": "focus", "value": "Acme", "strength": "slight"}) == "focus: Acme (slight)"


def test_stream_route_validates_leads_and_controls():
    c = TestClient(appmod.app)
    base = {"uid": UID, "event_id": EID, "prefix": "A.\n\n"}
    assert c.post("/cover/stream", json={**base, "leads": [{"phrase": "x" * 201, "keyword": "x"}]}).status_code == 422
    assert c.post("/cover/stream", json={**base, "controls": [{"dimension": "tone", "value": "w", "strength": "huge"}]}).status_code == 422
    five = [{"phrase": "a [b]", "keyword": "b"}] * 6
    assert c.post("/cover/stream", json={**base, "leads": five}).status_code == 422


# --- lookahead

LOOK = ("P: I build [payment] systems in Go\nP: made up [words] never said\n"
        "D: tone: formal | friendly | plain\nD: focus: Acme | the ledger project\nD: pace: brisk | measured\n"
        "D: warmth: reserved | warm\nD: bogus: a | b\nD: confidence: modest | assured | extra\n")


def test_parse_lookahead_keeps_verbatim_phrases_and_catalogue_dims_and_fills():
    out = parity.parse_lookahead(LOOK, LETTER, ["warmth"])
    assert out["phrases"] == ["I build [payment] systems in Go"]
    names = [d["name"] for d in out["dims"]]
    assert names[:3] == ["tone", "focus", "pace"] and "warmth" not in names and "bogus" not in names
    assert len(out["dims"]) == 5 and all(2 <= len(d["options"]) <= 5 for d in out["dims"])
    assert next(d for d in out["dims"] if d["name"] == "focus")["options"] == ["Acme", "the ledger project"]


def test_lookahead_is_one_redacted_cerebras_call_cached_by_text_and_taken(env):
    f = FastLLM(pieces=[LOOK])
    with_fast(env, f)
    n = note(env)
    a = parity.lookahead(n, LETTER + " Mail a@b.example.", [])
    b = parity.lookahead(n, LETTER + " Mail a@b.example.", [])
    assert a == b and len(f.prompts) == 1
    assert "a@b.example" not in f.prompts[0] and f.temps == [0.3]
    parity.lookahead(n, LETTER + " Mail a@b.example.", ["tone"])
    assert len(f.prompts) == 2  # taken is part of the key


def test_lookahead_without_the_gate_or_over_the_cap_is_unavailable(env):
    with pytest.raises(parity.Unavailable):
        parity.lookahead(note(env), LETTER, [])
    with_fast(env, FastLLM(pieces=[LOOK]), monthly=1)
    with pytest.raises(parity.Unavailable) as e:
        parity.lookahead(note(env), LETTER, [])
    assert str(e.value) == "cap"


# --- links and relevance

def test_links_use_decisions_then_bge_when_it_fails(env):
    d = FakeDecisions()
    with_decisions(env, d)
    out = parity.links(note(env), LETTER, {"kind": "tip", "text": "Redis cut p99."})
    assert out["scores"] == [{"i": 0, "s": 1.0}, {"i": 1, "s": 1.0}, {"i": 2, "s": 1.0}]
    assert len(d.calls) == 1
    parity.links(note(env), LETTER, {"kind": "tip", "text": "Redis cut p99."})
    assert len(d.calls) == 1  # cached
    d2 = FakeDecisions(fail=True)
    with_decisions(env, d2)
    out = parity.links(note(env), LETTER, {"kind": "box", "text": "payment systems"})
    assert [x["i"] for x in out["scores"]] == [0, 1, 2]
    assert out["scores"][0]["s"] > out["scores"][2]["s"]  # bge: the sentence that shares words scores higher
    assert all(0 <= x["s"] <= 1 for x in out["scores"])


def test_links_without_decisions_never_calls_a_model(env):
    n = note(env)
    out = parity.links(n, LETTER, {"kind": "tip", "text": "Go payments."})
    assert len(out["scores"]) == 3


def test_links_window_is_the_last_20_and_keeps_original_indices(env):
    text = " ".join(f"Sentence number {k} here." for k in range(25))
    out = parity.links(note(env), text, {"kind": "tip", "text": "More."})
    assert [x["i"] for x in out["scores"]] == list(range(5, 25))


def test_relevance_decisions_and_bge(env):
    with_decisions(env, FakeDecisions())
    out = parity.relevance(note(env), LETTER, "I build payment systems.", ["I [build] systems"])
    assert out == {"scores": [1.0]}
    with_decisions(env, FakeDecisions(fail=True))
    out = parity.relevance(note(env), LETTER, "My service paid in Go.", ["a [Go] service", "unrelated [zebra] crossing"])
    assert out["scores"][0] > out["scores"][1]


# --- realize

CONTROLS = [{"dimension": "tone", "value": "warm", "strength": "strong"}, {"dimension": "pace", "value": "brisk", "strength": "slight"}]
SENTS = [{"i": 3, "text": "I build systems."}, {"i": 4, "text": "Reach me at me@example.org or 07700 900123."}]


def test_realize_is_one_decisions_call_for_all_pairs_and_caches_pairs(env):
    d = FakeDecisions()
    with_decisions(env, d)
    out = parity.realize(note(env), CONTROLS, SENTS)
    assert len(out["hits"]) == 4 and {(h["control"], h["i"]) for h in out["hits"]} == {(0, 3), (0, 4), (1, 3), (1, 4)}
    assert len(d.calls) == 1 and all(h["p"] == 0.9 for h in out["hits"])
    assert "me@example.org" not in d.calls[0][0] and "07700 900123" not in d.calls[0][0]
    parity.realize(note(env), CONTROLS, SENTS)
    assert len(d.calls) == 1
    parity.realize(note(env), CONTROLS, SENTS + [{"i": 5, "text": "A new sentence."}])
    assert len(d.calls) == 2 and len(d.calls[1][1]) == 2  # only the new row, for both controls


def test_realize_falls_back_to_one_redacted_cerebras_call(env):
    f = FastLLM(pieces=["c1 s1 yes\nc1 s2 partly\nc2 s1 no\nc2 s2 yes\n"])
    with_fast(env, f)
    with_decisions(env, FakeDecisions(fail=True))
    out = parity.realize(note(env), CONTROLS, SENTS)
    got = {(h["control"], h["i"]): h["p"] for h in out["hits"]}
    assert got == {(0, 3): 0.9, (0, 4): 0.5, (1, 3): 0.1, (1, 4): 0.9}
    assert len(f.prompts) == 1 and "me@example.org" not in f.prompts[0] and "07700 900123" not in f.prompts[0]


def test_realize_with_nothing_available_is_unavailable(env):
    with pytest.raises(parity.Unavailable):
        parity.realize(note(env), CONTROLS, SENTS)


# --- the Decisions meter

def test_meter_reserves_settles_on_usage_and_stops_at_the_cap():
    store = MemStore()
    d = FakeDecisions(tokens=50)
    m = decisions.Meter(d, store, monthly_micro_usd=100, user_share=1.0)  # 50 tokens = 15 micro-USD
    q = {"s1": {"type": "score", "instructions": "x", "criteria": ["a"]}}
    m.ask("u1", "hello", q)
    month = next(v["micro_usd"] for k, v in store.months.items() if k.startswith("decisions_month_"))
    assert month == 15
    for _ in range(10):
        try:
            m.ask("u1", "hello", q)
        except fast.Fallback as e:
            assert e.reason == "cap"
            break
    else:
        pytest.fail("never capped")
    assert next(v["micro_usd"] for k, v in store.months.items() if k.startswith("decisions_month_")) <= 100


def test_meter_a_failed_call_costs_nothing_and_a_user_share_binds():
    store = MemStore()
    m = decisions.Meter(FakeDecisions(fail=True), store, monthly_micro_usd=1_000_000, user_share=0.00001)
    q = {"s1": {"type": "score", "instructions": "x", "criteria": ["a"]}}
    with pytest.raises(fast.Fallback) as e:
        m.ask("u1", "hello", q)
    assert e.value.reason == "cap"  # 100 micro-USD a day cannot hold the reservation
    m2 = decisions.Meter(FakeDecisions(fail=True), store, monthly_micro_usd=1_000_000, user_share=1.0)
    with pytest.raises(fast.Fallback) as e:
        m2.ask("u2", "hello", q)
    assert e.value.reason == "error"
    assert all(v["micro_usd"] == 0 for v in store.months.values())


def test_from_env_needs_the_key():
    assert decisions.from_env(MemStore(), {}) is None
    m = decisions.from_env(MemStore(), {"AI_STUDIO_KEY": "k", "DECISIONS_MONTHLY_MICRO_USD": "7"})
    assert m.monthly == 7 and m.user_share == 0.115


# --- the routes

def test_routes_map_refusals_and_missing_notes(env, monkeypatch):
    monkeypatch.setitem(appmod.app.dependency_overrides, appmod.get_deps, lambda: env)
    c = TestClient(appmod.app)
    r = c.post("/cover/lookahead", json={"uid": UID, "event_id": EID, "text": LETTER, "taken": []})
    assert r.status_code == 503 and r.json()["code"] == "model_unavailable"
    with_fast(env, FastLLM(pieces=[LOOK]))
    r = c.post("/cover/lookahead", json={"uid": UID, "event_id": EID, "text": LETTER, "taken": []})
    assert r.status_code == 200 and set(r.json()) == {"phrases", "dims"} and len(r.json()["dims"]) <= 5
    r = c.post("/cover/links", json={"uid": UID, "event_id": EID, "text": LETTER, "focus": {"kind": "tip", "text": "Go."}})
    assert r.status_code == 200 and r.json()["scores"]
    r = c.post("/cover/relevance", json={"uid": UID, "event_id": EID, "text": LETTER, "tip": "Go.", "leads": ["a [Go] b"]})
    assert r.status_code == 200 and len(r.json()["scores"]) == 1
    r = c.post("/cover/realize", json={"uid": UID, "event_id": EID, "controls": CONTROLS, "sentences": []})
    assert r.status_code == 200 and r.json() == {"hits": []}
    r = c.post("/cover/links", json={"uid": "nobody", "event_id": EID, "text": LETTER, "focus": {"kind": "tip", "text": "Go."}})
    assert r.status_code == 404
    r = c.post("/cover/links", json={"uid": UID, "event_id": EID, "text": LETTER, "focus": {"kind": "nope", "text": "x"}})
    assert r.status_code == 422


def test_meter_charges_the_worst_case_when_billing_is_unknown():
    q = {"s1": {"type": "score", "instructions": "x", "criteria": ["a"]}}
    # No usage in the reply, a timeout, an unreadable answer: each may have been billed, so none settles at 0.
    for client in (FakeDecisions(tokens=None), FakeDecisions(fail=True, error=LLMError("decisions request failed: ReadTimeout")),
                   FakeDecisions(fail=True, error=LLMError("decisions answer unreadable"))):
        store = MemStore()
        m = decisions.Meter(client, store, monthly_micro_usd=10_000, user_share=1.0)
        try:
            m.ask("u1", "hello", q)
        except fast.Fallback:
            pass
        spent = next(v["micro_usd"] for k, v in store.months.items() if k.startswith("decisions_month_"))
        assert spent > 0
        for _ in range(5000):  # the probe: the cap must stop it
            try:
                m.ask("u1", "hello", q)
            except fast.Fallback as e:
                if e.reason == "cap":
                    break
        else:
            pytest.fail("never capped")


def test_realize_refuses_a_repeated_sentence_index_and_long_items(env, monkeypatch):
    monkeypatch.setitem(appmod.app.dependency_overrides, appmod.get_deps, lambda: env)
    d = FakeDecisions()
    with_decisions(env, d)
    c = TestClient(appmod.app)
    two = [{"i": 0, "text": "One."}, {"i": 0, "text": "Two."}]
    assert c.post("/cover/realize", json={"uid": UID, "event_id": EID, "controls": CONTROLS, "sentences": two}).status_code == 422
    assert d.calls == []
    assert c.post("/cover/lookahead", json={"uid": UID, "event_id": EID, "text": LETTER, "taken": ["x" * 65]}).status_code == 422
    assert c.post("/cover/relevance", json={"uid": UID, "event_id": EID, "tip": "Go.", "leads": ["x" * 201]}).status_code == 422
