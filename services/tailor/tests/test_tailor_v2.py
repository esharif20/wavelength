"""Tailor v2: the editor sees the CV move toward the job. While the ladder is written the doc carries the rows (the
bullets as written) and an honest stage; a ready tailoring carries each version's cosine to every requirement and
the whole CV's coverage before, for the match ring and the requirement meters. No extra model call for any of it."""
import tailoring
from tests.test_tailoring import DID, EID, UID, env  # noqa: F401  (fixture)


def test_pending_rows_and_stages_then_cover_on_every_version(env):
    seen = []
    merge = env.store.merge_tailoring

    def spy(uid, did, fields):
        if "progress" in fields:
            seen.append((fields["progress"]["stage"], fields["progress"]["done"], fields["progress"]["total"],
                         [b["bullet_id"] for b in fields.get("bullets", [])]))
        return merge(uid, did, fields)
    env.store.merge_tailoring = spy
    calls = len(env.fake.calls)
    assert tailoring.handle(env, UID, EID, 1) == "ready"
    stages = [s[0] for s in seen]
    # Rows first (the bullets as written, before any model call), then each batch written, checking, measuring.
    assert stages[0] == "writing" and seen[0][1] == 0 and seen[0][3]
    assert stages[-2:] == ["checking", "measuring"]
    assert any(s == "writing" and done == total and done > 0 for s, done, total, _ in seen)
    t = env.store.get_tailoring(DID)
    assert "progress" not in t  # gone once ready
    n = len(t["requirements"])
    assert n and len(t["coverage_base"]) == n
    for b in t["bullets"]:
        for rung in b["ladder"]:
            assert len(rung["cover"]) == n and all(-1 <= c <= 1 for c in rung["cover"])
            for a in rung.get("alternatives") or []:
                assert len(a["cover"]) == n
    # The whole CV covers each requirement at least as well as any one tailored bullet as written.
    for b in t["bullets"]:
        assert all(base >= c - 1e-3 for base, c in zip(t["coverage_base"], b["ladder"][0]["cover"]))
    assert len(env.fake.calls) > calls  # the ladder ran; progress itself makes no model call


from fastapi.testclient import TestClient  # noqa: E402

import app as appmod  # noqa: E402
from tests.test_fast import FastLLM, with_fast  # noqa: E402


def _client(env):
    appmod.app.dependency_overrides[appmod.get_deps] = lambda: env
    return TestClient(appmod.app)


def test_live_steer_is_off_by_default_and_calls_nothing(env, monkeypatch):
    monkeypatch.delenv("TAILOR_FAST", raising=False)
    tailoring.handle(env, UID, EID, 1)
    f = FastLLM(["Wrote Go services."])
    with_fast(env, f)
    bid = env.store.get_tailoring(DID)["bullets"][0]["bullet_id"]
    try:
        r = _client(env).post("/tailor/steer", json={"uid": UID, "event_id": EID, "bullet_id": bid, "requirement": 2})
    finally:
        appmod.app.dependency_overrides.clear()
    assert r.status_code == 404 and r.json()["code"] == "off"
    assert f.prompts == []


def test_live_steer_on_goes_fast_redacted_then_guard_and_a_gemini_claim_check(env, monkeypatch):
    monkeypatch.setenv("TAILOR_FAST", "1")
    tailoring.handle(env, UID, EID, 1)
    t = env.store.get_tailoring(DID)
    b = t["bullets"][0]
    f = FastLLM([b["original"].rstrip(".") + "."])
    with_fast(env, f)
    gemini_before = len(env.fake.calls)
    body = {"uid": UID, "event_id": EID, "bullet_id": b["bullet_id"], "requirement": 2}
    try:
        first = _client(env).post("/tailor/steer", json=body)
        # Shown fast: the local guard only, no Gemini call yet, nothing kept, Keep waits for the claim check.
        assert first.status_code == 200, first.text
        shown = first.json()
        assert shown["pending"] and shown["guard"]["ok"] and shown["guard"]["claim_ok"] is None
        assert len(env.fake.calls) == gemini_before and "live" not in env.store.get_tailoring(DID)
        r = _client(env).post("/tailor/steer", json=body)
    finally:
        appmod.app.dependency_overrides.clear()
    assert r.status_code == 200, r.text
    got = r.json()
    assert got["provider"] == "cerebras" and len(f.prompts) == 1  # the second call checks, it does not write again
    assert got["draft"] == shown["draft"] and "pending" not in got
    assert "jake" not in f.prompts[0].lower()  # the CV header's name is redacted before it leaves
    assert len(env.fake.calls) == gemini_before + 1  # the claim check, on Gemini; the fast model never marks its own work
    assert set(got["guard"]) >= {"ok", "claim_ok", "reasons"}
    after = env.store.get_tailoring(DID)
    assert got["guard"]["ok"] and got["guard"]["claim_ok"], got
    assert after["live"][b["bullet_id"]]["text"] == got["draft"]  # kept so /render can print it as choice -1


