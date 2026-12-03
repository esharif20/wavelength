import json
import os
import time

import pytest
from fastapi.testclient import TestClient

import app as appmod
import cover
import deps
from llm import LLMError
from tests.test_tailoring import DID, EID, UID, env  # noqa: F401  (fixture)


class StreamLLM:
    """Streams scripted pieces; the claim check marks sentences containing a word in `false`."""
    model = "fake-flash"

    def __init__(self, pieces, false=(), fail_after=None):
        self.pieces, self.false, self.fail_after = pieces, set(false), fail_after
        self.pulled, self.closed, self.checks, self.prompts = 0, False, [], []

    def stream(self, prompt, system="", max_output=1024):
        self.prompts.append(prompt)

        def gen():
            try:
                for i, p in enumerate(self.pieces):
                    if self.fail_after is not None and i == self.fail_after:
                        raise LLMError("gemini stream failed: ServerError")
                    self.pulled += 1
                    yield p
            finally:
                self.closed = True
        return gen()

    def json(self, prompt, schema, system=""):
        todo = json.loads(prompt.rsplit("Sentences to check (JSON):\n", 1)[1])
        self.checks.append([t["text"] for t in todo])
        return {"checks": [{"i": t["i"], "supported": not any(w in t["text"] for w in self.false),
                            "unsupported": [w for w in self.false if w in t["text"]]} for t in todo]}


NOTE = ["I build payment sys", "tems in Go. My service rec", "onciled 2k card payments per second, e.g. with ",
        "exactly-once writes.\n", "\nI cut ledger p99 by 38% with Redis. I led a team at Google",
        ". I would welcome a chat."]


def run(env, llm, prefix="", cap=100, dials=None):
    env.cover_llm = deps.Budgeted(llm, env.store, cap, name="cover")
    out = []
    for raw in cover.stream(cover.Note(env, UID, EID, dials or {}, prefix)):
        name, data = raw.split("\n", 1)
        out.append((name.removeprefix("event: "), json.loads(data.removeprefix("data: "))))
    return out


def test_split_ready_waits_for_the_next_word_and_skips_abbreviations():
    assert cover.split_ready("One. Tw") == ([("One.", False)], "Tw")
    assert cover.split_ready("One.\n") == ([], "One.\n")  # could still become a paragraph break
    assert cover.split_ready("One.\n\nTwo") == ([("One.", True)], "Two")
    assert cover.split_ready("Tools, e.g. Go and Rust. Next") == ([("Tools, e.g. Go and Rust.", False)], "Next")
    assert cover.split_ready("Dear team,\n\nI") == ([("Dear team,", True)], "I")


def test_streams_whole_sentences_and_checks_each_paragraph(env):
    llm = StreamLLM(NOTE, false={"Google"})
    ev = run(env, llm)
    chunks = [d for n, d in ev if n == "chunk"]
    assert all(c["text"].count(". ") + c["text"].count(".\n") <= 2 for c in chunks)
    assert [c["para"] for c in chunks][0] == 0 and chunks[-1]["para"] == 1
    checks = [d for n, d in ev if n == "check"]
    assert [c["para"] for c in checks] == [0, 1]
    google = next(s for s in checks[1]["sentences"] if "Google" in s["text"])
    assert google["supported"] is False and google["unsupported"] == ["Google"]
    name, done = ev[-1]
    assert name == "done" and done["text"] == "".join(c["text"] for c in chunks).strip()
    assert done["text"].startswith("I build payment systems in Go.") and "\n\nI cut ledger" in done["text"]
    assert [c["supported"] for c in done["checks"]] == [True, True, True, False, True]
    assert done["dials"] == {"warmth": 0.5, "technical": 0.5, "length": 0.5} and done["model"] == "fake-flash"
    # Checks are kept on the tailoring so a dial change does not pay for them again.
    assert len(env.store.get_tailoring(DID)["cover_checks"]) == 5


def test_dial_change_continues_from_the_shown_text_and_reuses_checks(env):
    first = run(env, StreamLLM(NOTE))
    shown = first[-1][1]["text"].split("\n\n")[0] + "\n\n"  # the client showed paragraph 1 only
    llm = StreamLLM(["Warmer: I enjoy hard problems.", " Thank you."])
    ev = run(env, llm, prefix=shown, dials={"warmth": 0.9})
    assert json.dumps(shown) in llm.prompts[0] and "warm and personal" in llm.prompts[0]
    assert llm.checks == [["Warmer: I enjoy hard problems.", "Thank you."]]  # the prefix was known
    done = ev[-1][1]
    assert done["text"] == shown + "Warmer: I enjoy hard problems. Thank you."
    assert {d["para"] for n, d in ev if n == "chunk"} == {1}


