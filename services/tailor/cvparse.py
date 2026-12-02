"""Mechanical CV parsing: .tex source in, bullets, skills, locations and role lines out.

TeX is never run. The source is read as text with pylatexenc, so a CV cannot execute anything
here; the latex service is the only place TeX runs, and it is isolated.
"""
from __future__ import annotations

import hashlib
import re
import unicodedata
from dataclasses import dataclass, field

from pylatexenc import latex2text, latexwalker, macrospec

# Zero-width and soft-hyphen characters can hide words from a reader while a model still sees them.
_INVISIBLE = re.compile("[\u00ad\u180e\u200b-\u200f\u202a-\u202e\u2060-\u2064\ufeff]")
_SKILL_SECTION = re.compile(r"skill|technolog|tools|languages|stack", re.I)
_ENV_LIST = re.compile(r"\\(begin|end)\{(itemize|enumerate)\}")


def _walker_context():
    ctx = latexwalker.get_default_latex_context_db()
    ctx.add_context_category("cv", prepend=True, macros=[
        macrospec.MacroSpec("href", "{{"), macrospec.MacroSpec("url", "{"),
        macrospec.MacroSpec("texttt", "{"), macrospec.MacroSpec("textcolor", "{{"),
        macrospec.MacroSpec("phantom", "{"), macrospec.MacroSpec("hphantom", "{"),
        macrospec.MacroSpec("vphantom", "{"), macrospec.MacroSpec("vspace", "{"),
        macrospec.MacroSpec("hspace", "{"),
    ])
    return ctx


def _text_context():
    ctx = latex2text.get_default_latex_context_db()
    ctx.add_context_category("cv", prepend=True, macros=[
        latex2text.MacroTextSpec("href", "%(2)s"), latex2text.MacroTextSpec("url", "%(1)s"),
        latex2text.MacroTextSpec("texttt", "%(1)s"), latex2text.MacroTextSpec("textcolor", "%(2)s"),
        latex2text.MacroTextSpec("phantom", ""), latex2text.MacroTextSpec("hphantom", ""),
        latex2text.MacroTextSpec("vphantom", ""), latex2text.MacroTextSpec("vspace", ""),
        latex2text.MacroTextSpec("hspace", ""), latex2text.MacroTextSpec("LaTeX", "LaTeX"),
        latex2text.MacroTextSpec("TeX", "TeX"), latex2text.MacroTextSpec("small", ""),
        latex2text.MacroTextSpec("item", ""),
    ])
    return ctx


_WCTX = _walker_context()
_L2T = latex2text.LatexNodes2Text(latex_context=_text_context())


def to_text(tex: str) -> str:
    """LaTeX fragment to plain text, whitespace collapsed (NFKC also turns ~'s no-break space into a space)."""
    w = latexwalker.LatexWalker(tex, latex_context=_WCTX, tolerant_parsing=True)
    out = _L2T.nodelist_to_text(w.get_latex_nodes()[0])
    out = _INVISIBLE.sub("", unicodedata.normalize("NFKC", out))
    return " ".join(out.split())


def normalise(text: str) -> str:
    return " ".join(unicodedata.normalize("NFKC", text).split()).lower()


def bullet_id(text: str) -> str:
    """First 12 hex of sha1(normalised text): stable across re-uploads and whitespace edits."""
    return hashlib.sha1(normalise(text).encode()).hexdigest()[:12]


def strip_comments(tex: str) -> str:
    out, i, n = [], 0, len(tex)
    while i < n:
        ch = tex[i]
        if ch == "\\" and i + 1 < n:
            out.append(tex[i:i + 2])  # \% is a literal percent, not a comment
            i += 2
        elif ch == "%":
            while i < n and tex[i] != "\n":
                i += 1
        else:
            out.append(ch)
            i += 1
    return "".join(out)


def group_end(tex: str, start: int) -> int:
    """Index just past the brace group opening at tex[start] == '{' (escaped braces skipped);
    len(tex) if it never closes."""
    depth, i = 0, start
    while i < len(tex):
        ch = tex[i]
        if ch == "\\":
            i += 2
            continue
        if ch == "{":
            depth += 1
        elif ch == "}":
            depth -= 1
            if depth == 0:
                return i + 1
        i += 1
    return len(tex)


def macro_args(tex: str, pos: int, count: int) -> tuple[list[str], int]:
    """Read up to `count` brace arguments starting at pos (whitespace allowed between them)."""
    args = []
    i = pos
    while len(args) < count:
        j = i
        while j < len(tex) and tex[j] in " \t\n":
            j += 1
        if j >= len(tex) or tex[j] != "{":
            break
        end = group_end(tex, j)
        args.append(tex[j + 1:end - 1])
        i = end
    return args, i