def _steer(env, f, **body):
    """The web's two calls: the draft, then (when it is shown pending) the same call again for its claim check."""
    with_fast(env, f)
    try:
        r = _client(env).post("/tailor/steer", json={"uid": UID, "event_id": EID, **body})
        if r.status_code == 200 and r.json().get("pending"):
            r = _client(env).post("/tailor/steer", json={"uid": UID, "event_id": EID, **body})
        return r
    finally:
        appmod.app.dependency_overrides.clear()


def test_shorten_goes_fast_with_a_char_limit_and_a_kept_draft_renders_as_choice_minus_one(env, monkeypatch):
    monkeypatch.setenv("TAILOR_FAST", "1")
    tailoring.handle(env, UID, EID, 1)
    b = env.store.get_tailoring(DID)["bullets"][0]
    words = b["original"].rstrip(".").split()
    short = " ".join(words[: max(3, len(words) - 2)]) + "."
    f = FastLLM([short])
    r = _steer(env, f, bullet_id=b["bullet_id"], mode="shorten")
    assert r.status_code == 200, r.text
    got = r.json()
    assert got["mode"] == "shorten" and "max_chars" in f.prompts[0]
    assert got["guard"]["ok"] and got["guard"]["claim_ok"], got
    pdf, _, _ = tailoring.render(env, UID, EID, {b["bullet_id"]: -1})
    assert pdf


def test_choice_minus_one_without_a_kept_draft_is_refused(env):
    tailoring.handle(env, UID, EID, 1)
    b = env.store.get_tailoring(DID)["bullets"][0]
    import pytest
    with pytest.raises(ValueError):
        tailoring.render(env, UID, EID, {b["bullet_id"]: -1})


def test_live_steer_says_plainly_when_the_fast_share_is_spent(env, monkeypatch):
    monkeypatch.setenv("TAILOR_FAST", "1")
    tailoring.handle(env, UID, EID, 1)
    b = env.store.get_tailoring(DID)["bullets"][0]
    with_fast(env, FastLLM([b["original"] + " x"]), monthly=1)  # a share too small for one call
    try:
        r = _client(env).post("/tailor/steer", json={"uid": UID, "event_id": EID, "bullet_id": b["bullet_id"], "requirement": 2})
    finally:
        appmod.app.dependency_overrides.clear()
    assert r.status_code == 429 and r.json()["code"] == "fast_unavailable"


def test_a_busy_fast_model_is_retried_once_and_never_a_429_to_the_web(env, monkeypatch):
    import fast
    monkeypatch.setenv("TAILOR_FAST", "1")
    tailoring.handle(env, UID, EID, 1)
    b = env.store.get_tailoring(DID)["bullets"][0]
    orig = b["original"].rstrip(".")
    f = SeqLLM(orig.replace(orig.split()[0], orig.split()[0] + " and shipped", 1))
    busy = {"n": 1}
    real = f.stream

    def stream(*a, **k):
        if busy["n"]:
            busy["n"] -= 1
            f.prompts.append(a[0])
            raise fast.RateLimited("cerebras 429 retry-after=0.5")
        return real(*a, **k)
    f.stream = stream
    slept = []
    with_fast(env, f)
    env.fast.sleep = slept.append
    try:
        r = _client(env).post("/tailor/steer", json={"uid": UID, "event_id": EID, "bullet_id": b["bullet_id"], "requirement": 2})
        assert r.status_code == 200 and r.json()["pending"], r.text
        assert slept == [0.5]  # waited the provider's Retry-After, then the one retry answered
        busy["n"] = 5  # busy past the retry: a 503 to try again, not "spent for today"
        env.fast._blocked_until = -1e9
        env.store.merge_tailoring(UID, DID, {"live_pending": {b["bullet_id"]: {"state": "checked"}}})
        r = _client(env).post("/tailor/steer", json={"uid": UID, "event_id": EID, "bullet_id": b["bullet_id"], "requirement": 2})
    finally:
        appmod.app.dependency_overrides.clear()
    assert r.status_code == 503 and r.json()["code"] == "model_unavailable"


