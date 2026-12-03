"""Mechanical CV parsing: .tex source in, bullets, skills, locations and role lines out.

TeX is never run. The source is read as text with pylatexenc, so a CV cannot execute anything
here; the latex service is the only place TeX runs, and it is isolated.
"""
from __future__ import annotations

import hashlib
import re
import time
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
    """LaTeX fragment to plain text, whitespace collapsed (NFKC also turns ~'s no-break space into a space).
    Nesting deep enough to exhaust pylatexenc's recursion gives "" (no real bullet nests that deep)."""
    w = latexwalker.LatexWalker(tex, latex_context=_WCTX, tolerant_parsing=True)
    try:
        out = _L2T.nodelist_to_text(w.get_latex_nodes()[0])
    except RecursionError:
        return ""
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


# Bounds for hostile input (review JR-5 #5): a 200 KB source must parse in well under a second.
DEADLINE_S = 3.0
MAX_BULLETS = 200
MAX_FOUND = 600  # candidate bullets and skill lines examined
MAX_ARG_CHARS = 4000  # longer than any real bullet; skipped, never converted


class ParseError(ValueError):
    pass


def _check(deadline: float) -> None:
    if time.monotonic() > deadline:
        raise ParseError("the CV is too complex to parse")


def brace_pass(tex: str, queries: list[int] = ()) -> tuple[dict[int, int], dict[int, int]]:
    """One linear pass. Returns close[i] for every '{' at i that closes (its matching '}'), and
    for each query position the index of the '}' closing the innermost group around it (len(tex)
    if that group never closes, -1 if it is not inside a group). Escaped braces are skipped."""
    close: dict[int, int] = {}
    stack: list[int] = []
    pending: dict[int, list[int]] = {}  # open index -> queries waiting for its close
    top_level: list[int] = []
    enclosing: dict[int, int] = {}
    qs = sorted(set(queries))
    qi, i, n = 0, 0, len(tex)
    while i < n:
        while qi < len(qs) and qs[qi] <= i:
            (pending.setdefault(stack[-1], []) if stack else top_level).append(qs[qi])
            qi += 1
        ch = tex[i]
        if ch == "\\":
            i += 2
            continue
        if ch == "{":
            stack.append(i)
        elif ch == "}" and stack:
            o = stack.pop()
            close[o] = i
            for q in pending.pop(o, ()):
                enclosing[q] = i
        i += 1
    for q in qs[qi:]:
        (pending.setdefault(stack[-1], []) if stack else top_level).append(q)
    for o in stack:
        for q in pending.pop(o, ()):
            enclosing[q] = n
    for q in top_level:
        enclosing[q] = -1
    return close, enclosing


def macro_args(tex: str, pos: int, count: int, close: dict[int, int]) -> tuple[list[str], int]:
    """Up to `count` brace arguments from pos (whitespace allowed between them). An argument whose
    group never closes ends the list: unclosed input has no argument rather than the whole rest
    of the document as one, which is what made the old scan quadratic."""
    args = []
    i = pos
    while len(args) < count:
        j = i
        while j < len(tex) and tex[j] in " \t\n":
            j += 1
        if j >= len(tex) or tex[j] != "{" or j not in close:
            break
        args.append(tex[j + 1:close[j]])
        i = close[j] + 1
    return args, i


# Text a reader cannot see but a model would: white text and phantoms.
_HIDDEN_MACROS = re.compile(r"\\(?:textcolor\s*\{\s*white\s*\}|phantom|hphantom|vphantom)\s*(?=\{)")
_HIDDEN_COLOR = re.compile(r"\\color\s*\{\s*white\s*\}")


def strip_hidden(tex: str) -> tuple[str, int]:
    """Removes white text and phantoms in one pass: each hidden span is replaced by a space."""
    colors = [m.start() for m in _HIDDEN_COLOR.finditer(tex)]
    close, enclosing = brace_pass(tex, colors)
    spans = []
    for m in _HIDDEN_MACROS.finditer(tex):
        spans.append((m.start(), close[m.end()] + 1 if m.end() in close else len(tex)))
    for p in colors:
        # {\color{white} ...}: the rest of the enclosing group (to the end if it never closes).
        e = enclosing[p]
        spans.append((p, len(tex) if e < 0 else e))
    spans.sort()
    out, last, removed = [], 0, 0
    for a, b in spans:
        if a < last:
            continue  # inside a span already removed
        out.append(tex[last:a])
        out.append(" ")
        last = max(b, a)
        removed += 1
    out.append(tex[last:])
    return "".join(out), removed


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
    titles: list[str] = field(default_factory=list)  # job titles from work sections, newest first
    sections: list[str] = field(default_factory=list)
    hidden_removed: int = 0


_MONTH = r"(jan|feb|mar|apr|may|jun|jul|aug|sep|sept|oct|nov|dec)[a-z]*\.?"
_DATES = re.compile(
    rf"\b(19|20)\d{{2}}\b|\b{_MONTH}\s*(\d|$|[-–—]|to\b)|\b(present|current|ongoing|now)\s*$|^\s*\d{{1,2}}/\d{{2,4}}",
    re.IGNORECASE,
)
_WORK_SECTION = re.compile(r"experience|employment|work|career|internship", re.IGNORECASE)


# Words a job title holds and an employer name rarely does.
_TITLE_WORD = re.compile(
    r"\b(engineer|engineering|developer|intern|internship|placement|analyst|scientist|researcher|research|"
    r"assistant|associate|consultant|manager|lead|head|director|officer|architect|designer|specialist|"
    r"technician|administrator|programmer|tester|trainee|apprentice|graduate|fellow|tutor|teacher|lecturer|"
    r"coordinator|executive|advisor|adviser|representative|volunteer|president|founder|co-founder|cto|ceo|"
    r"student|ambassador|mentor|swe|sde|sre|devops|operator|editor|writer|member|captain|chair)s?\b",
    re.I,
)


