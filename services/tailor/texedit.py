"""Edits to the owner's .tex: find each bullet's span in the original source, then swap in
rewritten text (render) or wrap bullets in \\wlbullet markers (latex /measure).

Spans are found on the original source, not the cleaned text cvparse works on, so a
substitution leaves every other byte of the CV exactly as the owner wrote it.
"""
from __future__ import annotations

import re

import cvparse

import unicodedata

_ESCAPES = {"\\": r"\textbackslash{}", "&": r"\&", "%": r"\%", "$": r"\$", "#": r"\#", "_": r"\_",
            "{": r"\{", "}": r"\}", "~": r"\textasciitilde{}", "^": r"\textasciicircum{}",
            # Symbols pdflatex's UTF-8 input cannot set. Converting a bullet to plain text turns
            # $\sim$ into U+223C and so on, so a rewrite carries them back; map them to the math
            # the owner wrote (each command is on the latex guard's allowlist).
            "\u223c": r"$\sim$", "\u2248": r"$\approx$", "\u2192": r"$\rightarrow$",
            "\u2190": r"$\leftarrow$", "\u21d2": r"$\Rightarrow$", "\u00d7": r"$\times$",
            "\u2264": r"$\leq$", "\u2265": r"$\geq$", "\u00b1": r"$\pm$", "\u00b7": r"$\cdot$",
            "\u22c5": r"$\cdot$", "\u03bc": r"$\mu$", "\u00b5": r"$\mu$", "\u221e": r"$\infty$",
            "\u2013": "--", "\u2014": "---", "\u2026": r"\ldots{}", "\u2018": "`", "\u2019": "'",
            "\u201c": "``", "\u201d": "''", "\u00a0": "~", "\u2022": r"\textbullet{}"}
_ESCAPE_RE = re.compile("[" + re.escape("".join(_ESCAPES)) + "]")


class Unrenderable(ValueError):
    """Text holds a character pdflatex cannot set; the version using it is refused."""


def _settable(c: str) -> str:
    if ord(c) < 0x80 or 0xC0 <= ord(c) <= 0xFF:  # ASCII, and Latin-1 letters (UTF-8 input sets them)
        return c
    ascii_ = unicodedata.normalize("NFKD", c).encode("ascii", "ignore").decode()
    if ascii_.strip():  # ligatures, full-width letters, superscript digits
        return ascii_
    raise Unrenderable(f"U+{ord(c):04X}")


def escape(text: str) -> str:
    """Plain text to LaTeX. Model output is plain text, so every special character is literal:
    nothing it writes can become a command. Raises Unrenderable for a glyph TeX cannot set."""
    out = _ESCAPE_RE.sub(lambda m: _ESCAPES[m.group(0)], text)
    return "".join(_settable(c) for c in out)


def locate(tex: str) -> dict[str, tuple[int, int]]:
    """bullet_id -> (start, end) of the bullet's LaTeX in the original source. Only \\resumeItem
    arguments and plain \\item texts in the body; ids match cvparse's."""
    begin = tex.find("\\begin{document}")
    base = begin + len("\\begin{document}") if begin != -1 else 0
    close, _ = cvparse.brace_pass(tex)
    spans: dict[str, tuple[int, int]] = {}
    taken: list[tuple[int, int]] = []
    last = 0
    for m in re.finditer(r"\\resumeItem(?![A-Za-z])\s*(?=\{)", tex[base:]):
        start = base + m.end()
        while tex[start] != "{":
            start += 1
        if base + m.start() < last or start not in close:
            continue
        a, b = start + 1, close[start]
        last = b + 1
        taken.append((base + m.start(), last))
        _add(spans, tex, a, b)
    for m in re.finditer(r"\\item(?![A-Za-z])", tex[base:]):
        pos = base + m.start()
        if any(a <= pos < b for a, b in taken):
            continue
        nxt = re.compile(r"\\item(?![A-Za-z])|\\(?:begin|end)\{(?:itemize|enumerate)\}").search(tex, base + m.end())
        a, b = base + m.end(), nxt.start() if nxt else len(tex)
        while b > a and tex[b - 1] in " \t\n":
            b -= 1
        while a < b and tex[a] in " \t":
            a += 1
        _add(spans, tex, a, b)
    return spans


def _add(spans, tex, a, b):
    raw = tex[a:b]
    if len(raw) > cvparse.MAX_ARG_CHARS:
        return
    text = cvparse.to_text(cvparse.strip_comments(raw))
    if len(text) >= 3:
        spans.setdefault(cvparse.bullet_id(text), (a, b))


def substitute(tex: str, spans: dict[str, tuple[int, int]], texts: dict[str, str], wrap: bool = False) -> str:
    """Replace each located bullet in `texts` with its plain text (escaped). With wrap, every
    located bullet in `texts` is wrapped in \\wlbullet{id}{...} so /measure reports its lines."""
    edits = sorted((spans[i], i) for i in texts if i in spans)
    out, prev = [], 0
    for (a, b), i in edits:
        body = escape(texts[i])
        out += [tex[prev:a], "\\wlbullet{%s}{%s}" % (i, body) if wrap else body]
        prev = b
    out.append(tex[prev:])
    return "".join(out)


def wrap_original(tex: str, spans: dict[str, tuple[int, int]], ids: list[str]) -> str:
    """Wrap the owner's own LaTeX for each bullet (bold, links kept) in \\wlbullet, so the
    measured lines are the original's real line count: the budget every rewrite must meet."""
    edits = sorted((spans[i], i) for i in ids if i in spans)
    out, prev = [], 0
    for (a, b), i in edits:
        out += [tex[prev:a], "\\wlbullet{%s}{%s}" % (i, tex[a:b])]
        prev = b
    out.append(tex[prev:])
    return "".join(out)
