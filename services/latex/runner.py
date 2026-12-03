"""Runs pdflatex in a throwaway directory with no shell escape, a wall clock limit and a bare env."""
import logging
import os
import re
import resource
import secrets
import shutil
import signal
import subprocess
import tempfile
import threading
import time
from dataclasses import dataclass, field
from pathlib import Path

TIMEOUT_S = 10
# Allowed commands can still emit thousands of pages in 10 s. A CV is one or two pages.
MAX_PAGES = 10
MAX_PDF_BYTES = 5 * 1024 * 1024
# Hard cap on any one file pdflatex writes (SIGXFSZ past it), so the job dir cannot fill the disk.
MAX_FILE_BYTES = 32 * 1024 * 1024

logger = logging.getLogger("latex")
# pdflatex is CPU heavy and runs untrusted input, so cap how many run side by side.
_slots = threading.BoundedSemaphore(2)

_DOCCLASS = re.compile(r"\\documentclass\s*(?:\[[^\]]*\])?\s*\{[^}]*\}")

# \leavevmode matters: in vertical mode (right after \item) the start mark would sit a line too high.
# Positions are written by a deferred \write so they are read at shipout, after line breaking.
# \number\baselineskip is expanded now: it must be the value in force inside the bullet, not
# whatever is current when the page is shipped. Fields are joined with ":" because TeX eats the
# space after a number, which would glue the page and the y position together.
PREAMBLE = r"""
\newwrite\wlout
\immediate\openout\wlout=wlpos.txt
\newcommand{\wlmark}[2]{\edef\wlnow{\noexpand\pdfsavepos\noexpand\write\noexpand\wlout{#1 #2 \noexpand\the\noexpand\count0:\noexpand\the\noexpand\pdflastypos:\number\baselineskip}}\wlnow}
\newcommand{\wlbullet}[2]{\leavevmode\wlmark{S}{#1}#2\wlmark{E}{#1}}
"""


PREAMBLE_LINES = PREAMBLE.count("\n")


class LatexError(Exception):
    def __init__(self, code: str, message: str, status: int, line: int | None = None,
                 errors: list[str] | None = None):
        super().__init__(message)
        self.code, self.message, self.status = code, message, status
        # Where the owner's source broke and TeX's "!" lines, for the live editor's status chip.
        self.line, self.errors = line, errors or []


@dataclass
class Result:
    pdf: bytes
    pages: int
    lines: dict[str, int] = field(default_factory=dict)
    compile_ms: int = 0


def pdflatex_bin() -> str:
    return os.environ.get("PDFLATEX") or shutil.which("pdflatex") or "/Library/TeX/texbin/pdflatex"


def inject(tex: str) -> str:
    m = _DOCCLASS.search(tex)
    if not m:
        raise LatexError("invalid", "missing \\documentclass", 400)
    return tex[: m.end()] + PREAMBLE + tex[m.end():]


def _env(tmp: str) -> dict[str, str]:
    bin_dir = str(Path(pdflatex_bin()).parent)
    # No HOME on purpose: with none set, TeX has no user tree to read config or files from.
    return {
        "PATH": f"{bin_dir}:/usr/bin:/bin",
        "TMPDIR": tmp,
        "TEXMFOUTPUT": tmp,
        "TEXMFVAR": f"{tmp}/var",
        "TEXMFCACHE": f"{tmp}/cache",
        "openin_any": "p",
        "openout_any": "p",
        "shell_escape": "f",
    }


def _error_lines(text: str) -> list[str]:
    """TeX's own "!" error lines, truncated. The l.NN context lines echo the source (CV text) and,
    if a guard bypass ever opened a file, its contents, so they never leave this process."""
    return [ln[:200] for ln in text.splitlines() if ln.startswith("!")][:5]


_LINE = re.compile(r"^l\.(\d+)")


def _source_line(text: str, tex: str) -> int | None:
    """The source line of the first error, in the caller's numbering: lines after \\documentclass
    moved down by the injected preamble, so they move back up by the same amount."""
    rows = text.splitlines()
    first = next((i for i, ln in enumerate(rows) if ln.startswith("!")), None)
    if first is None:
        return None
    for ln in rows[first:first + 40]:
        m = _LINE.match(ln)
        if m:
            n = int(m.group(1))
            d = _DOCCLASS.search(tex)
            doc_line = tex[: d.end()].count("\n") + 1 if d else 0
            return n - PREAMBLE_LINES if n > doc_line + PREAMBLE_LINES else min(n, doc_line)
    return None