def looks_like_title(s: str) -> bool:
    return bool(_TITLE_WORD.search(s))


def looks_like_dates(s: str) -> bool:
    """'Jun 2025 -- Present', 'Sep. 2022 -- Jun. 2025', '2024', '06/2023': a date range, not a place."""
    return bool(_DATES.search(s))


def _body(tex: str) -> str:
    b = tex.find("\\begin{document}")
    e = tex.find("\\end{document}")
    if b == -1:
        return tex
    return tex[b + len("\\begin{document}"):e if e != -1 else len(tex)]


def _sections(body: str, close: dict[int, int], deadline: float) -> list[tuple[int, str]]:
    out = []
    for m in re.finditer(r"\\section\*?\s*(?=\{)", body):
        _check(deadline)
        args, _ = macro_args(body, m.end(), 1, close)
        if args and len(args[0]) <= 200:
            out.append((m.start(), to_text(args[0])))
        if len(out) >= 50:
            break
    return out


def _section_at(sections: list[tuple[int, str]], pos: int) -> str:
    name = ""
    for start, title in sections:
        if start > pos:
            break
        name = title
    return name


_ITEM = re.compile(r"\\item(?![A-Za-z])")
_ITEM_END = re.compile(r"\\item(?![A-Za-z])|\\(?:begin|end)\{(?:itemize|enumerate)\}")


def _items(body: str, deadline: float, limit: int) -> list[tuple[int, str]]:
    """Plain \\item texts inside itemize/enumerate, each up to the next \\item or list boundary.
    Each search starts where the item does and stops at the next boundary, so the scan is linear."""
    out = []
    for m in _ITEM.finditer(body):
        if len(out) >= limit:
            break
        _check(deadline)
        nxt = _ITEM_END.search(body, m.end())
        out.append((m.start(), body[m.end():nxt.start() if nxt else len(body)]))
    return out


def _split_skills(text: str) -> list[str]:
    out = []
    for line in re.split(r"\n|\\\\", text)[:50]:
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
    (\\newcommand{\\resumeSubItem}[1]{\\resumeItem{#1}}) are never mistaken for bullets.
    Raises ParseError when hostile input would take longer than DEADLINE_S."""
    deadline = time.monotonic() + DEADLINE_S
    tex = _INVISIBLE.sub("", strip_comments(tex))
    tex, hidden = strip_hidden(tex)
    _check(deadline)
    body = _body(tex)
    close, _ = brace_pass(body)
    sections = _sections(body, close, deadline)
    p = Parsed(hidden_removed=hidden, sections=[t for _, t in sections])

    found: list[tuple[int, str, str]] = []  # (position, section, latex)
    used: list[tuple[int, int]] = []  # spans of \\resumeItem calls, masked before the \\item scan
    last = 0
    for m in re.finditer(r"\\resumeItem(?![A-Za-z])\s*(?=\{)", body):
        _check(deadline)
        if m.start() < last:
            continue  # nested in an argument already taken
        args, end = macro_args(body, m.end(), 1, close)
        if not args:
            continue
        last = end
        used.append((m.start(), end))
        if len(args[0]) <= MAX_ARG_CHARS:
            found.append((m.start(), _section_at(sections, m.start()), args[0]))
        if len(found) >= MAX_FOUND:
            break
    pieces, prev = [], 0
    for a, b in used:
        pieces += [body[prev:a], " " * (b - a)]
        prev = b
    masked = "".join(pieces) + body[prev:]
    for pos, raw in _items(masked, deadline, MAX_FOUND - len(found)):
        if len(raw) <= MAX_ARG_CHARS:
            found.append((pos, _section_at(sections, pos), raw))

    last = 0
    for m in re.finditer(r"\\resumeSubheading(?![A-Za-z])", body):
        _check(deadline)
        if m.start() < last or len(p.roles) >= 50:
            continue
        args, last = macro_args(body, m.end(), 4, close)
        if len(args) == 4 and all(len(a) <= 300 for a in args):
            a = [to_text(x) for x in args]
            # Two layouts are common: {Org}{Place}{Title}{Dates} and
            # {Title}{Dates}{Org}{Place}. Whichever slot holds dates is the
            # dates; only the other one can be a place.
            if looks_like_dates(a[1]) and not looks_like_dates(a[3]):
                title, org, dates, loc = a[0], a[2], a[1], a[3]
                # {Org}{Dates}{Title}{Place} is common too: slot 0 is then
                # the employer, which once became the target role.
                if not looks_like_title(title) and looks_like_title(org):
                    title, org = org, title
                p.roles.append(f"{title} at {org} ({dates})" if org else f"{title} ({dates})")
            else:
                title, dates, loc = a[2], a[3], a[1]
                p.roles.append(f"{title} ({dates})")
            if loc and not looks_like_dates(loc) and loc not in p.locations:
                p.locations.append(loc)
            if title and _WORK_SECTION.search(_section_at(sections, m.start())) and len(title) <= 120:
                p.titles.append(title)

    seen = set()
    skills = set()
    for pos, section, raw in sorted(found):
        _check(deadline)
        if _SKILL_SECTION.search(section):
            for s in _split_skills(raw):
                if s.lower() not in skills and len(p.skills) < 80:
                    skills.add(s.lower())
                    p.skills.append(s)
            continue
        text = to_text(raw)
        if len(text) < 3:
            continue
        b = Bullet(id=bullet_id(text), section=section, text=text)
        if b.id not in seen:
            seen.add(b.id)
            p.bullets.append(b)
            if len(p.bullets) >= MAX_BULLETS:
                break
    return p