def test_a_claim_check_that_fails_after_the_draft_is_shown_is_reported_and_not_kept(env, monkeypatch):
    monkeypatch.setenv("TAILOR_FAST", "1")
    tailoring.handle(env, UID, EID, 1)
    b = env.store.get_tailoring(DID)["bullets"][0]
    orig = b["original"].rstrip(".")
    f = SeqLLM(orig.replace(orig.split()[0], orig.split()[0] + " and shipped", 1))
    tailoring._claims, real = (lambda llm, pairs: {"live": (False, ["shipped"])}), tailoring._claims
    try:
        got = _steer(env, f, bullet_id=b["bullet_id"], requirement=2).json()
    finally:
        tailoring._claims = real
    assert not got["guard"]["ok"] and got["guard"]["claim_ok"] is False and got["guard"]["unsupported"] == ["shipped"]
    assert got["text"] == b["original"] and "live" not in env.store.get_tailoring(DID)
    # One repair round, told what not to add, before the refusal stands.
    assert len(f.prompts) == 2 and "Do not add: shipped. Reframe only facts already in the bullet." in f.prompts[1]
    # The parked draft is spent: the next press writes again.
    assert env.store.get_tailoring(DID)["live_pending"][b["bullet_id"]]["state"] == "checked"


def test_a_bullet_with_no_evidence_for_the_requirement_makes_no_model_call(env, monkeypatch):
    monkeypatch.setenv("TAILOR_FAST", "1")
    tailoring.handle(env, UID, EID, 1)
    t = env.store.get_tailoring(DID)
    b = t["bullets"][0]
    env.store.merge_tailoring(UID, DID, {"requirements": ["Fluent Mandarin negotiation with zoological suppliers"]})
    for x in t["bullets"]:
        for rung in x["ladder"]:
            rung["cover"] = [0.3]
    env.store.merge_tailoring(UID, DID, {"bullets": t["bullets"]})
    f = FastLLM(["anything"])
    got = _steer(env, f, bullet_id=b["bullet_id"], requirement=0).json()
    assert f.prompts == [] and got["guard"]["reasons"] == ["no_evidence"] and got["text"] == b["original"]


def test_evidence_is_a_shared_term_or_skill_never_a_cosine_alone():
    import steer
    assert steer.evidence("Deployed Go services on Kubernetes", "Experience deploying to Kubernetes")
    assert steer.evidence("Wrote C++ trading engines", "C++ in production")
    assert steer.evidence("Wrote pytest suites for the rules engine", "Strong Python testing")  # a synonym
    assert not steer.evidence("Ran the chess club", "Strong experience with AWS")
    # Generic verbs are not evidence: "developed" alone does not tie a bullet to a requirement.
    assert not steer.evidence("Developed a chess engine", "Developing software for vulnerability management")


def test_a_tailoring_without_cosines_gets_them_computed_and_returned_before_the_evidence_check(env, monkeypatch):
    monkeypatch.setenv("TAILOR_FAST", "1")
    tailoring.handle(env, UID, EID, 1)
    t = env.store.get_tailoring(DID)
    for x in t["bullets"]:
        for rung in x["ladder"]:
            rung.pop("cover", None)
    env.store.merge_tailoring(UID, DID, {"bullets": t["bullets"]})
    b = t["bullets"][0]
    orig = b["original"].rstrip(".")
    f = SeqLLM(orig.replace(orig.split()[0], orig.split()[0] + " and shipped", 1))
    with_fast(env, f)
    try:
        got = _client(env).post("/tailor/steer", json={"uid": UID, "event_id": EID, "bullet_id": b["bullet_id"], "requirement": 2}).json()
    finally:
        appmod.app.dependency_overrides.clear()
    n = len(t["requirements"])
    assert set(got["covers"]) == {x["bullet_id"] for x in t["bullets"]} and all(len(c) == n for c in got["covers"].values())
    kept = env.store.get_tailoring(DID)["bullets"]
    assert all(len(x["ladder"][0]["cover"]) == n for x in kept)  # stored: the next open ranks with them


def test_unknown_mode_is_refused(env, monkeypatch):
    monkeypatch.setenv("TAILOR_FAST", "1")
    tailoring.handle(env, UID, EID, 1)
    b = env.store.get_tailoring(DID)["bullets"][0]
    r = _steer(env, FastLLM([]), bullet_id=b["bullet_id"], mode="longer")
    assert r.status_code == 422


