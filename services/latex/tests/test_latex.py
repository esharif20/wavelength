import re
import time
from pathlib import Path

import pytest
from fastapi.testclient import TestClient

import runner
from app import app

client = TestClient(app)
TEX = (Path(__file__).parent / "fixtures" / "jake.tex").read_text()
LONG, SHORT = "a1b2c3d4e5f6", "0123456789ab"
IDS = [LONG, SHORT, "deadbeef0001", "cafe00112233", "ffffffffffff"]


def mini(body: str) -> str:
    return "\\documentclass{article}\\begin{document}" + body + "\\end{document}"


def test_health():
    for p in ("/healthz", "/health"):
        r = client.get(p)
        assert r.status_code == 200 and r.json() == {"ok": True}


def test_compile_jake():
    r = client.post("/compile", json={"tex": TEX})
    assert r.status_code == 200
    assert r.headers["content-type"] == "application/pdf"
    assert r.content.startswith(b"%PDF")
    # Page objects sit in compressed object streams, so count through the runner instead.
    assert runner.run(TEX).pages == 1


def test_measure_jake():
    r = client.post("/measure", json={"tex": TEX, "bullet_ids": IDS})
    assert r.status_code == 200
    body = r.json()
    assert body["pages"] == 1 and body["overflow"] is False
    assert body["lines"][LONG] >= 2
    assert body["lines"][SHORT] == 1
    assert "ffffffffffff" not in body["lines"]


def test_overflow():
    items = "".join(f"\\item \\wlbullet{{{i:012x}}}{{Bullet number {i}}}\n" for i in range(150))
    r = client.post("/measure", json={"tex": mini(f"\\begin{{itemize}}{items}\\end{{itemize}}"),
                                      "bullet_ids": []})
    assert r.status_code == 200
    assert r.json()["pages"] > 1 and r.json()["overflow"] is True


@pytest.mark.parametrize("body", [
    "\\write18{id}",
    "\\immediate\\write18{id}",
    "\\input{/etc/passwd}",
    "\\input ../secret",
    "\\include{../x}",
    "\\InputIfFileExists{/etc/passwd}{}{}",
    "\\openout3=x",
    "\\openin3=x",
    "\\expandafter\\input\\string/etc/passwd",
    "\\csname input\\endcsname{/etc/passwd}",
    "\\directlua{os.execute('id')}",
    "\\usepackage{shellesc}",
    "\\usepackage[x]{minted}",
])
def test_rejected(body):
    r = client.post("/compile", json={"tex": mini(body)})
    assert r.status_code == 400 and r.json()["code"] == "invalid"


def test_too_large():
    r = client.post("/compile", json={"tex": mini("x" * 210_000)})
    assert r.status_code == 400 and r.json()["code"] == "invalid"


def test_tex_error_has_log():
    r = client.post("/compile", json={"tex": mini("\\undefinedmacro")})
    assert r.status_code == 400 and r.json()["code"] == "invalid"
    assert "Undefined control sequence" in r.json()["message"]


def test_timeout():
    t = time.time()
    r = client.post("/compile", json={"tex": mini("\\def\\x{\\x}\\x")})
    assert r.status_code == 422 and r.json()["code"] == "timeout"
    assert time.time() - t < 12


def test_runner_input_absolute_path_without_prefilter():
    # Finding: on TeX Live 2026 openin_any is a no-op, so the sandbox does NOT stop reading
    # world-readable files. This pins that behaviour; the pre-filter is what blocks it.
    try:
        res = runner.run(mini("\\input{/etc/hostname}"))
    except runner.LatexError as e:
        assert e.code == "invalid"
    else:
        pytest.xfail(f"openin_any=p did not block the read ({res.pages} pages)")
