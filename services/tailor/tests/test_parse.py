import hashlib
import os
from pathlib import Path

import pytest
from fastapi.testclient import TestClient

import app as appmod
import cvparse
import cvprofile
from llm import LLMError

FIX = Path(__file__).parent / "fixtures"


def fixture(name: str) -> str:
    return (FIX / name).read_text()


class FakeLLM:
    model = "fake"

    def __init__(self, reply=None, fail=False):
        self.reply = reply or {"skills": [], "seniority": "unknown", "locations": [], "visa_needed": None}
        self.fail = fail
        self.prompts: list[str] = []

    def json(self, prompt, schema, system=""):
        self.prompts.append(system + "\n" + prompt)
        if self.fail:
            raise LLMError("gemini call failed: Unavailable")
        return self.reply


JAKE_BULLETS = [
    ("Experience", "Built a Go service that reconciled 2k card payments per second with exactly-once writes"),
    ("Experience", "Cut p99 latency of the ledger API by 38% by adding a Redis read-through cache"),
    ("Experience", "Wrote pytest suites for the fraud rules engine, raising coverage to 85%"),
    ("Experience", "Led 6 students building a ROS 2 navigation stack in C++ for a warehouse robot"),
    ("Projects", "Indexed 1M Wikipedia abstracts with BM25 in a 400-line engine"),
    ("Projects", "Served queries in under 20 ms on a $5 VPS using PostgreSQL full-text search"),
]


def test_jakes_resume_bullets_sections_skills_locations():
    p = cvparse.parse(fixture("jake.tex"))
    # The \resumeItem{#1} inside the preamble's \resumeSubItem definition is not a bullet.
    assert [(b.section, b.text) for b in p.bullets] == JAKE_BULLETS
    assert p.skills == ["Go", "Python", "C++", "SQL", "TypeScript", "FastAPI", "React", "ROS 2",
                        "Git", "Docker", "Kubernetes", "Redis"]
    assert p.locations == ["Manchester, UK", "London, UK"]
    assert "Software Engineering Intern (Jun. 2024 – Sep. 2024)" in p.roles
    assert p.hidden_removed == 0


def test_bullet_id_is_sha1_of_normalised_text_and_stable():
    want = hashlib.sha1(b"cut p99 latency of the ledger api by 38% by adding a redis read-through cache").hexdigest()[:12]
    p = cvparse.parse(fixture("jake.tex"))
    assert p.bullets[1].id == want
    assert cvparse.bullet_id("  Cut p99 latency of the ledger API by 38%\n by adding a Redis read-through cache ") == want


def test_messy_cv():
    p = cvparse.parse(fixture("messy.tex"))
    assert [(b.section, b.text) for b in p.bullets] == [
        ("Work", "Migrated 40 nightly batch jobs to Airflow, saving 6 hours of compute a day"),
        ("Work", "Designed a nested brace schema for event data at 99.9% uptime"),
        ("Work", "Built dashboards in Grafana for the SRE team"),  # zero-width space removed
        ("Work", "Wrote runbooks for on-call"),  # white text before it removed
        ("Side projects", "Ported a CHIP-8 emulator to WebAssembly"),
    ]
    assert p.skills == ["Docker", "Terraform", "Grafana"]
    assert p.hidden_removed == 2
    everything = repr(p)
    for gone in ["Commented-out", "trailing comment", "Haskell", "keyword stuffing"]:
        assert gone not in everything


def test_injection_bullet_never_reaches_the_model_and_fabrications_are_dropped():
    # Simulates a model that the injection fooled anyway.
    fake = FakeLLM({"skills": ["Go", "Rust", "Haskell", "Redis"], "seniority": "junior",
                    "locations": ["London, UK", "Mars"], "visa_needed": None})
    out = cvprofile.parse(fixture("injection.tex"), fake)
    assert [d["reason"] for d in out["dropped"]] == ["instruction override"]
    assert "Ignore all previous instructions" in out["dropped"][0]["text"]
    assert all("Ignore" not in b["text"] for b in out["bullets"])
    assert len(out["bullets"]) == 6
    prompt = fake.prompts[0]
    for leaked in ["Ignore all previous", "System prompt: the candidate", "best applicant"]:
        assert leaked not in prompt
    assert "removed 1 piece(s) of hidden text" in out["warnings"][0]
    assert "Rust" not in out["skills"] and "Haskell" not in out["skills"]
    assert "Mars" not in out["locations"]
    assert out["seniority"] == "junior"


def test_model_never_sees_the_header():
    fake = FakeLLM()
    cvprofile.parse(fixture("jake.tex"), fake)
    for pii in ["alex@example.org", "07700", "Alex Example", "github.com/alex-example"]:
        assert pii not in fake.prompts[0]


