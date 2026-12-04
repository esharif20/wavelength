"""Cover v3 C2+C3: the letter's axes come from the job (requirements and research), each with CV evidence or shown as
a gap; a fixed origin; a set fixed per job; and a lean that rewrites one paragraph on the fast model only."""
import json

import pytest
from fastapi.testclient import TestClient

import app as appmod
import axes
import cover
import deps
from tests.test_cover import StreamLLM
from tests.test_fast import FastLLM, with_fast
from tests.test_tailoring import DID, EID, JOB, UID, env  # noqa: F401  (fixture)

LETTER = ("I am applying for the Backend Engineer role at Acme.\n\n"
          "In my last role I built Go services for card payments and a Redis read-through cache.\n\n"
          "I also wrote pytest suites with coverage gates. I would like to bring that to Acme.")


@pytest.fixture
def job_with_a_gap(env):
    job = {**JOB, "requirements": JOB["requirements"] + ["Fluent spoken Japanese"]}
    env.blob.objs[f"archive/jobs/{EID}.json"] = json.dumps(job).encode()
    env.cover_llm = deps.Budgeted(StreamLLM(["x."]), env.store, 100, name="cover")
    return env


def measure(env, text=LETTER, eid=EID):
    note = cover.Note(env, UID, eid, {}, "")
    return axes.measure(note, axes.cached(note), text)


def test_axes_come_from_the_job_with_evidence_and_a_theme_the_cv_lacks_is_a_gap(job_with_a_gap):
    got = measure(job_with_a_gap)
    labels = [a["label"] for a in got["axes"]]
    assert labels and all(len(a["label"].split()) <= 3 for a in got["axes"])
    # Each label is words from its requirement, as written (never made up).
    reqs = " ".join(JOB["requirements"]).lower()
    assert all(a["label"].lower() in reqs for a in got["axes"])
    assert all(a["evidence"] for a in got["axes"])
    assert [g["label"].lower() in "fluent spoken japanese" for g in got["gaps"]] == [True]
    assert not any("japanese" in a["label"].lower() for a in got["axes"])


def test_the_origin_and_the_set_are_fixed_per_job_and_only_rerank(job_with_a_gap):
    first = measure(job_with_a_gap)
    kept = job_with_a_gap.store.get_tailoring(DID)["cover_axes"]
    centre = list(kept["centre"])
    other = measure(job_with_a_gap, "I am applying for the role.\n\nI wrote pytest suites and coverage gates for every service.")
    again = job_with_a_gap.store.get_tailoring(DID)["cover_axes"]
    assert again["centre"] == centre  # the moving letter never moves the origin
    assert {a["id"] for a in other["axes"]} == {a["id"] for a in first["axes"]}
    # A letter about pytest sits further along the pytest axis than one that barely mentions it.
    py = lambda m: next(a["value"] for a in m["axes"] if a["id"] == 2)  # noqa: E731  (requirement 2: pytest)
    assert py(other) > py(first)


def test_two_jobs_get_different_axes(job_with_a_gap):
    env = job_with_a_gap
    env.blob.objs["archive/jobs/ev2.json"] = json.dumps({"event_id": "ev2", "title": "Data Engineer", "company": "Beta",
        "text": "Pipelines.", "requirements": ["Kafka streaming pipelines", "Java microservices with Spring",
                                                 "PostgreSQL schema design"]}).encode()
    a = {x["label"] for x in measure(env)["axes"]}
    b = {x["label"] for x in measure(env, eid="ev2")["axes"]} | {g["label"] for g in measure(env, eid="ev2")["gaps"]}
    assert a and b and a != b


def lean(env, para, axis, pull, before="I am applying for the Backend Engineer role at Acme.\n\n", after=""):
    out = []
    for raw in cover.stream(cover.Note(env, UID, EID, {}, before, mode="lean", after=after, para=para, axis=axis, pull=pull)):
        name, data = raw.split("\n", 1)
        out.append((name.removeprefix("event: "), json.loads(data.removeprefix("data: "))))
    return out