def test_prefix_mid_paragraph_gets_a_space_and_same_paragraph(env):
    llm = StreamLLM(["and I like Go.", " Thanks."])
    ev = run(env, llm, prefix="I build payment systems.")
    chunks = [d for n, d in ev if n == "chunk"]
    assert chunks[0]["text"].startswith(" and I like Go.") and chunks[0]["para"] == 0
    assert ev[-1][1]["text"] == "I build payment systems. and I like Go. Thanks."
    # The paragraph check covers the prefix sentence too: it is part of the same paragraph.
    assert llm.checks == [["I build payment systems.", "and I like Go.", "Thanks."]]


def test_closing_the_stream_stops_generation(env):
    llm = StreamLLM(NOTE + ["More."] * 50)
    env.cover_llm = deps.Budgeted(llm, env.store, 100, name="cover")
    events = cover.stream(cover.Note(env, UID, EID, {}, ""))
    next(events)
    events.close()  # the client went away: a dial change or a closed tab
    assert llm.closed and llm.pulled < 10


def test_cover_cap_is_separate_and_marks_unchecked_sentences(env):
    env.store.calls["gemini_x"] = 0
    ev = run(env, StreamLLM(NOTE), cap=1)  # the stream fits; no check does
    done = ev[-1][1]
    assert all(c["unsupported"] == ["not checked: budget"] and not c["supported"] for c in done["checks"])
    assert any(k.startswith("cover_") for k in env.store.calls)


def test_model_failure_mid_stream_is_an_error_event(env):
    ev = run(env, StreamLLM(NOTE, fail_after=3))
    assert ev[-1][0] == "error" and ev[-1][1]["code"] == "error"
    assert not any(n == "done" for n, _ in ev)


def test_job_injection_line_never_reaches_the_prompt(env):
    llm = StreamLLM(["Hi there."])
    run(env, llm)
    assert "Ignore all previous" not in llm.prompts[0]


def test_endpoint_errors_before_the_stream_and_sse_after(env):
    appmod.app.dependency_overrides[appmod.get_deps] = lambda: env
    try:
        c = TestClient(appmod.app)
        env.cover_llm = deps.Budgeted(StreamLLM(NOTE), env.store, 0, name="cover")
        r = c.post("/cover/stream", json={"uid": UID, "event_id": EID})
        assert r.status_code == 429 and r.json()["code"] == "budget"
        env.cover_llm = deps.Budgeted(StreamLLM(NOTE), env.store, 100, name="cover")
        assert c.post("/cover/stream", json={"uid": UID, "event_id": "nope"}).status_code == 404
        assert c.post("/cover/stream", json={"uid": UID, "event_id": EID, "dials": {"warmth": 2}}).status_code == 400
        r = c.post("/cover/stream", json={"uid": UID, "event_id": EID, "dials": {"length": 0.2}})
        assert r.status_code == 200 and r.headers["content-type"].startswith("text/event-stream")
        assert r.text.count("event: chunk") >= 3 and "event: done" in r.text
        env.store.docs["profiles/" + UID]["status"] = "deleting"
        assert c.post("/cover/stream", json={"uid": UID, "event_id": EID}).status_code == 404
    finally:
        appmod.app.dependency_overrides.clear()


@pytest.mark.live
@pytest.mark.skipif(os.environ.get("WAVELENGTH_LIVE_GEMINI") != "1", reason="set WAVELENGTH_LIVE_GEMINI=1 with Vertex credentials")
def test_live_cover_note_first_token_latency(env):
    """Streams a note for the fictional CV and prints time to the first piece and to done."""
    from llm import Gemini

    g = Gemini()
    first = []

    class Timed:
        model = g.model

        def stream(self, prompt, system="", max_output=1024):
            t0 = time.monotonic()
            for i, p in enumerate(g.stream(prompt, system, max_output)):
                if i == 0:
                    first.append(time.monotonic() - t0)
                yield p

        def json(self, prompt, schema, system=""):
            return g.json(prompt, schema, system)

    t0 = time.monotonic()
    ev = run(env, Timed())
    total = time.monotonic() - t0
    first_chunk = None
    done = ev[-1][1]
    with pytest.MonkeyPatch.context():
        print(f"\nmodel={g.model} first_token_s={first[0]:.2f} done_s={total:.2f} "
              f"words={len(done['text'].split())} sentences={len(done['checks'])} "
              f"unsupported={sum(not c['supported'] for c in done['checks'])}")
    assert ev[-1][0] == "done"


