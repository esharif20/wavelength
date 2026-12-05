import datetime as dt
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
    assert llm.checks == []  # a rewrite is checked once the letter settles, not per pass
    # Then one check, of the new sentences only: the kept paragraph was checked with the draft.
    cover.check_letter(cover.Note(env, UID, EID, {}, ""), ev[-1][1]["text"])
    assert llm.checks == [["Warmer: I enjoy hard problems.", "Thank you."]]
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
    assert llm.checks == []


def test_closing_the_stream_stops_generation(env):
    llm = StreamLLM(NOTE + ["More."] * 50)
    env.cover_llm = deps.Budgeted(llm, env.store, 100, name="cover")
    events = cover.stream(cover.Note(env, UID, EID, {}, ""))
    next(events)
    events.close()  # the client went away: a dial change or a closed tab
    assert llm.closed and llm.pulled < 10


def test_a_letter_is_counted_once_and_its_checks_skip_the_call_cap(env):
    """Cover v3: a first draft is one letter. Its stream and every paragraph check run inside it, so a call cap of 1
    (the guard on calls outside letters) no longer leaves the checks unchecked (cover-spend: they were 5 of every 6)."""
    ev = run(env, StreamLLM(NOTE), cap=1)
    done = ev[-1][1]
    assert done["checks"] and all(c["unsupported"] != ["not checked: budget"] for c in done["checks"])
    # Cover v4: its checks count under their own day key (covercheck_), never the call cap.
    assert {k: v for k, v in env.store.calls.items() if not k.startswith("covercheck_")} == {f"cover_letters_{UID}_{dt.date.today():%Y-%m-%d}": 1}


def test_checks_outside_a_letter_still_meet_the_call_cap(env):
    # A rewrite (text kept) is not a letter: its Gemini calls count against the call cap, and a check that does not
    # fit is marked, never dropped.
    ev = run(env, StreamLLM(NOTE), prefix="I build payment systems in Go.\n\n", cap=1)  # the stream fits
    assert ev[-1][0] == "done" and not any("_letters_" in k for k in env.store.calls)
    # Cover v4: the settle check has its own daily count, so a spent call cap no longer leaves the letter unchecked;
    # past that count it is refused, never counted as a letter.
    assert cover.check_letter(cover.Note(env, UID, EID, {}, ""), ev[-1][1]["text"])
    env.store.calls[f"covercheck_{UID}_{dt.date.today():%Y-%m-%d}"] = cover.DEFAULT_DAILY_CHECKS
    with pytest.raises(deps.BudgetExceeded):
        cover.check_letter(cover.Note(env, UID, EID, {}, ""), "A sentence not checked before.")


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
        env.cover_llm = deps.Budgeted(StreamLLM(NOTE), env.store, 100, name="cover", letters=0)
        r = c.post("/cover/stream", json={"uid": UID, "event_id": EID})
        assert r.status_code == 429 and r.json()["code"] == "letters" and r.json()["limit"] == 0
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
              f"unsupported={sum(not c['supported'] for c in done['checks'])} "
              f"paras={[(x['words'], x['min'], x['max']) for x in done.get('letter', {}).get('lengths', [])]}")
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
        env.store.calls[f"covercheck_{UID}_{dt.date.today():%Y-%m-%d}"] = cover.DEFAULT_DAILY_CHECKS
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


# --- JR-68b: "draws on" highlights


@pytest.fixture(autouse=False)
def bag_threshold(monkeypatch):
    # DRAWS_THRESHOLD is measured on bge-small; the bag-of-words fake scores paraphrases lower.
    monkeypatch.setattr(cover, "DRAWS_THRESHOLD", 0.45)


def test_each_finished_sentence_names_the_cv_bullet_it_draws_on(env, bag_threshold):
    ev = run(env, StreamLLM(NOTE))
    got = [s for n, d in ev if n == "draws" for s in d["sentences"]]
    by = {s["text"]: s for s in got}
    assert len(got) == 5  # every sentence, once
    payments = by["My service reconciled 2k card payments per second, e.g. with exactly-once writes."]
    assert payments["bullet"].startswith("Built a Go service") and payments["score"] >= cover.DRAWS_THRESHOLD
    assert by["I cut ledger p99 by 38% with Redis."]["bullet"].startswith("Cut p99 latency")
    # A sentence no bullet supports gets no bullet: the writer shows a soft warning instead.
    assert by["I would welcome a chat."]["bullet_id"] is None
    # Each draws event says where its sentences sit, as the check events do.
    first = next(d for n, d in ev if n == "draws")
    assert first["para"] == 0 and first["start"] == 0
    assert next(i for i, (n, _) in enumerate(ev) if n == "draws") > next(i for i, (n, _) in enumerate(ev) if n == "chunk")


