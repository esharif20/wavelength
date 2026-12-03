import re
import time
from pathlib import Path

import pytest

import guard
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


REJECTED = [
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
    "^^5cinput{/etc/passwd}",
    "\\expandafter\\csname input\\endcsname{/etc/passwd}",
    "\\lowercase{\\INPUT{/etc/passwd}}",
    "\\uppercase{\\input{/etc/passwd}}",
    "\\def\\x{\\input}\\x{/etc/passwd}",
    "\\let\\x\\input \\x{/etc/passwd}",
    "\\scantokens{\\input{/etc/passwd}}",
    "\\directlua{os.execute(\"id\")}",
    "\\luaescapestring{x}",
    "\\usepackage{/etc/passwd}",
    "\\usepackage{../x}",
    "\\usepackage{~/x}",
    "\\usepackage{ok,bashful}",
    "\\RequirePackage{filecontents}",
    "\\inp\\input{glyphtounicode}ut{/etc/passwd}",
    "\\input{glyphtounicode.tex}",
    "\\input{/usr/share/glyphtounicode}",
]


def test_glyphtounicode_is_the_one_input_allowed():
    guard.check(mini("\\input{glyphtounicode}\n\\pdfgentounicode=1"))


@pytest.mark.parametrize("body", REJECTED)
def test_guard_itself_rejects(body):
    # The endpoint also returns invalid when TeX errors, so this pins the
    # rejection on the guard rather than on TeX happening to choke.
    with pytest.raises(guard.Rejected):
        guard.check(mini(body))


@pytest.mark.parametrize("body", REJECTED)
def test_rejected(body):
    r = client.post("/compile", json={"tex": mini(body)})
    assert r.status_code == 400 and r.json()["code"] == "invalid"


def test_too_large():
    r = client.post("/compile", json={"tex": mini("x" * 210_000)})
    assert r.status_code == 400 and r.json()["code"] == "invalid"


def test_tex_error_has_log():
    r = client.post("/compile", json={"tex": mini("\\begin{nosuchenv}")})
    assert r.status_code == 400 and r.json()["code"] == "invalid"
    assert "nosuchenv" in r.json()["message"]


def test_timeout():
    t = time.time()
    r = client.post("/compile", json={"tex": mini("\\newcommand{\\x}{\\x}\\x")})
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


def test_env_has_no_home_and_texmf_dirs_in_job_dir():
    env = runner._env("/work/job")
    assert "HOME" not in env
    for k in ("TEXMFOUTPUT", "TEXMFVAR", "TEXMFCACHE"):
        assert env[k] == "/work/job" or env[k].startswith("/work/job/")
    assert env["shell_escape"] == "f" and env["openin_any"] == "p" and env["openout_any"] == "p"


def test_run_uses_empty_fresh_dir_with_only_our_files(monkeypatch):
    seen = {}
    real = runner.subprocess.Popen

    def spy(cmd, cwd, **kw):
        seen["before"] = sorted(p.name for p in Path(cwd).iterdir())
        seen["env"] = kw["env"]
        return real(cmd, cwd=cwd, **kw)

    monkeypatch.setattr(runner.subprocess, "Popen", spy)
    runner.run(mini("hi"))
    assert seen["before"] == ["cache", "job.tex", "var"]
    assert "HOME" not in seen["env"]


@pytest.mark.parametrize("body", [
    "\\textbf{a}\\\\ \\& \\% \\$ \\# \\_ \\{ \\} x\\-y \\'e \\`e \\\"o \\^o \\~n \\.e \\=e",
    "% \\input{/etc/passwd} in a comment\ntext",
])
def test_allowed_syntax(body):
    r = client.post("/compile", json={"tex": mini(body)})
    assert r.status_code == 200, r.text