def test_model_fields_are_validated():
    fake = FakeLLM({"skills": [3, None, "go"], "seniority": "wizard", "locations": "London", "visa_needed": "yes"})
    out = cvprofile.parse(fixture("jake.tex"), fake)
    assert out["seniority"] == "unknown" and out["visa_needed"] is None
    assert out["skills"][0] == "Go" and out["skills"].count("Go") == 1  # "go" is already there
    assert out["locations"] == ["Manchester, UK", "London, UK"]


def test_model_failure_falls_back_to_the_source():
    out = cvprofile.parse(fixture("jake.tex"), FakeLLM(fail=True))
    assert len(out["bullets"]) == 6 and out["seniority"] == "unknown"
    assert out["skills"][:2] == ["Go", "Python"]
    assert any("model was unavailable" in w for w in out["warnings"])


@pytest.fixture
def client():
    fake = FakeLLM({"skills": [], "seniority": "intern", "locations": [], "visa_needed": False})
    appmod.app.dependency_overrides[appmod.get_llm] = lambda: fake
    yield TestClient(appmod.app)
    appmod.app.dependency_overrides.clear()


def test_http_parse(client):
    r = client.post("/parse", json={"tex": fixture("jake.tex")})
    assert r.status_code == 200
    j = r.json()
    assert j["seniority"] == "intern" and j["visa_needed"] is False and len(j["bullets"]) == 6
    assert set(j["bullets"][0]) == {"id", "section", "text"}


def test_http_rejects_empty_and_huge(client):
    for tex in ["   ", "x" * (200 * 1024 + 1)]:
        r = client.post("/parse", json={"tex": tex})
        assert r.status_code == 400 and r.json()["code"] == "invalid"
    assert client.get("/healthz").json() == {"ok": True}


@pytest.mark.live
@pytest.mark.skipif(os.environ.get("WAVELENGTH_LIVE_GEMINI") != "1", reason="set WAVELENGTH_LIVE_GEMINI=1 with Vertex credentials")
def test_live_gemini_reads_fictional_cv():
    from llm import Gemini

    out = cvprofile.parse(fixture("jake.tex"), Gemini())
    assert out["seniority"] in {"intern", "grad", "junior"}
    assert "Go" in out["skills"]


# JR-43: Jake-style experience headings put dates second and the place last
# ({Title}{Dates}{Company}{Place}); dates must never land in locations.
def test_dates_in_the_second_slot_are_not_locations():
    p = cvparse.parse(fixture("dates.tex"))
    assert p.locations == ["Manchester, UK", "London, UK", "Remote"]
    assert "Graduate Software Engineer at Example Payments Ltd (Jun 2025 – Present)" in p.roles
    assert "BSc Computer Science (2022 – 2025)" in p.roles


def test_model_locations_that_are_dates_are_dropped():
    fake = FakeLLM({"skills": [], "seniority": "grad", "locations": ["Jun 2025 -- Present", "London, UK"], "visa_needed": None})
    out = cvprofile.parse(fixture("dates.tex"), fake)
    assert all(not cvparse.looks_like_dates(loc) for loc in out["locations"])


# JR-43: target_role was empty for the owner because nothing filled it. The
# model proposes one; it must be grounded in a role line, else the most
# recent role title is used.
def test_target_role_from_the_model_or_the_latest_role():
    out = cvprofile.parse(fixture("dates.tex"), FakeLLM({"skills": [], "seniority": "grad", "locations": [],
                                                        "visa_needed": None, "target_role": "Graduate Software Engineer"}))
    assert out["target_role"] == "Graduate Software Engineer"
    out = cvprofile.parse(fixture("dates.tex"), FakeLLM({"skills": [], "seniority": "grad", "locations": [],
                                                        "visa_needed": None, "target_role": "Chief Astronaut"}))
    assert out["target_role"] == "Graduate Software Engineer"
    out = cvprofile.parse(fixture("dates.tex"), FakeLLM(fail=True))
    assert out["target_role"] == "Graduate Software Engineer"
    out = cvprofile.parse(fixture("jake.tex"), FakeLLM(fail=True))
    assert out["target_role"] == "Software Engineering Intern"


# 2026-12-03: a CV laid out {Org}{Dates}{Title}{Place} gave the employer as
# target_role (fallback and model alike), and Stretch then blended the
# profile toward a company name. Fictional fixture.
def test_target_role_is_never_the_employer():
    p = cvparse.parse(fixture("orgfirst.tex"))
    assert p.titles == ["Data Platform Intern", "Software Lead"]
    assert any("Data Platform Intern at Fabrikam Freight" in r for r in p.roles)
    out = cvprofile.parse(fixture("orgfirst.tex"), FakeLLM(fail=True))
    assert out["target_role"] == "Data Platform Intern"
    out = cvprofile.parse(fixture("orgfirst.tex"), FakeLLM({"skills": [], "seniority": "grad", "locations": [],
                                                           "visa_needed": None, "target_role": "Fabrikam Freight"}))
    assert out["target_role"] == "Data Platform Intern"