def test_draws_carry_requirement_and_bullet_scores_for_the_pins_and_the_rail(env, bag_threshold):
    """Spaceship S1/S2: each sentence's bge cosine to every job requirement (the margin pins) and its nearest CV
    bullets (the rail), from the embedder already used; no model call."""
    ev = run(env, StreamLLM(NOTE))
    ds = [d for n, d in ev if n == "draws"]
    reqs = ["Go services for card payments", "Redis read-through cache for API latency", "pytest suites and coverage"]
    assert all(d["requirements"] == reqs for d in ds)
    by = {s["text"]: s for d in ds for s in d["sentences"]}
    pay = by["My service reconciled 2k card payments per second, e.g. with exactly-once writes."]
    assert len(pay["reqs"]) == 3 and all(0 <= x <= 1 for x in pay["reqs"]) and max(pay["reqs"]) == pay["reqs"][0]
    redis = by["I cut ledger p99 by 38% with Redis."]
    assert max(redis["reqs"]) == redis["reqs"][1]
    # Nearest bullets, best first, at most five, each with its score.
    assert 1 <= len(pay["near"]) <= 5 and pay["near"][0]["bullet_id"] == pay["bullet_id"]
    assert pay["near"][0]["text"] == pay["bullet"]
    assert [n["score"] for n in pay["near"]] == sorted((n["score"] for n in pay["near"]), reverse=True)


def test_a_slow_embedder_never_holds_up_the_text(env):
    import threading

    gate = threading.Event()
    inner = env.embedder

    class Slow:
        def embed(self, texts):
            gate.wait(2)
            return inner.embed(texts)

    env.embedder = Slow()
    env.cover_llm = deps.Budgeted(StreamLLM(NOTE), env.store, 100, name="cover")
    it = cover.stream(cover.Note(env, UID, EID, {}, ""))
    seen = []
    for raw in it:
        seen.append(raw.split("\n", 1)[0])
        if seen.count("event: chunk") == 3:
            break
    # Three chunks out while every embed call is still blocked.
    assert "event: draws" not in seen
    gate.set()
    rest = [raw.split("\n", 1)[0] for raw in it]
    assert "event: draws" in rest and rest[-1] == "event: done"


def test_stored_bullet_vectors_are_used_and_a_mismatch_falls_back(env, bag_threshold):
    import struct

    calls = []
    inner = env.embedder

    class Counting:
        def embed(self, texts):
            calls.append(len(texts))
            return inner.embed(texts)

    env.embedder = Counting()
    bullets = env.store.get_profile(UID)["bullets"]
    rows = inner.embed([b["text"] for b in bullets])
    env.blob.objs[f"private/{UID}/bullets.f32"] = struct.pack(f"<{len(rows) * len(rows[0])}f", *[x for r in rows for x in r])
    note = cover.Note(env, UID, EID, {}, "")
    assert note.draws_on(["I cut ledger p99 by 38% with Redis."])[0]["bullet"].startswith("Cut p99")
    assert calls == [1 + 3]  # one call: the sentence and, the first time, the job's 3 requirements
    env.blob.objs[f"private/{UID}/bullets.f32"] = b"\0" * 12
    cover._BULLET_VECS.clear()  # a fresh process: the vectors kept from the note above would be used
    calls.clear()
    note = cover.Note(env, UID, EID, {}, "")
    note.draws_on(["x"])
    assert calls == [len(bullets), 1 + 3]
    # Kept per process by uid and CV version: the next note on this CV embeds no bullets.
    calls.clear()
    cover.Note(env, UID, EID, {}, "").bullet_vectors()
    assert calls == []


def test_an_embedder_outage_drops_highlights_not_the_note(env):
    class Down:
        def embed(self, texts):
            raise RuntimeError("embedder down")

    env.embedder = Down()
    ev = run(env, StreamLLM(NOTE))
    assert ev[-1][0] == "done" and not [n for n, _ in ev if n == "draws"]


def test_cover_cap_counts_per_uid(env):
    run(env, StreamLLM(NOTE))
    assert env.store.calls and all(k.startswith("cover") and f"_{UID}_" in k for k in env.store.calls)


def run_mode(env, llm, mode, prefix="", after="", cap=100, dials=None):
    env.cover_llm = deps.Budgeted(llm, env.store, cap, name="cover")
    out = []
    for raw in cover.stream(cover.Note(env, UID, EID, dials or {}, prefix, mode=mode, after=after)):
        name, data = raw.split("\n", 1)
        out.append((name.removeprefix("event: "), json.loads(data.removeprefix("data: "))))
    return out