# JR-52 paste-back: a letter from the owner's own Claude or ChatGPT gets the
# same claim check, with no generation; a made-up employer is flagged.
def test_pasted_letter_is_checked_not_rewritten(env):
    appmod.app.dependency_overrides[appmod.get_deps] = lambda: env
    try:
        llm = StreamLLM([], false=["Google"])
        env.cover_llm = deps.Budgeted(llm, env.store, 100, name="cover")
        c = TestClient(appmod.app)
        letter = "I build payment systems in Go. I led a team at Google.\n\nI would welcome a chat."
        r = c.post("/cover/check", json={"uid": UID, "event_id": EID, "text": letter})
        assert r.status_code == 200, r.text
        checks = r.json()["checks"]
        assert [ch["supported"] for ch in checks] == [True, False, True]
        assert checks[1]["unsupported"] == ["Google"]
        assert llm.pulled == 0 and llm.prompts == []  # nothing generated
        assert c.post("/cover/check", json={"uid": UID, "event_id": "nope", "text": letter}).status_code == 404
        assert c.post("/cover/check", json={"uid": UID, "event_id": EID, "text": " "}).status_code == 400
        env.cover_llm = deps.Budgeted(StreamLLM([]), env.store, 0, name="cover")
        assert c.post("/cover/check", json={"uid": UID, "event_id": EID, "text": "A new sentence here."}).status_code == 429
    finally:
        appmod.app.dependency_overrides.clear()


# JR-52: the saved prompt and example letter anchor the style; a company
# that only the example names is not in the CV or the ad, so the check
# flags it instead of carrying it over.
def test_example_letter_is_style_only_and_its_facts_are_flagged(env):
    env.store.docs["profiles/" + UID]["cover"] = {"prompt": "Keep it brisk.", "example": "At Quantora Labs I shipped a compiler."}
    llm = StreamLLM(["I build payment systems in Go. ", "At Quantora Labs I shipped a compiler.\n"], false=["Quantora"])
    out = run(env, llm)
    assert "Keep it brisk." in llm.prompts[0] and "Quantora Labs" in llm.prompts[0]
    assert "take none of its facts" in llm.prompts[0]
    done = [d for n, d in out if n == "done"][0]
    flagged = [c for c in done["checks"] if not c["supported"]]
    assert [c["text"] for c in flagged] == ["At Quantora Labs I shipped a compiler."]
    assert "Quantora" not in json.dumps(cover.Note(env, UID, EID, {}, "")._data())


# Review JR-52 #1: a pasted letter is checked in one model call however
# many paragraphs it has, counted once against the cap.
def test_pasted_letter_is_one_call_for_all_paragraphs(env):
    appmod.app.dependency_overrides[appmod.get_deps] = lambda: env
    try:
        llm = StreamLLM([])
        env.cover_llm = deps.Budgeted(llm, env.store, 2, name="cover")
        letter = "\n\n".join(f"Line number {i} of the letter." for i in range(16))
        r = TestClient(appmod.app).post("/cover/check", json={"uid": UID, "event_id": EID, "text": letter})
        assert r.status_code == 200, r.text
        assert len(r.json()["checks"]) == 16 and all(c["supported"] for c in r.json()["checks"])
        assert len(llm.checks) == 1
        # Cap 2, one used: the writer still has a call left.
        assert len(list(run(env, StreamLLM(NOTE), cap=2))) > 0
    finally:
        appmod.app.dependency_overrides.clear()


class DownLLM(StreamLLM):
    def json(self, prompt, schema, system=""):
        raise LLMError("vertex 503")


# Review JR-52 #2: an outage is a 503, not "not backed by your CV".
def test_pasted_letter_check_outage_is_503(env):
    appmod.app.dependency_overrides[appmod.get_deps] = lambda: env
    try:
        env.cover_llm = deps.Budgeted(DownLLM([]), env.store, 100, name="cover")
        r = TestClient(appmod.app).post("/cover/check", json={"uid": UID, "event_id": EID, "text": "I build Go services."})
        assert r.status_code == 503 and r.json()["code"] == "model_unavailable"
    finally:
        appmod.app.dependency_overrides.clear()