def test_a_steer_that_adds_a_tool_is_shown_but_not_kept(env, monkeypatch):
    monkeypatch.setenv("TAILOR_FAST", "1")
    tailoring.handle(env, UID, EID, 1)
    b = env.store.get_tailoring(DID)["bullets"][0]
    r = _steer(env, FastLLM([b["original"].rstrip(".") + " on Kubernetes and Terraform at Zorblax."]),
               bullet_id=b["bullet_id"], requirement=2)
    got = r.json()
    assert r.status_code == 200 and not got["guard"]["ok"] and got["text"] == b["original"]
    assert "live" not in env.store.get_tailoring(DID)


class SeqLLM(FastLLM):
    """A Cerebras stand-in that answers each call with the next scripted text."""

    def __init__(self, *texts):
        super().__init__()
        self.texts = list(texts)

    def stream(self, prompt, system="", max_output=1024, usage=None):
        self.pieces = [self.texts[min(len(self.prompts), len(self.texts) - 1)]]
        return super().stream(prompt, system, max_output, usage)


def test_a_refused_steer_is_asked_again_with_what_was_refused_and_the_honest_draft_is_kept(env, monkeypatch):
    # Live 2026-12-05: the model appended the requirement's claims and every chip came back "Not used".
    monkeypatch.setenv("TAILOR_FAST", "1")
    tailoring.handle(env, UID, EID, 1)
    b = env.store.get_tailoring(DID)["bullets"][0]
    orig = b["original"].rstrip(".")
    honest = orig.replace(orig.split()[0], orig.split()[0] + " and shipped", 1)
    f = SeqLLM(orig + " on Kubernetes at Zorblax", honest)
    r = _steer(env, f, bullet_id=b["bullet_id"], requirement=2)
    got = r.json()
    assert r.status_code == 200 and len(f.prompts) == 2, got
    assert "Do not add:" in f.prompts[1] and "Kubernetes" in f.prompts[1] and "Reframe only facts" in f.prompts[1]
    assert got["guard"]["ok"] and got["draft"] == honest
    assert env.store.get_tailoring(DID)["live"][b["bullet_id"]]["text"] == honest


def test_a_steer_that_still_invents_after_the_retry_stays_refused_and_unkept(env, monkeypatch):
    monkeypatch.setenv("TAILOR_FAST", "1")
    tailoring.handle(env, UID, EID, 1)
    b = env.store.get_tailoring(DID)["bullets"][0]
    f = SeqLLM(b["original"].rstrip(".") + " on Kubernetes at Zorblax", b["original"].rstrip(".") + " using Terraform at Zorblax")
    got = _steer(env, f, bullet_id=b["bullet_id"], requirement=2).json()
    assert len(f.prompts) == 2 and not got["guard"]["ok"] and got["text"] == b["original"]
    assert "live" not in env.store.get_tailoring(DID)


def test_a_steer_that_only_repeats_the_bullet_says_so_and_keeps_nothing(env, monkeypatch):
    monkeypatch.setenv("TAILOR_FAST", "1")
    tailoring.handle(env, UID, EID, 1)
    b = env.store.get_tailoring(DID)["bullets"][1]
    got = _steer(env, SeqLLM(b["original"]), bullet_id=b["bullet_id"], requirement=1).json()
    assert not got["guard"]["ok"] and got["guard"]["reasons"] == ["unchanged"]
    assert "live" not in env.store.get_tailoring(DID)


def _fiction(env, monkeypatch, req):
    """A tailoring whose requirement 0 is a fictional one, checked by the real truth guard (echo trap included)."""
    import deps
    monkeypatch.setenv("TAILOR_FAST", "1")
    tailoring.handle(env, UID, EID, 1)
    env.guard = deps.truth_guard
    env.store.merge_tailoring(UID, DID, {"requirements": [req.replace("dispatch", "fraud rules")]})
    t = env.store.get_tailoring(DID)
    for x in t["bullets"]:
        x["ladder"][0]["cover"] = [0.8]
    env.store.merge_tailoring(UID, DID, {"bullets": t["bullets"]})
    return t["bullets"][0]


