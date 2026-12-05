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
    cover._BULLET_VECS.clear()  # one build from a cold process, as the two above were
    count2 = Counting(env.embedder.inner)
    env.embedder = count2
    axes.cached(cover.Note(env, UID, EID, {}, ""))
    assert big == count2.texts  # two concurrent asks embedded what one build does


def test_a_cv_tailoring_that_lands_after_the_draft_keeps_the_axes_and_letter(env):
    note = cover.Note(env, UID, EID, {}, "")
    axes.cached(note)
    env.store.merge_tailoring(UID, doc_id(UID, EID), {"cover": {"text": "Dear team."}})
    # The CV tailoring's claim at its start, then its final write (tailoring.run: whole-doc writes).
    import datetime as dt
    env.store.claim_tailoring(UID, doc_id(UID, EID), {"status": "pending"}, dt.datetime.now(dt.timezone.utc), dt.timedelta(minutes=5))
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
    # First open: the themes only, one call; rough labels are phrases of the theme.
    assert count.calls == 1 and count.texts == n and got["labels"] == "rough"
    assert all(t["label"] and t["label"].lower() in t["text"].lower() for t in got["themes"])
    # Refined beside a draft: one call of at most 6 windows per theme, labels still phrases of the theme.
    count.calls = count.texts = 0
    fine = axes.refine_labels(note, got)
    assert count.calls == 1 and count.texts <= n * 3 * axes.LABEL_PER_LEN and fine["labels"] == "fine"
    assert all(t["label"].lower() in t["text"].lower() for t in fine["themes"])


def test_a_draft_refines_rough_labels_and_stores_them(env):
    note = cover.Note(env, UID, EID, {}, "")
    assert axes.cached(note)["labels"] == "rough"
    axes.prebuild(note)
    assert env.store.get_tailoring(doc_id(UID, EID))["cover_axes"]["labels"] == "fine"


def test_the_shortlist_keeps_specific_windows():
    ws = axes._windows("Experience operating Kubernetes clusters at scale with Go")
    short = axes._shortlist(ws)
    assert len(short) <= 6 and "Kubernetes" in short and all(w in ws for w in short)


def test_a_build_on_another_instance_is_waited_for_not_repeated(env, caplog, monkeypatch):
    import time as _t
    caplog.set_level(logging.INFO, logger="tailor.axes")
    built = axes.build(cover.Note(env, UID, EID, {}, ""))
    monkeypatch.setattr(axes, "BUILD_POLL_S", 0.01)
    # The other instance marked the doc and stores its axes a moment later.
    env.store.merge_tailoring(UID, doc_id(UID, EID), {"cover_axes_building": _t.time() + 5})
    threading.Timer(0.05, lambda: env.store.merge_tailoring(UID, doc_id(UID, EID), {"cover_axes": {**built, "answers": ""}})).start()
    caplog.clear()
    got = axes.cached(cover.Note(env, UID, EID, {}, ""))
    assert got["themes"] and not [r for r in caplog.records if "cover axes built" in r.getMessage()]
