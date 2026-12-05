"""Cover v6: the dials open fast. A first draft builds the job's axes beside it; a new gap answer matches the evidence
again without rebuilding the themes; two asks at once build once."""
import logging
import threading

import axes
import cover
import deps
from tests.test_cover import StreamLLM
from tailoring import doc_id
from tests.test_tailoring import EID, UID, env  # noqa: F401  (fixture)


class Counting:
    def __init__(self, inner):
        self.inner, self.calls, self.texts = inner, 0, 0

    def embed(self, texts):
        self.calls += 1
        self.texts += len(texts)
        return self.inner.embed(texts)


def test_a_first_draft_leaves_the_axes_cached(env):
    env.cover_llm = deps.Budgeted(StreamLLM(["Dear team, I build Go services."]), env.store, 100, name="cover")
    list(cover.stream(cover.Note(env, UID, EID, {}, "")))
    for t in threading.enumerate():
        if t.name == "axes-prebuild":
            t.join(5)
    got = env.store.get_tailoring(doc_id(UID, EID)) or {}
    assert got.get("cover_axes", {}).get("themes")
    assert all(th.get("vec") for th in got["cover_axes"]["themes"])


def test_a_new_answer_matches_evidence_again_without_a_rebuild(env, caplog):
    note = cover.Note(env, UID, EID, {}, "")
    first = axes.cached(note)
    assert first["themes"]
    caplog.set_level(logging.INFO, logger="tailor.axes")
    caplog.clear()
    env.store.docs["profile_evidence/" + UID] = {"answers": {"a1b2c3d4e5f60718": {
        "text": "Ran the weekly on-call rota for the payments team", "requirement": "on-call", "created_at": "2026-12-05"}}}
    note2 = cover.Note(env, UID, EID, {}, "")
    got = axes.cached(note2)
    assert got["answers"] == "answer:a1b2c3d4e5f60718" or got["answers"].endswith("a1b2c3d4e5f60718")
    assert [t["label"] for t in got["themes"]] == [t["label"] for t in first["themes"]]
    # The evidence was matched again; the themes and their label windows were not built again.
    assert not [r for r in caplog.records if "cover axes built" in r.getMessage()]


def test_two_asks_at_once_build_once(env):
    count = Counting(env.embedder)
    env.embedder = count
    notes = [cover.Note(env, UID, EID, {}, "") for _ in range(2)]
    ts = [threading.Thread(target=axes.cached, args=(n,)) for n in notes]
    for t in ts:
        t.start()
    for t in ts:
        t.join(5)
    big = count.texts
    env.store.docs.pop("tailorings/" + doc_id(UID, EID), None)
    axes._locks.clear()
    count2 = Counting(env.embedder.inner)
    env.embedder = count2
    axes.cached(cover.Note(env, UID, EID, {}, ""))
    assert big == count2.texts  # two concurrent asks embedded what one build does


def test_a_cv_tailoring_that_lands_after_the_draft_keeps_the_axes_and_letter(env):
    note = cover.Note(env, UID, EID, {}, "")
    axes.cached(note)
    env.store.merge_tailoring(UID, doc_id(UID, EID), {"cover": {"text": "Dear team."}})
    # The CV tailoring's final write (tailoring.run: put_tailoring of the whole doc).
    env.store.put_tailoring(UID, doc_id(UID, EID), {"status": "ready", "bullets": []})
    got = env.store.get_tailoring(doc_id(UID, EID))
    assert got["status"] == "ready" and got["cover"]["text"] == "Dear team." and got["cover_axes"]["themes"]


def test_the_build_is_one_small_embed_call(env):
    from tests.test_tailoring import EID as _E  # noqa: F401
    count = Counting(env.embedder)
    env.embedder = count
    note = cover.Note(env, UID, EID, {}, "")
    note.bullet_vectors()  # the CV's own vectors are not the build's
    count.calls = count.texts = 0
    got = axes.build(note)
    n = len(got["themes"])
    assert count.calls == 1 and count.texts <= n * (1 + 3 * axes.LABEL_PER_LEN)
    assert all(t["label"] and t["label"].lower() in t["text"].lower() for t in got["themes"])


def test_the_shortlist_keeps_specific_windows():
    ws = axes._windows("Experience operating Kubernetes clusters at scale with Go")
    short = axes._shortlist(ws)
    assert len(short) <= 6 and "Kubernetes" in short and all(w in ws for w in short)