def test_a_draft_that_copies_the_requirements_words_is_asked_again_and_the_honest_one_kept(env, monkeypatch):
    b = _fiction(env, monkeypatch, "Owns dispatch reliability with high accountability and ownership across squads")
    orig = b["original"].rstrip(".")
    honest = orig.replace(orig.split()[0], orig.split()[0] + " and owned", 1)
    f = SeqLLM(orig + ", with high accountability and ownership across squads", honest)  # the bullet shares "fraud rules"
    got = _steer(env, f, bullet_id=b["bullet_id"], requirement=0).json()
    assert len(f.prompts) == 2 and "copy the requirement" in f.prompts[1], f.prompts
    assert got["guard"]["ok"] and got["draft"] == honest
    assert env.store.get_tailoring(DID)["live"][b["bullet_id"]]["text"] == honest


def test_a_draft_that_only_drops_facts_is_asked_again_then_stays_as_written(env, monkeypatch):
    b = _fiction(env, monkeypatch, "Owns dispatch reliability across squads")
    cut = " ".join(b["original"].split()[:4])
    f = SeqLLM(cut, cut)
    got = _steer(env, f, bullet_id=b["bullet_id"], requirement=0).json()
    assert len(f.prompts) == 2 and "only dropped facts" in f.prompts[1]
    assert not got["guard"]["ok"] and got["guard"]["reasons"] == ["unchanged"] and got["text"] == b["original"]
    assert "live" not in env.store.get_tailoring(DID)


def test_a_cut_then_an_honest_reorder_keeps_the_reorder(env, monkeypatch):
    b = _fiction(env, monkeypatch, "Owns dispatch reliability across squads")
    words = b["original"].rstrip(".").split()
    reordered = " ".join(words[:2] + ["and", "shipped"] + words[2:])
    f = SeqLLM(" ".join(words[:4]), reordered)
    got = _steer(env, f, bullet_id=b["bullet_id"], requirement=0).json()
    assert got["guard"]["ok"] and got["draft"] == reordered
    assert "live" in env.store.get_tailoring(DID)


def test_the_steer_prompt_asks_to_lead_with_the_matching_fact_and_not_to_copy_the_requirement(env, monkeypatch):
    b = _fiction(env, monkeypatch, "Owns dispatch reliability across squads")
    f = SeqLLM(b["original"].rstrip(".") + " and shipped")
    _steer(env, f, bullet_id=b["bullet_id"], requirement=0)
    assert "best matches the requirement" in f.systems[0] and "five or more words" in f.systems[0]


def test_drops_only_reads_a_cut_but_not_a_reorder_or_a_swap():
    import steer
    o = "Cut p99 latency of the ledger API by 38% by adding a Redis read-through cache"
    assert steer.drops_only(o, "Cut p99 latency of the ledger API by 38%")
    assert not steer.drops_only(o, o)
    assert not steer.drops_only(o, "Adding a Redis read-through cache cut p99 latency of the ledger API by 38%")
    assert not steer.drops_only(o, "Reduced p99 latency of the ledger API by 38% by adding a Redis read-through cache")


def test_requirement_kinds_background_skill_other():
    import steer
    for r in ("A recent graduate with a background in STEM", "3–5 years of professional software development experience.",
              "MSc degree in a STEM field.", "Strong academic background in a quantitative discipline", "Right to work in the UK"):
        assert steer.kind(r) == "background", r
    assert steer.kind("Confident in Python and excited to develop skills in PyTorch or TensorFlow") == "skill"
    assert steer.kind("Go services for card payments") == "skill"
    assert steer.kind("Eager to go the extra mile with ownership") == "other"
    assert steer.kind("A problem-solver who thrives in collaborative teams") == "other"
    assert steer.skills_in("Led 6 students building a ROS 2 navigation stack in C++") == {"c++"}
    assert "python" in steer.skills_in("Wrote pytest suites for the fraud rules engine")


def _req(env, monkeypatch, req):
    monkeypatch.setenv("TAILOR_FAST", "1")
    tailoring.handle(env, UID, EID, 1)
    env.store.merge_tailoring(UID, DID, {"requirements": [req]})
    t = env.store.get_tailoring(DID)
    for x in t["bullets"]:
        x["ladder"][0]["cover"] = [0.8]
    env.store.merge_tailoring(UID, DID, {"bullets": t["bullets"]})
    return t["bullets"]


def test_a_background_ask_and_a_skill_the_bullet_never_names_make_no_model_call(env, monkeypatch):
    bs = _req(env, monkeypatch, "MSc degree in a STEM field")
    f = FastLLM(["anything"])
    assert _steer(env, f, bullet_id=bs[0]["bullet_id"], requirement=0).json()["guard"]["reasons"] == ["background"]
    bs = _req(env, monkeypatch, "Confident in Kubernetes and Terraform")
    assert _steer(env, f, bullet_id=bs[0]["bullet_id"], requirement=0).json()["guard"]["reasons"] == ["no_evidence"]
    assert f.prompts == []


