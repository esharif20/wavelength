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


def test_ad_lead_is_written_as_emphasise_and_need_not_be_in_the_letter(env):
    # Cover feel 2 D: a phrase selected in the job ad steers as "emphasise: <phrase>" in KEY PHRASES.
    n = cover.Note(env, UID, EID, {}, "I build systems.",
                   leads=[{"phrase": "I [build] systems", "keyword": "build", "source": "letter"},
                          {"phrase": "on-call [rota] for payments", "keyword": "on-call rota for payments", "source": "ad"},
                          {"phrase": "plain", "keyword": "plain", "source": "bogus"}])
    p = n.prompt()
    assert "I [build] systems" in p
    assert "emphasise: on-call rota for payments" in p
    assert [x["source"] for x in n.leads] == ["letter", "ad", "letter"]  # anything else is a letter lead
    assert cover.steering_block([{"phrase": "a [b]", "keyword": "b", "source": "ad"}], []).count("emphasise: a b") == 1


def test_cv_lead_is_written_as_draw_on(env):
    # Cover feel 2 (Lead review): a CV evidence line the owner selected is "draw on: <line>", not an ad phrase.
    n = cover.Note(env, UID, EID, {}, "I build systems.",
                   leads=[{"phrase": "Ran [Kubernetes] clusters", "keyword": "Ran Kubernetes clusters", "source": "cv"}])
    assert n.leads[0]["source"] == "cv"
    assert "draw on: Ran Kubernetes clusters" in cover.steering_block(n.leads, [])
    assert "emphasise:" not in cover.steering_block(n.leads, [])


def test_stream_route_takes_lead_source_letter_or_ad():
    c = TestClient(appmod.app)
    base = {"uid": UID, "event_id": EID, "prefix": "A.\n\n"}
    bad = c.post("/cover/stream", json={**base, "leads": [{"phrase": "a [b]", "keyword": "b", "source": "research"}]})
    assert bad.status_code == 422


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


# --- cover improve I1, I2, I4

def themes(*rows):
    return {"themes": [{"label": lab, "source": src, "evidence": [{"bullet_id": "b1", "text": "x"}] if ev else []}
                       for lab, src, ev in rows]}


def test_job_axes_come_first_and_never_offer_a_gap_theme(env, monkeypatch):
    with_fast(env, FastLLM(pieces=[LOOK]))
    ads = {
        "A": themes(("Go services", "requirement", 1), ("Redis caching", "requirement", 1), ("Japanese", "requirement", 0),
                    ("Series B", "research", 1), ("Open source", "research", 1)),
        "B": themes(("Pytest suites", "requirement", 1), ("On-call", "requirement", 1), ("Kubernetes", "requirement", 0)),
    }
    seen = {}
    for name, ax in ads.items():
        monkeypatch.setattr(parity.axes_mod, "cached", lambda note, ax=ax: ax)
        out = parity.lookahead(note(env), LETTER + name, [])
        dims = out["dims"]
        seen[name] = [d for d in dims if d.get("source") == "job"]
        assert [d["name"] for d in dims[:len(seen[name])]] == [d["name"] for d in seen[name]]  # first
        assert len(dims) <= 5 and all(d["source"] in ("job", "catalogue") for d in dims)
        assert len([d for d in dims if d["name"] == "emphasis"]) == 1  # the catalogue's emphasis yields to the job's
    assert seen["A"][0]["options"] == ["Go services", "Redis caching"] and seen["A"][1]["name"] == "company"
    assert [d["name"] for d in seen["B"]] == ["emphasis"] and seen["B"][0]["options"] == ["Pytest suites", "On-call"]
    assert "Japanese" not in str(seen) and "Kubernetes" not in str(seen)
    # the job axes are not cached with the model's part: a taken axis drops out on the next request
    monkeypatch.setattr(parity.axes_mod, "cached", lambda note: ads["A"])
    out = parity.lookahead(note(env), LETTER + "A", ["emphasis"])
    assert [d["name"] for d in out["dims"] if d["source"] == "job"] == ["company"]


def test_requirement_pins_ride_the_same_decisions_call_and_carry_evidence(env):
    d = FakeDecisions()
    with_decisions(env, d)
    out = parity.realize(note(env), CONTROLS[:1], SENTS, reqs=True)
    assert len(d.calls) == 1  # one call for controls and requirements
    assert len(out["reqs"]) == 3 and all(len(r.split()) <= 3 for r in out["reqs"])
    assert {(h["req"], h["i"]) for h in out["req_hits"]} == {(r, i) for r in range(3) for i in (3, 4)}
    assert any("meets:" in q["instructions"] for q in d.calls[0][1].values())
    for h in out["hits"] + out["req_hits"]:
        assert h["evidence"]["bullet_id"] and 0 < len(h["evidence"]["text"]) <= 160
    # cached pairs are not asked again; a new sentence asks only its own pairs
    parity.realize(note(env), CONTROLS[:1], SENTS, reqs=True)
    assert len(d.calls) == 1
    parity.realize(note(env), CONTROLS[:1], SENTS + [{"i": 5, "text": "A new one."}], reqs=True)
    assert len(d.calls) == 2 and len(d.calls[1][1]) == 1 + 3
    # without reqs the answer has no req fields
    assert "req_hits" not in parity.realize(note(env), CONTROLS[:1], SENTS)


def test_requirement_pins_stay_inside_the_meter(env):
    store = env.store
    d = FakeDecisions(tokens=50)
    env.decisions = decisions.Meter(d, store, monthly_micro_usd=1, user_share=1.0)  # nothing fits
    try:
        parity.realize(note(env), [], SENTS, reqs=True)
    except parity.Unavailable:
        pass
    assert d.calls == []  # the cap refused it before any call