# Text a reader cannot see but a model would: white text and phantoms.
_HIDDEN_MACROS = re.compile(r"\\(?:textcolor\s*\{\s*white\s*\}|phantom|hphantom|vphantom)\s*(?=\{)")
_HIDDEN_COLOR = re.compile(r"\\color\s*\{\s*white\s*\}")


def strip_hidden(tex: str) -> tuple[str, int]:
    removed = 0
    while (m := _HIDDEN_MACROS.search(tex)):
        end = group_end(tex, m.end())
        tex = tex[:m.start()] + " " + tex[end:]
        removed += 1
    # {\color{white} ...}: drop the rest of the enclosing group.
    while (m := _HIDDEN_COLOR.search(tex)):
        depth, i = 0, m.end()
        while i < len(tex):
            if tex[i] == "\\":
                i += 2
                continue
            if tex[i] == "{":
                depth += 1
            elif tex[i] == "}":
                if depth == 0:
                    break
                depth -= 1
            i += 1
        tex = tex[:m.start()] + " " + tex[i:]
        removed += 1
    return tex, removed


@dataclass
class Bullet:
    id: str
    section: str
    text: str


@dataclass
class Parsed:
    bullets: list[Bullet] = field(default_factory=list)
    skills: list[str] = field(default_factory=list)
    locations: list[str] = field(default_factory=list)
    roles: list[str] = field(default_factory=list)  # title and dates lines, for seniority
    sections: list[str] = field(default_factory=list)
    hidden_removed: int = 0


def _body(tex: str) -> str:
    b = tex.find("\\begin{document}")
    e = tex.find("\\end{document}")
    if b == -1:
        return tex
    return tex[b + len("\\begin{document}"):e if e != -1 else len(tex)]


def _sections(body: str) -> list[tuple[int, str]]:
    out = []
    for m in re.finditer(r"\\section\*?\s*(?=\{)", body):
        args, _ = macro_args(body, m.end(), 1)
        if args:
            out.append((m.start(), to_text(args[0])))
    return out


def _section_at(sections: list[tuple[int, str]], pos: int) -> str:
    name = ""
    for start, title in sections:
        if start > pos:
            break
        name = title
    return name


def _items(body: str) -> list[tuple[int, str]]:
    """Plain \\item texts inside itemize/enumerate, each up to the next \\item or list boundary."""
    out = []
    for m in re.finditer(r"\\item(?![A-Za-z])", body):
        start = m.end()
        nxt = re.compile(r"\\item(?![A-Za-z])|\\(?:begin|end)\{(?:itemize|enumerate)\}").search(body, start)
        out.append((m.start(), body[start:nxt.start() if nxt else len(body)]))
    return out


def _split_skills(text: str) -> list[str]:
    out = []
    for line in re.split(r"\n|\\\\", text):
        line = to_text(line)
        if ":" in line:
            line = line.split(":", 1)[1]
        for s in re.split(r"[,;|•]", line):
            s = s.strip(" .")
            if 1 <= len(s) <= 40:
                out.append(s)
    return out


def parse(tex: str) -> Parsed:
    """Bullets come only from the document body, so macro definitions in the preamble
    (\\newcommand{\\resumeSubItem}[1]{\\resumeItem{#1}}) are never mistaken for bullets."""
    tex = _INVISIBLE.sub("", strip_comments(tex))
    tex, hidden = strip_hidden(tex)
    body = _body(tex)
    sections = _sections(body)
    p = Parsed(hidden_removed=hidden, sections=[t for _, t in sections])

    found: list[tuple[int, str, str]] = []  # (position, section, latex)
    masked = body
    for m in re.finditer(r"\\resumeItem(?![A-Za-z])\s*(?=\{)", body):
        args, end = macro_args(body, m.end(), 1)
        if args:
            found.append((m.start(), _section_at(sections, m.start()), args[0]))
            masked = masked[:m.start()] + " " * (end - m.start()) + masked[end:]
    for pos, raw in _items(masked):
        found.append((pos, _section_at(sections, pos), raw))

    for m in re.finditer(r"\\resumeSubheading(?![A-Za-z])", body):
        args, _ = macro_args(body, m.end(), 4)
        if len(args) == 4:
            loc = to_text(args[1])
            if loc and loc not in p.locations:
                p.locations.append(loc)
            p.roles.append(f"{to_text(args[2])} ({to_text(args[3])})")

    seen = set()
    for pos, section, raw in sorted(found):
        if _SKILL_SECTION.search(section):
            for s in _split_skills(raw):
                if s.lower() not in {x.lower() for x in p.skills}:
                    p.skills.append(s)
            continue
        text = to_text(raw)
        if len(text) < 3:
            continue
        b = Bullet(id=bullet_id(text), section=section, text=text)
        if b.id not in seen:
            seen.add(b.id)
            p.bullets.append(b)
    return p