def test_a_draft_that_talks_about_the_bullet_is_unchanged_not_a_rewrite(env, monkeypatch):
    b = _fiction(env, monkeypatch, "Owns dispatch reliability across squads")
    f = SeqLLM("Nothing in the bullet bears on the requirement, so it stays as written.")
    got = _steer(env, f, bullet_id=b["bullet_id"], requirement=0).json()
    assert got["guard"]["reasons"] == ["unchanged"] and got["text"] == b["original"] and len(f.prompts) == 2  # + the lead retry
    assert "live" not in env.store.get_tailoring(DID)


def test_a_claim_check_refusal_gets_one_repair_round_and_the_repaired_draft_is_kept(env, monkeypatch):
    # Live 2026-12-06: "it adds 'individual coaching', 'technical support'" ended every click; one repair saves it.
    monkeypatch.setenv("TAILOR_FAST", "1")
    tailoring.handle(env, UID, EID, 1)
    b = env.store.get_tailoring(DID)["bullets"][0]
    words = b["original"].split()
    padded = b["original"].rstrip(".") + " and technical support"
    reordered = " ".join(words[2:] + words[:2])
    f = SeqLLM(padded, reordered)
    checks = iter([{"live": (False, ["technical support"])}, {"live": (True, [])}])
    tailoring._claims, real = (lambda llm, pairs: next(checks)), tailoring._claims
    try:
        got = _steer(env, f, bullet_id=b["bullet_id"], requirement=2).json()
    finally:
        tailoring._claims = real
    assert "Do not add: technical support." in f.prompts[1]
    assert got["guard"]["ok"] and got["guard"]["claim_ok"] and got["draft"] == reordered and got["text"] == reordered
    assert env.store.get_tailoring(DID)["live"][b["bullet_id"]]["text"] == reordered


def test_a_pasted_job_with_no_requirement_list_gets_them_from_its_text():
    lines = ["Machine Learning Engineer",
             "Lumen Retail personalises shopping for 3 million customers. The ML engineer trains and serves ranking "
             "models in PyTorch, builds feature pipelines, runs A/B tests and monitors models in production. Python, "
             "PyTorch and experience deploying models are required."]
    assert tailoring.requirements_from_text(lines, "Machine Learning Engineer") == [
        "The ML engineer trains and serves ranking models in PyTorch", "builds feature pipelines",
        "runs A/B tests and monitors models in production", "Python, PyTorch and experience deploying models are required"]
    # A list in the ad is taken line by line; a thousands comma does not split a clause.
    assert tailoring.requirements_from_text(["About us", "- Go and SQL", "* Owning on-call for 50,000 users"]) == [
        "Go and SQL", "Owning on-call for 50,000 users"]
    reqs, _, _ = tailoring.screen_job({"title": "Backend Engineer", "requirements": [], "text":
                                       "Backend Engineer\nYou will design Go services that plan 50,000 deliveries a day, "
                                       "own a Postgres schema, and improve API latency."})
    assert reqs == ["You will design Go services that plan 50,000 deliveries a day", "own a Postgres schema",
                    "improve API latency"]


def test_a_ready_tailoring_with_no_requirements_is_rebuilt_not_skipped(env):
    import json
    job = {**json.loads(env.blob.objs[f"archive/jobs/{EID}.json"]), "requirements": []}
    job["text"] = "Backend Engineer\nYou will write pytest suites and own the fraud rules engine."
    env.blob.objs[f"archive/jobs/{EID}.json"] = json.dumps(job).encode()
    assert tailoring.handle(env, UID, EID, 1) == "ready"
    t = env.store.get_tailoring(DID)
    assert t["requirements"] == ["You will write pytest suites and own the fraud rules engine"]
    env.store.merge_tailoring(UID, DID, {"requirements": []})  # as made before requirements were read from the text
    assert tailoring.handle(env, UID, EID, 1) == "ready"
    assert env.store.get_tailoring(DID)["requirements"]
    assert tailoring.handle(env, UID, EID, 1) == "unchanged"
    # An ad that still yields no requirements is not rebuilt on every open: the api's republish costs nothing.
    job["text"] = "Backend Engineer"
    env.blob.objs[f"archive/jobs/{EID}.json"] = json.dumps(job).encode()
    assert tailoring.handle(env, UID, EID, 1) == "ready" and not env.store.get_tailoring(DID)["requirements"]
    calls = len(env.fake.calls)
    assert tailoring.handle(env, UID, EID, 1) == "unchanged" and len(env.fake.calls) == calls


