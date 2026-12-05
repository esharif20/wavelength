import datetime as dt
"""Cover budget: pre-written stops, single use, provider-independent; snapped dials; a stable prompt prefix."""
import json
import threading
import time

import pytest

import cover
import deps
from tests.test_cover import StreamLLM, run
from tests.test_fast import FastLLM, with_fast
from tests.test_tailoring import EID, UID, env  # noqa: F401  (fixture)

KEPT = "I build payment systems in Go.\n\n"


@pytest.fixture(autouse=True)
def fresh_cache(monkeypatch):
    monkeypatch.setattr(cover, "PREWRITTEN", cover._Prewritten())


def prewrite(env, dials=None, cap=100, llm=None):
    env.cover_llm = deps.Budgeted(llm or StreamLLM(["Gemini wrote this."]), env.store, cap, name="cover")
    out = list(cover.stream(cover.Note(env, UID, EID, dials or {}, KEPT, mode="prewrite")))
    assert len(out) == 1 and out[0].startswith("event: done")
    return json.loads(out[0].split("data: ", 1)[1])


def test_a_prewritten_stop_is_served_once_with_no_model_call(env):
    f = FastLLM(pieces=["Pre-written: I shipped it."])
    with_fast(env, f)
    assert prewrite(env) == {"prewritten": True, "provider": "cerebras", "text": "Pre-written: I shipped it.",
                             "timing": pytest.approx({"total_ms": 0}, abs=500)}
    # Asked again before a stream takes it (a hover, then the release's preview): the same text, no second call.
    assert prewrite(env) == {"prewritten": True, "provider": "cache", "text": "Pre-written: I shipped it."} and len(f.prompts) == 1
    gemini = StreamLLM(["never used"])
    ev = run(env, gemini, prefix=KEPT)
    done = ev[-1][1]
    assert done["provider"] == "cache" and "Pre-written" in done["text"] and len(f.prompts) == 1
    assert gemini.prompts == [] if hasattr(gemini, "prompts") else True
    # A rewrite is checked once the letter settles (POST /cover/check), not in the stream.
    assert not any(n == "check" for n, _ in ev)
    # Single use: asking again for the same stop is a fresh continuation (a drag back wants a new one).
    assert run(env, StreamLLM(["x."]), prefix=KEPT)[-1][1]["provider"] == "cerebras" and len(f.prompts) == 2


def test_a_release_during_the_prewrite_waits_for_it_instead_of_paying_twice(env):
    gate_open = threading.Event()
    f = FastLLM(pieces=["Slow but paid once."])
    orig = f.stream

    def slow(*a, **k):
        it = orig(*a, **k)

        def gen():
            gate_open.wait(2)
            yield from it
        return gen()
    f.stream = slow
    with_fast(env, f)
    t = threading.Thread(target=lambda: prewrite(env))
    t.start()
    time.sleep(0.05)
    threading.Timer(0.2, gate_open.set).start()
    done = run(env, StreamLLM(["unused"]), prefix=KEPT)[-1][1]
    t.join()
    assert done["provider"] == "cache" and len(f.prompts) == 1


def test_another_stop_is_another_entry_and_dials_within_a_band_are_the_same_stop(env):
    f = FastLLM(pieces=["Warm one."])
    with_fast(env, f)
    prewrite(env, dials={"warmth": 0.9})
    # 0.7 and 0.9 are both "warm": the same prompt, so the same pre-written text.
    assert run(env, StreamLLM(["x."]), prefix=KEPT, dials={"warmth": 0.7})[-1][1]["provider"] == "cache"
    prewrite(env, dials={"warmth": 0.9})
    # 0.2 is formal: another stop, not served from the warm one.
    assert run(env, StreamLLM(["x."]), prefix=KEPT, dials={"warmth": 0.2})[-1][1]["provider"] == "cerebras"


def test_prewrite_is_the_fast_model_only_never_gemini_or_a_letter(env):
    # Cover v3 C2: a preview never costs a Gemini call or a letter, with or without the day spent.
    env.fast = None
    llm = StreamLLM(["no."])
    got = prewrite(env, llm=llm)
    assert got == {"prewritten": False, "reason": "off"} and llm.prompts == []
    # The fast model out of its money share: refused, still nothing on Gemini.
    f = FastLLM(pieces=["x."])
    with_fast(env, f, monthly=0)
    llm = StreamLLM(["no."])
    got = prewrite(env, dials={"warmth": 0.9}, llm=llm)
    assert got["prewritten"] is False and llm.prompts == []
    assert not any(k.startswith("cover_letters_") for k in env.store.calls)


def test_the_prompt_keeps_a_byte_stable_prefix_across_stops_and_modes(env):
    # Cerebras caches a prompt's prefix: the job, the bullets and the rules come first, what changes comes last.
    a = cover.Note(env, UID, EID, {"warmth": 0.1, "length": 0.2}, KEPT).prompt()
    b = cover.Note(env, UID, EID, {"warmth": 0.9, "length": 0.8}, KEPT + "More.").prompt()
    c = cover.Note(env, UID, EID, {}, "I build", mode="sentence", after="x").prompt()
    common = len(next(iter([a[:i] for i in range(min(len(a), len(b), len(c)), 0, -1) if a[:i] == b[:i] == c[:i]]), ""))
    # Cover v4 E1: a rewrite sends the compact data (requirements and the bullets nearest them), still byte-stable.
    data = json.dumps(cover.Note(env, UID, EID, {}, KEPT)._data(compact=True), ensure_ascii=False)
    assert data in a[:common]  # the job ad and CV bullets, the bulk of a real prompt, are shared byte for byte