def _limit_files() -> None:
    resource.setrlimit(resource.RLIMIT_FSIZE, (MAX_FILE_BYTES, MAX_FILE_BYTES))


def _parse_lines(path: Path) -> dict[str, int]:
    if not path.exists():
        return {}
    starts: dict[str, tuple[int, int]] = {}
    out: dict[str, int] = {}
    for row in path.read_text(errors="replace").splitlines():
        parts = row.split()
        nums = parts[2].split(":") if len(parts) == 3 else []
        if len(nums) != 3 or not all(p.lstrip("-").isdigit() for p in nums):
            continue
        kind, bid, (page, y, bs) = parts[0], parts[1], map(int, nums)
        if kind == "S":
            starts[bid] = (page, y)
        elif kind == "E" and bid in starts and bs > 0:
            p0, y0 = starts[bid]
            # A bullet split over two pages has no meaningful height; leave it out.
            if p0 == page:
                out[bid] = round((y0 - y) / bs) + 1
    return out


def run(tex: str, want_lines: bool = False) -> Result:
    """Compiles and logs one timing line. The line carries sizes and durations only: CV text is
    private and never reaches the log."""
    t0 = time.monotonic()
    waited = [0.0]
    ok, pages = False, 0
    try:
        res = _run(tex, want_lines, t0, waited)
        ok, pages = True, res.pages
        res.compile_ms = int((time.monotonic() - t0) * 1000)
        return res
    finally:
        logger.info("compile ms=%d wait_ms=%d bytes=%d pages=%d lines=%d ok=%d",
                    int((time.monotonic() - t0) * 1000), int(waited[0] * 1000), len(tex), pages,
                    int(want_lines), int(ok))


def _run(tex: str, want_lines: bool, t0: float, waited: list[float]) -> Result:
    full = inject(tex)
    with _slots, tempfile.TemporaryDirectory(prefix="latex-") as tmp:
        waited[0] = time.monotonic() - t0
        Path(tmp, "var").mkdir()
        Path(tmp, "cache").mkdir()
        Path(tmp, "job.tex").write_text(full, encoding="utf-8")
        cmd = [pdflatex_bin(), "-no-shell-escape", "-interaction=nonstopmode", "-halt-on-error",
               "-jobname=job", "job.tex"]
        proc = subprocess.Popen(cmd, cwd=tmp, env=_env(tmp), stdin=subprocess.DEVNULL,
                                stdout=subprocess.PIPE, stderr=subprocess.STDOUT,
                                text=True, errors="replace", start_new_session=True,
                                preexec_fn=_limit_files)
        try:
            stdout, _ = proc.communicate(timeout=TIMEOUT_S)
        except subprocess.TimeoutExpired:
            # Kill the whole group so nothing TeX spawned outlives the request.
            os.killpg(proc.pid, signal.SIGKILL)
            proc.communicate()
            raise LatexError("timeout", f"compilation exceeded {TIMEOUT_S}s", 422)
        pdf_path = Path(tmp, "job.pdf")
        if proc.returncode != 0 or not pdf_path.exists():
            log = Path(tmp, "job.log")
            text = log.read_text(errors="replace") if log.exists() else stdout
            # Callers get a fixed message and a reference to the server log line.
            ref = secrets.token_hex(4)
            logger.warning("tex error ref=%s %s", ref, " | ".join(_error_lines(text)))
            raise LatexError("invalid", f"the TeX source did not compile (ref {ref})", 400,
                             line=_source_line(text, tex),
                             errors=[e for e in _error_lines(text) if "==> Fatal error" not in e][:3])
        if pdf_path.stat().st_size > MAX_PDF_BYTES:
            raise LatexError("too_large", f"output is over {MAX_PDF_BYTES // (1024 * 1024)} MB", 400)
        pdf = pdf_path.read_bytes()
        m = re.search(r"\((\d+) pages?", stdout)
        pages = int(m.group(1)) if m else len(re.findall(rb"/Type\s*/Page\b", pdf))
        if pages > MAX_PAGES:
            raise LatexError("too_large", f"output is over {MAX_PAGES} pages", 400)
        lines = _parse_lines(Path(tmp, "wlpos.txt")) if want_lines else {}
        return Result(pdf, pages, lines)