def _untailored(env):
    t = env.store.get_tailoring(DID)
    inside = {b["bullet_id"] for b in t["bullets"]}
    return next(b for b in env.store.get_profile(UID)["bullets"] if b["id"] not in inside)


def test_a_cv_bullet_outside_the_tailoring_is_taken_in_steered_and_renders_as_minus_one(env, monkeypatch):
    monkeypatch.setenv("TAILOR_FAST", "1")
    tailoring.handle(env, UID, EID, 1)
    pb = _untailored(env)
    env.store.merge_tailoring(UID, DID, {"requirements": [pb["text"].split()[1] + " " + pb["text"].split()[2]]})
    words = pb["text"].rstrip(".").split()
    reordered = " ".join(words[1:] + words[:1])
    got = _steer(env, SeqLLM(reordered), bullet_id=pb["id"], requirement=0).json()
    assert got["guard"]["ok"] and got["text"] == reordered
    t = env.store.get_tailoring(DID)
    row = next(b for b in t["bullets"] if b["bullet_id"] == pb["id"])
    # Grounded in the owner's own CV: the row's original is their bullet as written, and the checks ran against it.
    assert row["original"] == pb["text"] and row["adopted"] and len(row["ladder"][0]["cover"]) == 1
    assert t["live"][pb["id"]]["text"] == reordered
    _, _, _ = tailoring.render(env, UID, EID, {pb["id"]: -1})


def test_another_users_bullet_id_is_not_found_and_nothing_is_taken_in(env, monkeypatch):
    monkeypatch.setenv("TAILOR_FAST", "1")
    tailoring.handle(env, UID, EID, 1)
    env.store.docs["profiles/mallory"] = {"status": "ready", "bullets": [{"id": "feedfacecafe", "section": "Experience",
                                                                          "text": "Ran payments at a bank for 9 years"}]}
    n = len(env.store.get_tailoring(DID)["bullets"])
    f = FastLLM(["anything"])
    r = _steer(env, f, bullet_id="feedfacecafe", requirement=0)
    assert r.status_code == 404 and f.prompts == []
    assert len(env.store.get_tailoring(DID)["bullets"]) == n


def _old_reqless(env):
    """A ready tailoring made before requirements were read from the ad's text, with a kept live draft (review #1)."""
    import json
    tailoring.handle(env, UID, EID, 1)
    t = env.store.get_tailoring(DID)
    b = t["bullets"][0]
    env.store.merge_tailoring(UID, DID, {"requirements": [], "live": {b["bullet_id"]: {"text": "Kept draft.", "mode": "shorten",
                                                                                        "requirement": 0}}})
    job = {**json.loads(env.blob.objs[f"archive/jobs/{EID}.json"]), "requirements": []}
    job["text"] = "Backend Engineer\nYou will write Go services for card payments and pytest suites."
    env.blob.objs[f"archive/jobs/{EID}.json"] = json.dumps(job).encode()
    # As made from this very ad (a heal sees the same CV and job hashes), before the ad's text was read.
    env.store.merge_tailoring(UID, DID, {"job_hash": tailoring._sha(env.blob.objs[f"archive/jobs/{EID}.json"])})
    return b


def test_a_heal_rebuild_keeps_the_owners_kept_live_drafts_and_their_rows(env):
    b = _old_reqless(env)
    # The rebuilt tailoring may choose other bullets: the kept draft's row must stay so it still renders as -1.
    tailoring.select, real = (lambda bullets, reqs, job_text, embedder: (lambda c, q, v: ([x for x in c if x[0]["id"] != b["bullet_id"]], q, v))(*real(bullets, reqs, job_text, embedder))), tailoring.select
    try:
        assert tailoring.handle(env, UID, EID, 1) == "ready"
    finally:
        tailoring.select = real
    t = env.store.get_tailoring(DID)
    assert t["requirements"] and t["live"][b["bullet_id"]]["text"] == "Kept draft."
    assert b["bullet_id"] in {x["bullet_id"] for x in t["bullets"]}
    tailoring.render(env, UID, EID, {b["bullet_id"]: -1})


def test_a_heal_rebuild_that_fails_puts_the_ready_tailoring_back(env):
    from deps import BudgetExceeded
    b = _old_reqless(env)

    def broke(*a, **k):
        raise BudgetExceeded()
    tailoring.build, real = broke, tailoring.build
    try:
        assert tailoring.handle(env, UID, EID, 1).startswith("failed")
    finally:
        tailoring.build = real
    t = env.store.get_tailoring(DID)
    assert t["status"] == "ready" and t["live"][b["bullet_id"]]["text"] == "Kept draft."