def test_snap_matches_the_tone_bands():
    s = cover.snap
    assert s({"warmth": 0.33, "technical": 0.67, "length": 0.44}) == {"warmth": 0.17, "technical": 0.83, "length": 0.4}
    assert s({"warmth": 0.34, "technical": 0.66, "length": 0.45})["warmth"] == 0.5
    for v in (0.0, 0.2, 0.33, 0.34, 0.5, 0.66, 0.67, 1.0):
        assert cover._tone({"warmth": v, "technical": v}) == cover._tone(s({"warmth": v, "technical": v, "length": 0.5}))


def test_warm_builds_the_clients_and_calls_no_model(env):
    from fastapi.testclient import TestClient
    import app as appmod
    warmed = []

    class Llm:
        model = "qwen-3.8-27b"

        def warm(self):
            warmed.append(1)
    env.fast = type("G", (), {"llm": Llm()})()
    appmod.app.dependency_overrides[appmod.get_deps] = lambda: env
    try:
        orig = appmod.get_deps
        appmod.get_deps = lambda: env
        r = TestClient(appmod.app).get("/warm")
    finally:
        appmod.get_deps = orig
        appmod.app.dependency_overrides.clear()
    assert r.status_code == 200 and r.json()["ok"] and warmed == [1]


@pytest.mark.live
@pytest.mark.skipif(not __import__("os").environ.get("CEREBRAS_API_KEY") or __import__("os").environ.get("WAVELENGTH_LIVE_FAST") != "1",
                    reason="set WAVELENGTH_LIVE_FAST=1, CEREBRAS_API_KEY and Vertex credentials")
def test_live_letter_session_cost_and_hops(env):
    """One letter session on the real models (fictional CV and job, fake store): a Gemini first draft, two stops
    pre-written on Cerebras, a release on a pre-written stop, one on a new stop, and one forced onto the Gemini
    fallback. Prints each stream's hops and the session's cost from the settled token usage."""
    import fast
    from llm import Gemini
    env.cover_llm = deps.Budgeted(Gemini(), env.store, 1000, name="cover")
    gate = fast.Gate(fast.Cerebras(), env.store)
    rows = []

    def stream(label, prefix, dials, mode="note"):
        t0 = time.monotonic()
        first_chunk = None
        last = None
        for raw in cover.stream(cover.Note(env, UID, EID, dials, prefix, mode=mode, arrived=t0)):
            name = raw.split("\n", 1)[0].removeprefix("event: ")
            if name == "chunk" and first_chunk is None:
                first_chunk = int((time.monotonic() - t0) * 1000)
            if name == "done":
                last = json.loads(raw.split("data: ", 1)[1])
        rows.append((label, last.get("provider"), first_chunk, int((time.monotonic() - t0) * 1000),
                     (last.get("timing") or {}).get("hops"), last.get("prewritten")))
        return last

    env.fast = gate
    draft = stream("draft", "", {})
    kept = draft["text"].split("\n\n")[0] + "\n\n"
    for w in (0.83, 0.17):
        stream(f"prewrite warmth {w}", kept, {"warmth": w}, mode="prewrite")
    stream("release on a pre-written stop", kept, {"warmth": 0.9})
    stream("release on a new stop", kept, {"warmth": 0.5, "technical": 0.9})
    env.fast = None
    stream("release on the Gemini fallback", kept, {"warmth": 0.5, "technical": 0.1})
    for r in rows:
        print("\n", json.dumps(r))
    spent = {k: v["micro_usd"] for k, v in env.store.months.items()}
    print("\nspent micro-USD", json.dumps(spent))
    assert rows[3][1] == "cache"


def test_a_drafts_checks_run_side_by_side_and_a_stalled_one_does_not_hold_done(env, monkeypatch):
    # Live: a letter's paragraph checks ran one after another, and one stalled Gemini call held done for 100 s. Now
    # they run at once, and the end of the stream waits at most CHECK_TAIL_S for them. (Cover v3: only a draft checks
    # in the stream; a rewrite is checked once the letter settles.)
    monkeypatch.setattr(cover, "CHECK_TAIL_S", 0.5)
    started, release = [], threading.Event()
    real = cover.Note.check

    def check(self, para, strict=False):
        started.append(time.monotonic())
        if "stalls" in para[0]:
            release.wait(5)
        return real(self, para, strict)
    monkeypatch.setattr(cover.Note, "check", check)
    t0 = time.monotonic()
    ev = run(env, StreamLLM(["One is fine.\n\nTwo stalls here.\n\nThree is fine.\n\nFour is fine."]))
    took = time.monotonic() - t0
    release.set()
    assert ev[-1][0] == "done" and took < 2.0
    assert max(started) - min(started) < 0.3  # all four began together
    checked = [d["para"] for n, d in ev if n == "check"]
    assert checked == [0, 2, 3]  # in order; only the stalled paragraph goes unmarked (the web shows it unchecked)


