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


def test_tex_error_gives_a_fixed_message_with_a_ref():
    r = client.post("/compile", json={"tex": mini("\\begin{itemize}\\end{center}")})
    assert r.status_code == 400 and r.json()["code"] == "invalid"
    assert re.fullmatch(r"the TeX source did not compile \(ref [0-9a-f]{8}\)", r.json()["message"])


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


# --- review JR-8 fixes: each case below passed the guard or the HTTP layer before.

ENV_BYPASSES = [
    "\\begin{input}{/etc/passwd}\\end{input}",
    "\\begin {input}{/etc/passwd}",
    "\\begin{ input }{/etc/passwd}",
    "\\end{input}",
    "\\begin{openin}",
    "\\newcommand{\\e}[1]{\\begin{#1}}\\e{input}{/etc/passwd}",
    "\\newcommand{\\n}{input}\\begin\\n{/etc/passwd}",
    "\\begin",
    # A document-defined name must never re-open a blocked primitive.
    "\\newcommand{\\input}{x}\\input{/etc/passwd}",
    "\\newcommand*{\\csname}{x}\\csname input\\endcsname{/etc/passwd}",
]


@pytest.mark.parametrize("body", ENV_BYPASSES)
def test_guard_rejects_environment_and_shadow_bypasses(body):
    with pytest.raises(guard.Rejected):
        guard.check(mini(body))


def test_guard_allows_the_environments_cvs_use():
    for env in ["center", "itemize", "enumerate", "tabular*", "tabularx", "minipage"]:
        guard.check(mini("\\begin{%s}{l}x\\end{%s}" % (env, env)))


def test_oversized_body_is_refused_before_parsing(monkeypatch):
    seen = []
    monkeypatch.setattr(guard, "check", lambda tex: seen.append(len(tex)))
    big = '{"tex": "' + "a" * (2 * 1024 * 1024) + '"}'
    r = client.post("/compile", content=big, headers={"content-type": "application/json"})
    assert r.status_code == 413 and r.json()["code"] == "too_large"
    assert seen == []  # the handler never ran
    # Same without a Content-Length (chunked upload).
    r = client.post("/compile", content=iter([big.encode()[i:i + 65536] for i in range(0, len(big), 65536)]),
                    headers={"content-type": "application/json"})
    assert r.status_code == 413 and seen == []


def test_output_page_cap():
    many = ("\\newcommand{\\p}{x\\newpage}\\newcommand{\\q}{\\p\\p\\p\\p\\p\\p\\p\\p\\p\\p}"
            "\\q\\q\\q")
    r = client.post("/compile", json={"tex": mini(many)})
    assert r.status_code == 400 and r.json()["code"] == "too_large"


def test_tex_errors_do_not_echo_the_log(caplog):
    marker = "SECRETMARKER7781"
    r = client.post("/compile", json={"tex": mini("\\begin{itemize} %s \\end{center}" % marker)})
    assert r.status_code == 400 and r.json()["code"] == "invalid"
    assert marker not in r.text and "l." not in r.json()["message"]
    # Server-side the log keeps only TeX's "!" lines, never the source context.
    assert marker not in caplog.text


# Review JR-9 #4: tailor maps symbols that plain text carries back (U+223C and so on) to these
# math commands, so they must pass the guard and compile.
SYMBOLS = r"$\sim$ $\approx$ $\rightarrow$ $\leftarrow$ $\Rightarrow$ $\times$ $\leq$ $\geq$ $\pm$ $\cdot$ $\mu$ $\infty$ -- --- \ldots{} `` '' \textbullet{} caf\'e"


def test_tailor_symbol_mapping_passes_guard_and_compiles():
    tex = "\\documentclass{article}\\begin{document}Cut latency by %s 40\\%%.\\end{document}" % SYMBOLS
    guard.check(tex)
    assert runner.run(tex).pages == 1


# Live editor: the owner sees which source line broke and TeX's own "!" message, never the l.NN
# context (which echoes the source). Line numbers are the caller's, not shifted by the preamble.
def test_tex_error_names_the_source_line_and_bang_lines():
    src = ("\\documentclass{article}\n\\begin{document}\nok\n"
           "\\begin{itemize} SECRETMARKER7781 \\end{center}\n\\end{document}\n")
    r = client.post("/compile", json={"tex": src})
    assert r.status_code == 400
    body = r.json()
    assert body["line"] == 4
    assert body["errors"] == ["! LaTeX Error: Something's wrong--perhaps a missing \\item."]
    assert "SECRETMARKER7781" not in r.text


def test_guard_rejection_names_the_line_too():
    r = client.post("/compile", json={"tex": "\\documentclass{article}\n\\begin{document}\n\\undefinedmacro\n\\end{document}"})
    assert r.status_code == 400 and r.json()["line"] == 3


def test_compile_reports_its_time_and_logs_no_source(caplog):
    caplog.set_level("INFO", logger="latex")
    marker = "TIMINGMARKER5521"
    r = client.post("/compile", json={"tex": mini(marker)})
    assert r.status_code == 200
    assert int(r.headers["x-compile-ms"]) >= 0
    timing = [rec.getMessage() for rec in caplog.records if rec.getMessage().startswith("compile ")]
    assert timing and "ms=" in timing[-1] and "ok=1" in timing[-1]
    assert marker not in caplog.text


def test_failed_compile_is_timed_too(caplog):
    caplog.set_level("INFO", logger="latex")
    client.post("/compile", json={"tex": mini("\\begin{itemize}\\end{center}")})
    assert any(rec.getMessage().startswith("compile ") and "ok=0" in rec.getMessage() for rec in caplog.records)