def test_two_overlapping_adopts_keep_both_rows(env, monkeypatch):
    # Review #3: each adopt wrote the whole bullets array from its own stale read; the second dropped the first's row.
    import steer
    monkeypatch.setenv("TAILOR_FAST", "1")
    tailoring.handle(env, UID, EID, 1)
    import copy
    stale = copy.deepcopy(env.store.get_tailoring(DID))  # both adopts read the doc before either wrote
    inside = {b["bullet_id"] for b in stale["bullets"]}
    out = [b["id"] for b in env.store.get_profile(UID)["bullets"] if b["id"] not in inside][:2]
    assert len(out) == 2
    for bid in out:
        steer._adopt(env, UID, DID, copy.deepcopy(stale), bid)
    got = {b["bullet_id"] for b in env.store.get_tailoring(DID)["bullets"]}
    assert set(out) <= got and inside <= got


# TK-1 (live 2026-12-06: 4 of 15 chips came back "unchanged", 60% keepable): the model returns the bullet as written
# when the matching fact sits late in it. One retry names the exact terms to lead with; a bullet that already leads with
# them says so instead of "nothing speaks to that".
def test_an_unchanged_draft_is_retried_once_naming_the_terms_to_lead_with(env, monkeypatch):
    monkeypatch.setenv("TAILOR_FAST", "1")
    tailoring.handle(env, UID, EID, 1)
    b = env.store.get_tailoring(DID)["bullets"][1]  # "...by adding a Redis read-through cache" vs requirement 1
    lead = "Cut p99 latency by 38% of the ledger API by adding a Redis read-through cache"
    f = SeqLLM(b["original"], lead)
    got = _steer(env, f, bullet_id=b["bullet_id"], requirement=1).json()
    assert len(f.prompts) == 2, f.prompts
    assert "comes first" in f.prompts[1] and "Redis" in f.prompts[1] and "cache" in f.prompts[1]
    assert "latency," not in f.prompts[1].split("through:")[1]  # names what sits late, not what already leads
    assert got["guard"]["ok"] and got["draft"] == lead, got["guard"]
    assert env.store.get_tailoring(DID)["live"][b["bullet_id"]]["text"] == lead


def test_an_unchanged_draft_after_the_retry_stays_unchanged_and_costs_two_calls_at_most(env, monkeypatch):
    monkeypatch.setenv("TAILOR_FAST", "1")
    tailoring.handle(env, UID, EID, 1)
    b = env.store.get_tailoring(DID)["bullets"][1]
    f = SeqLLM(b["original"], b["original"], b["original"])
    got = _steer(env, f, bullet_id=b["bullet_id"], requirement=1).json()
    assert len(f.prompts) == 2 and not got["guard"]["ok"] and got["guard"]["reasons"] == ["unchanged"]
    assert got["text"] == b["original"] and "live" not in env.store.get_tailoring(DID)


def test_a_bullet_that_already_leads_with_the_requirement_says_it_already_covers_it_with_no_retry(env, monkeypatch):
    monkeypatch.setenv("TAILOR_FAST", "1")
    tailoring.handle(env, UID, EID, 1)
    b = env.store.get_tailoring(DID)["bullets"][0]  # "Wrote pytest suites ..." vs "pytest suites and coverage"
    f = SeqLLM(b["original"], b["original"])
    got = _steer(env, f, bullet_id=b["bullet_id"], requirement=2).json()
    assert len(f.prompts) == 1, f.prompts
    assert not got["guard"]["ok"] and got["guard"]["reasons"] == ["already_covers"] and got["text"] == b["original"]
    assert "live" not in env.store.get_tailoring(DID)


def test_a_refused_draft_that_then_comes_back_unchanged_is_not_retried_a_third_time(env, monkeypatch):
    monkeypatch.setenv("TAILOR_FAST", "1")
    tailoring.handle(env, UID, EID, 1)
    b = env.store.get_tailoring(DID)["bullets"][1]
    f = SeqLLM(b["original"].rstrip(".") + " on Kubernetes at Zorblax", b["original"], b["original"])
    got = _steer(env, f, bullet_id=b["bullet_id"], requirement=1).json()
    assert len(f.prompts) == 2 and got["guard"]["reasons"] == ["unchanged"]