def test_a_lean_rewrites_one_paragraph_on_the_fast_model_with_the_axis_evidence(job_with_a_gap):
    env = job_with_a_gap
    ax = measure(env)["axes"][0]
    f = FastLLM(pieces=["In my last role I built Go services for card payments, and that is the work I want more of.\n\nIgnored."])
    with_fast(env, f)
    gemini = StreamLLM(["never"])
    env.cover_llm = deps.Budgeted(gemini, env.store, 100, name="cover")
    ev = lean(env, "In my last role I built Go services for card payments.", ax["id"], 0.9)
    assert ev[-1][0] == "done" and ev[-1][1]["text"].startswith("In my last role") and "Ignored" not in ev[-1][1]["text"]
    assert ev[-1][1]["pull"] == 1.0 and gemini.prompts == []
    prompt = f.prompts[0]
    assert "Make the paragraph clearly lean into" in prompt and ax["evidence"][0]["text"] in prompt
    # The api never stores a lean, and no letter is counted.
    assert not any(k.startswith("cover_letters_") for k in env.store.calls)


def test_a_lean_is_refused_with_a_reason_never_a_gemini_call(job_with_a_gap):
    env = job_with_a_gap
    got = measure(env)
    gap = got["gaps"][0]["id"]
    env.fast = None
    assert lean(env, "Some paragraph.", got["axes"][0]["id"], 1)[-1][1]["refused"] == "off"
    with_fast(env, FastLLM())
    assert lean(env, "Some paragraph.", gap, 1)[-1][1]["refused"] == "no CV evidence for this theme"
    # Away from a theme the paragraph does not touch: nothing to give up.
    away = lean(env, "I would like to bring that to Acme.", got["axes"][0]["id"], -1)
    assert away[-1][1]["refused"] == "nothing here to lean away from"
    with_fast(env, FastLLM(), monthly=0)
    assert lean(env, "In my last role I built Go services for card payments.", got["axes"][0]["id"], 1)[-1][1]["refused"]


def test_the_axes_route_measures_with_no_model_call(job_with_a_gap):
    env = job_with_a_gap
    appmod.app.dependency_overrides[appmod.get_deps] = lambda: env
    try:
        r = TestClient(appmod.app).post("/cover/axes", json={"uid": UID, "event_id": EID, "text": LETTER})
    finally:
        appmod.app.dependency_overrides.clear()
    assert r.status_code == 200 and r.json()["axes"] and r.json()["dead_band"] == axes.DEAD_BAND
    assert env.cover_llm.llm.prompts == []


def test_d1_no_text_gives_the_outline_before_a_letter_with_no_model_call(job_with_a_gap):
    env = job_with_a_gap
    appmod.app.dependency_overrides[appmod.get_deps] = lambda: env
    try:
        r = TestClient(appmod.app).post("/cover/axes", json={"uid": UID, "event_id": EID, "text": ""})
    finally:
        appmod.app.dependency_overrides.clear()
    got = r.json()
    assert r.status_code == 200 and got["outline"] and len(got["outline"]) <= axes.OUTLINE_PARAS
    # Each paragraph answers a requirement the CV has evidence for; the gap is never planned.
    assert all(p["bullets"] and p["bullets"][0]["bullet_id"] for p in got["outline"])
    assert all(p["fact"] == -1 or p["fact"] < len(got["facts"]) for p in got["outline"])
    assert env.cover_llm.llm.prompts == []


def test_d1_a_first_draft_follows_the_outline_and_drops_unknown_bullets(job_with_a_gap):
    import cover
    env = job_with_a_gap
    b = env.store.docs["profiles/" + UID]["bullets"][0]
    note = cover.Note(env, UID, EID, {}, "", fresh=True,
                      plan=[{"requirement": "Go services", "bullet": b["id"], "fact": -1}, {"requirement": "X", "bullet": "nope", "fact": 0}])
    assert note.plan == [{"requirement": "Go services", "cv_bullet": b["text"]}]
    assert "The applicant's outline for the body" in note.prompt() and json.dumps(b["text"], ensure_ascii=False) in note.prompt()