def test_sentence_rewrite_writes_one_sentence_between_its_neighbours_and_checks_only_it(env):
    before, after = "I build payment systems in Go. ", " I would welcome a chat."
    # The model runs on past one sentence: only the first is kept, and the stream is closed there.
    llm = StreamLLM(["My ser", "vice reconciled 2k card ", "payments per second at Google. And", " more text. Even more."], false={"Google"})
    ev = run_mode(env, llm, "sentence", prefix=before, after=after, dials={"warmth": 0.9})
    assert len(llm.prompts) == 1 and llm.closed and llm.pulled < 4
    p = llm.prompts[0]
    assert f"BEFORE:\n{before}\n\nAFTER:\n{after}" in p and "exactly one sentence" in p and "warm and personal" in p
    assert "paragraph(s)" not in p  # the note's length dial does not apply to one sentence
    new = "My service reconciled 2k card payments per second at Google."
    assert "".join(d["text"] for n, d in ev if n == "chunk") == new
    assert llm.checks == [[new]]  # one check call, on the new sentence only
    check = next(d for n, d in ev if n == "check")
    assert check["sentences"][0]["supported"] is False and check["sentences"][0]["unsupported"] == ["Google"]
    name, done = ev[-1]
    assert name == "done" and done["text"] == before + new + after
    assert done["cap"] == {"left": 15, "limit": 15}  # a rewrite is not a letter


def test_restore_stores_a_known_text_with_no_model_call(env):
    first = run(env, StreamLLM(NOTE))
    text = first[-1][1]["text"]
    llm = StreamLLM(["never"])
    ev = run_mode(env, llm, "restore", prefix=text)
    assert llm.prompts == [] and llm.checks == []
    assert [n for n, _ in ev] == ["done"]
    assert ev[0][1]["text"] == text and all(c["supported"] for c in ev[0][1]["checks"])


def test_done_reports_the_days_letters_left(env):
    ev = run(env, StreamLLM(NOTE), cap=10)
    assert ev[-1][1]["cap"] == {"left": 14, "limit": 15}  # one letter, whatever its checks cost


def test_endpoint_takes_the_modes_and_rejects_others(env):
    env.cover_llm = deps.Budgeted(StreamLLM(["Fine."]), env.store, 100, name="cover")
    c = TestClient(appmod.app)
    appmod.app.dependency_overrides[appmod.get_deps] = lambda: env
    try:
        bad = c.post("/cover/stream", json={"uid": UID, "event_id": EID, "mode": "everything"})
        assert bad.status_code == 400
        empty = c.post("/cover/stream", json={"uid": UID, "event_id": EID, "mode": "restore", "prefix": ""})
        assert empty.status_code == 400
        ok = c.post("/cover/stream", json={"uid": UID, "event_id": EID, "mode": "sentence", "prefix": "Hi. ", "after": ""})
        assert ok.status_code == 200 and "event: done" in ok.text
    finally:
        appmod.app.dependency_overrides.clear()


# Cover v2 part 2: the owner's letter structure. The model writes the body only; the header (name and contact, from
# the CV source) is made locally and never sent; dashes and semicolons are cleaned; each paragraph's length is
# checked against its range.
def test_letter_structure_header_kept_out_of_the_prompt_and_lengths_checked(env):
    llm = StreamLLM(["I build payment systems in Go — fast; reliable too.\n\n", "I cut ledger p99 by 38% with Redis."])
    ev = run(env, llm)
    p = llm.prompts[0]
    assert "exactly five paragraphs" in p and "140 to 180" in p and "-ise spelling" in p
    for private in ("Alex Example", "alex@example.org", "07700 900000", "github.com/alex-example"):
        assert private not in p
    chunks = "".join(d["text"] for n, d in ev if n == "chunk")
    assert "—" not in chunks and ";" not in chunks and "Go, fast. Reliable too." in chunks
    done = ev[-1][1]
    assert done["letter"]["header"][0] == "Alex Example" and done["letter"]["sign_off"] == ["Kind regards,", "Alex Example"]
    assert done["letter"]["header"][-1] == "Subject: Application for " + json.loads(env.blob.objs[f"archive/jobs/{EID}.json"])["title"]
    assert done["letter"]["words"] == len(done["text"].split())
    assert [x["ok"] for x in done["letter"]["lengths"]] == [False, False]
    assert done["letter"]["lengths"][1]["name"] == "Why this company"


def test_the_owners_prompt_replaces_the_built_in_structure(env):
    env.store.docs["profiles/" + UID]["cover"] = {"prompt": "Three short paragraphs, plain and direct."}
    llm = StreamLLM(["I build payment systems in Go."])
    ev = run(env, llm)
    p = llm.prompts[0]
    assert "Three short paragraphs" in p and "in place of any default" in p and "exactly five paragraphs" not in p
    assert "lengths" not in ev[-1][1]["letter"]  # its own structure: no built-in ranges to check
