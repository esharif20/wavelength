"""Review JR-5 #5: hostile .tex under the 200 KB limit must parse in bounded time."""
import time

import pytest

import cvparse
import cvprofile
from tests.test_parse import FakeLLM

BODY = "\\documentclass{article}\\begin{document}%s\\end{document}"

HOSTILE = {
    "unclosed resumeItem": "\\resumeItem{" * 16000,
    "nested resumeItem": "\\resumeItem{" * 8000 + "x" + "}" * 8000,
    "unclosed section": "\\section{" * 18000,
    "phantom spam": "\\phantom{}" * 18000,
    "white color spam": "{" + "\\color{white}" * 14000 + "}",
    "many items": "\\begin{itemize}" + "\\item a " * 24000 + "\\end{itemize}",
    "deep braces in a bullet": "\\resumeItem{" + "{" * 3000 + "x" + "}" * 3000 + "}",
}


@pytest.mark.parametrize("name", HOSTILE)
def test_hostile_input_is_bounded(name):
    tex = BODY % HOSTILE[name]
    assert len(tex.encode()) <= 200 * 1024
    t0 = time.monotonic()
    try:
        p = cvparse.parse(tex)
        assert len(p.bullets) <= cvparse.MAX_BULLETS
    except cvparse.ParseError:
        pass  # refusing is fine; hanging is not
    assert time.monotonic() - t0 < 2.0, f"{name} took {time.monotonic() - t0:.1f}s"


def test_parse_error_becomes_invalid_not_a_crash(monkeypatch):
    monkeypatch.setattr(cvparse, "DEADLINE_S", 0.0)
    from fastapi.testclient import TestClient
    import app as appmod

    appmod.app.dependency_overrides[appmod.get_llm] = lambda: FakeLLM()
    try:
        r = TestClient(appmod.app).post("/parse", json={"tex": BODY % ("\\resumeItem{a}" * 50)})
    finally:
        appmod.app.dependency_overrides.clear()
    assert r.status_code == 400 and r.json()["code"] == "invalid"