# pfix (live 2026-12-06: /cover/lookahead gave 0 phrases on every call, dims only from the catalogue fill): the model wrote
# 'P: [care]' (the keyword alone), 'P: platform team' (no brackets) and 'D: confidence: assured' (one option).
LIVE_LETTER = ("I cut p99 latency of the ledger API by 38 percent by adding a Redis read-through cache. "
               "That work taught me to measure before changing anything, and I bring the same habit to payments. "
               "At Meridian Pay I built a Go service that reconciled 2k card payments per second with exactly-once writes. "
               "I would like to bring that care to your platform team.")
LIVE_RAW = ("P: [care]\nP: platform team\nP: exactly-once writes\n\nD: focus: Meridian Pay | ledger API | Go service\n"
            "D: emphasis: Go services for card payments | Redis cache\nD: confidence: assured\nD: tone: plain\nD: pace: brisk")


def test_parse_lookahead_reads_what_the_live_model_actually_writes():
    out = parity.parse_lookahead(LIVE_RAW, LIVE_LETTER, [])
    assert len(out["phrases"]) == 3, out
    assert "[care]" in out["phrases"][0] and "care" in out["phrases"][0].replace("[care]", "care")
    for ph in out["phrases"]:
        assert "[" in ph and "]" in ph
        plain = parity._words(ph.replace("[", " ").replace("]", " "))
        assert 2 <= len(plain) <= 8
        assert " ".join(plain) in " ".join(parity._words(LIVE_LETTER))
    # a catalogue axis the model named with one option keeps its place with the catalogue's own options
    conf = next(d for d in out["dims"] if d["name"] == "confidence")
    assert conf["options"] == ["modest", "assured"]
    assert [d["name"] for d in out["dims"]][:3] == ["focus", "emphasis", "confidence"]
    assert next(d for d in out["dims"] if d["name"] == "emphasis")["options"] == ["Go services for", "Redis cache"]


def test_the_lookahead_prompt_shows_the_line_format_with_brackets():
    assert "P: I built a [Go] service" in parity.LOOKAHEAD_SYSTEM


def test_lookahead_route_answers_empty_text_with_an_empty_menu_not_a_400(env):
    c = TestClient(appmod.app)
    r = c.post("/cover/lookahead", json={"uid": UID, "event_id": EID, "text": "  ", "taken": []})
    assert r.status_code == 200 and r.json() == {"phrases": [], "dims": []}


def test_a_phrase_longer_than_eight_words_is_cut_to_eight_around_its_keyword():
    out = parity.parse_lookahead("P: I would like to bring that care to your [platform] team", LIVE_LETTER, [])
    assert len(out["phrases"]) == 1
    ph = out["phrases"][0]
    assert "[platform]" in ph and len(ph.replace("[", "").replace("]", "").split()) == 8


def test_realize_logs_the_p_distribution_per_control_without_any_text(env, caplog):
    # pfix: "why did no pin appear" needs the p values Decisions returned, 0.8 being the pin line; never the sentences.
    import logging
    with_decisions(env, FakeDecisions())
    with caplog.at_level(logging.INFO, logger="tailor.parity"):
        parity.realize(note(env), CONTROLS, SENTS)
    line = next(r.getMessage() for r in caplog.records if "cover realize" in r.getMessage())
    assert "controls=2" in line and "rows=2" in line and "c1 n=2 max=0.9 min=0.9 pins=2" in line, line
    assert "I build systems" not in line and "me@example.org" not in line


# plook: reveal is a watched action (double click on the knob): live priority on the user's normal share, not pre.
def _priorities(env):
    seen = []
    real = env.fast.stream

    def stream(*a, **k):
        seen.append(k.get("priority"))
        return real(*a, **k)
    env.fast.stream = stream
    return seen


def test_lookahead_runs_at_pre_priority_unless_it_is_a_reveal(env, monkeypatch):
    monkeypatch.setitem(appmod.app.dependency_overrides, appmod.get_deps, lambda: env)
    with_fast(env, FastLLM(pieces=[LOOK]))
    seen = _priorities(env)
    c = TestClient(appmod.app)
    base = {"uid": UID, "event_id": EID, "taken": []}
    assert c.post("/cover/lookahead", json={**base, "text": LETTER}).status_code == 200
    assert c.post("/cover/lookahead", json={**base, "text": LETTER + " A.", "reveal": True}).status_code == 200
    assert c.post("/cover/lookahead", json={**base, "text": LETTER + " B.", "reveal": False}).status_code == 200
    assert seen == ["pre", "live", "pre"]
    assert c.post("/cover/lookahead", json={**base, "text": LETTER, "reveal": "yes please"}).status_code == 422


def test_the_lookahead_prompt_asks_for_exactly_three_phrases_and_one_to_three_are_kept():
    assert "exactly 3" in parity.LOOKAHEAD_SYSTEM
    one = parity.parse_lookahead("P: I build [payment] systems in Go\nD: tone: formal | plain", LETTER, [])
    assert len(one["phrases"]) == 1


def test_lookahead_logs_phrases_written_and_kept_and_dims_without_text(env, caplog):
    import logging
    raw = "P: I build [payment] systems in Go\nP: made up [words] never said\nP: My service [reconciled] 2k card payments\nD: tone: formal | plain\n"
    with_fast(env, FastLLM(pieces=[raw]))
    with caplog.at_level(logging.INFO, logger="tailor.parity"):
        parity.lookahead(note(env), LETTER, [])
    line = next(r.getMessage() for r in caplog.records if r.getMessage().startswith("cover lookahead"))
    assert "p_written=3" in line and "p_kept=2" in line and "dims=5" in line, line
    assert "payment" not in line