def test_opening_a_job_starts_its_company_research_once_and_the_draft_waits_for_it(env, monkeypatch):
    # Cover's first word waited 3 to 3.5 s for the company search: opening the job starts it, a draft arriving while
    # it runs waits for it instead of paying twice, and a second open is a cache hit.
    from fastapi.testclient import TestClient
    import app as appmod
    import research
    calls, gate = [], threading.Event()

    def search(prompt, system=""):
        calls.append(prompt)
        gate.wait(5)
        return {"text": "- Acme runs payments for 2,000 shops.", "sources": []}
    env.cover_llm = deps.Budgeted(StreamLLM(["Body."]), env.store, 100, name="cover")
    monkeypatch.setattr(type(env.cover_llm), "research", lambda self, p, s="": search(p, s), raising=False)
    monkeypatch.setattr(type(env.cover_llm.llm), "research", lambda self, p, s="": None, raising=False)
    monkeypatch.setattr(research, "facts_of", lambda got, secs=None: {"facts": [{"text": "Acme runs payments for 2,000 shops.", "sources": []}], "unverified": []})
    monkeypatch.setattr(research, "resolve", lambda out, follow: out)
    orig = appmod.get_deps
    appmod.get_deps = lambda: env
    appmod.app.dependency_overrides[orig] = lambda: env
    try:
        c = TestClient(appmod.app)
        assert c.post("/cover/research", json={"uid": UID, "event_id": EID}).json()["state"] == "started"
        assert c.post("/cover/research", json={"uid": UID, "event_id": EID}).json()["state"] == "running"
        t = threading.Timer(0.3, gate.set)
        t.start()
        ev = run(env, StreamLLM(["Body."]))
        assert len(calls) == len(research.CALLS) and any(n == "facts" and d["facts"] for n, d in ev)
        assert c.post("/cover/research", json={"uid": UID, "event_id": EID}).json()["state"] == "cached"
        assert c.post("/cover/research", json={"uid": UID, "event_id": "../x"}).status_code == 400
        assert c.post("/cover/research", json={"uid": "nobody", "event_id": EID}).status_code == 404
    finally:
        appmod.get_deps = orig
        appmod.app.dependency_overrides.clear()


def test_research_on_open_stops_when_half_the_days_cover_calls_are_spent(env, monkeypatch):
    from fastapi.testclient import TestClient
    import app as appmod
    env.cover_llm = deps.Budgeted(StreamLLM(["Body."]), env.store, 4, name="cover")
    monkeypatch.setattr(type(env.cover_llm), "letters_left", lambda self: {"left": 2, "limit": 4})
    orig = appmod.get_deps
    appmod.get_deps = lambda: env
    appmod.app.dependency_overrides[orig] = lambda: env
    try:
        assert TestClient(appmod.app).post("/cover/research", json={"uid": UID, "event_id": EID}).json()["state"] == "cap"
    finally:
        appmod.get_deps = orig
        appmod.app.dependency_overrides.clear()


@pytest.mark.live
@pytest.mark.skipif(__import__("os").environ.get("WAVELENGTH_LIVE_GEMINI") != "1", reason="set WAVELENGTH_LIVE_GEMINI=1 and Vertex credentials")
def test_live_draft_first_word_after_research_on_open(env):
    """The job opened, its research started (as POST /cover/research does), the owner clicks Write 1.5 s later."""
    import research
    from llm import Gemini
    env.cover_llm = deps.Budgeted(Gemini(), env.store, 1000, name="cover")
    env.fast = None
    note = cover.Note(env, UID, EID, {}, "")
    company = cover.letter.company_of(note.job)
    t = threading.Thread(target=research.find, args=(env, company, str(note.job.get("title") or ""), ""))
    t.start()
    time.sleep(float(__import__("os").environ.get("OPEN_TO_WRITE_S", "1.5")))
    t0 = time.monotonic()
    first, done = None, None
    for raw in cover.stream(cover.Note(env, UID, EID, {}, "", arrived=t0)):
        if raw.startswith("event: chunk") and first is None:
            first = int((time.monotonic() - t0) * 1000)
        if raw.startswith("event: done"):
            done = json.loads(raw.split("data: ", 1)[1])
    t.join()
    print("\nfirst word", first, "ms; hops", json.dumps(done["timing"]["hops"]))


def test_warm_starts_the_embedder_with_one_short_text(env):
    from fastapi.testclient import TestClient
    import app as appmod
    seen = []

    class Emb:
        def embed(self, texts):
            seen.append(list(texts))
            return [[0.0] * 4 for _ in texts]
    env.embedder = Emb()
    env.fast = None
    orig = appmod.get_deps
    try:
        appmod.get_deps = lambda: env
        r = TestClient(appmod.app).get("/warm")
    finally:
        appmod.get_deps = orig
    assert r.status_code == 200 and "embed_ms" in r.json() and seen == [["warm"]]
