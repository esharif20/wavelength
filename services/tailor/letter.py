"""Cover v2: the letter's shape around the model's body text.

The model writes only the five body paragraphs. Everything with the owner's name or contact details (the header and
the sign-off) is made here from the CV source and the job, and never goes into a prompt. The body is cleaned of the
punctuation the owner never uses (em dashes, semicolons, markdown), and each paragraph's length is checked against
its range, which the length dial scales (0.5 is the owner's own ranges).
"""
from __future__ import annotations

import datetime as dt
import re

import cvparse

# (name, low, high) words at length 0.5: the owner's structure.
PARAS = (
    ("Opening", 60, 90),
    ("Why this company", 140, 180),
    ("Why this role", 60, 80),
    ("Why I fit", 110, 150),
    ("Closing", 40, 60),
)

TOTAL = (400, 500)  # the body, at length 0.5

STOCK = ("delve", "tapestry", "passionate about leveraging", "fast-paced world", "testament to")
_NOT_JUST = re.compile(r"\bnot (?:just|only|merely) [^.,]{1,60}[,;]? (?:it'?s|it is|but)\b", re.I)


_MODE_WORDS = re.compile(
    r"\b(fully[- ]remote|remote[- ]friendly|remote|hybrid|on[- ]?site|in[- ]office|office|distributed|global|anywhere|worldwide|travel[- ]required|n/a)\b",
    re.I,
)


def _place_of(raw: str) -> str:
    """A location line with its work-mode words taken out: "Hybrid" is never printed as a place."""
    return re.sub(r"\s+", " ", re.sub(r"^[\s,;|/()\-]+|[\s,;|/()\-]+$", "", _MODE_WORDS.sub(" ", raw))).strip()


def scale(length: float) -> float:
    """0.75 at length 0, 1 at 0.5, 1.25 at 1."""
    return 0.75 + 0.5 * min(1.0, max(0.0, length))


def ranges(length: float) -> list[tuple[str, int, int]]:
    f = scale(length)
    return [(n, int(round(lo * f / 5) * 5), int(round(hi * f / 5) * 5)) for n, lo, hi in PARAS]


def structure(length: float) -> str:
    """The built-in letter instructions (used unless the owner saved their own prompt)."""
    r = ranges(length)
    lo, hi = (int(round(x * scale(length) / 10) * 10) for x in TOTAL)
    what = (
        "the role applied for and, in one line, why the applicant fits it",
        "the company: one of its projects or products in depth, with the real figures the company facts give, and "
        "how it differs from competitors the facts name. Nothing about the applicant's own projects here",
        "what the role involves and why it appeals, from the ad. No own projects here",
        "the ad's requirements matched to the applicant: every skill backed by a named tool, project or number from "
        "the CV bullets",
        "availability for a conversation and thanks",
    )
    # Models write short (live: paragraph 2 at 85 to 123 words against 140 to 180, paragraph 4 at 86 to 87 against
    # 110 to 150), so each paragraph is given a sentence count and asked for the top of its range.
    lines = [f"{i + 1}. {n} ({a} to {b} words, about {max(2, round(b / 20))} sentences; aim for {b}): {w}."
             for i, ((n, a, b), w) in enumerate(zip(r, what))]
    return (
        f"Write only the body of the letter: exactly five paragraphs, separated by one blank line, {lo} to {hi} "
        "words in all, each inside its range:\n" + "\n".join(lines) + "\n"
        "Paragraphs 2 and 4 are the longest; drafts usually fall short there, so give each its full sentence count, "
        "every sentence carrying a fact, figure or named tool rather than filler.\n"
        "British English with Oxford spelling (organize, recognize, specialize; but analyse). No em dashes, en "
        "dashes or semicolons. No headings, labels, lists or markdown. No greeting, sign-off or name. Avoid stock "
        "phrases (delve, tapestry, passionate about leveraging, fast-paced world) and the 'not just X, it's Y' "
        "construction."
    )


_DASH = re.compile(r"\s*[\u2014\u2015]\s*|\s+[\u2013-]{1,2}\s+")
_SEMI = re.compile(r";\s*(\w?)")


def clean(sentence: str) -> str:
    """One sentence without em dashes, spaced en dashes, semicolons or markdown emphasis."""
    s = sentence.replace("**", "").replace("__", "")
    s = re.sub(r"^#+\s*", "", s)
    s = _DASH.sub(", ", s)
    s = _SEMI.sub(lambda m: ". " + m.group(1).upper(), s)
    s = re.sub(r",\s*,", ",", s)
    s = re.sub(r",\s*([.!?])", r"\1", s)
    return s


def words(text: str) -> int:
    return len(re.findall(r"\S+", text))


def lengths(body: str, length: float) -> list[dict]:
    """Each body paragraph's word count against its range (only the first five are named)."""
    paras = [p for p in re.split(r"\n[ \t]*\n", body.strip()) if p.strip()]
    out = []
    for i, p in enumerate(paras):
        n = words(p)
        if i < len(PARAS):
            name, lo, hi = ranges(length)[i]
            out.append({"para": i, "name": name, "words": n, "min": lo, "max": hi, "ok": lo <= n <= hi})
        else:
            out.append({"para": i, "name": "Extra", "words": n, "min": 0, "max": 0, "ok": False})
    return out


def lint(body: str) -> list[str]:
    low = body.lower()
    found = [p for p in STOCK if p in low]
    if _NOT_JUST.search(body):
        found.append("not just X, it's Y")
    return found


_EMAIL = re.compile(r"[\w.+-]+@[\w-]+(?:\.[\w-]+)+")
_PHONE = re.compile(r"(?<![\w/])\+?\d[\d ()-]{8,16}\d(?![\w/])")
_LINK = re.compile(r"\b(?:https?://)?(?:www\.)?((?:github\.com|gitlab\.com|linkedin\.com/in|[\w-]+\.(?:dev|io|me|com|co\.uk|org))(?:/[\w./-]*)?)", re.I)


def contact(cv_tex: str) -> dict:
    """Name, email, phone and links from the CV's header (the text before its first section)."""
    tex = cvparse.strip_comments(cv_tex or "")
    body = tex.split("\\begin{document}", 1)[-1]
    head = re.split(r"\\section\*?\{", body, maxsplit=1)[0]
    hrefs = re.findall(r"\\href\{([^}]*)\}", head)
    text = cvparse.to_text(head)
    email = next((m.group(0) for m in _EMAIL.finditer(text)), "")
    phone = next((m.group(0).strip() for m in _PHONE.finditer(text)), "")
    links: list[str] = []
    for h in hrefs:
        if h.startswith("mailto:") or h.startswith("tel:"):
            continue
        h = re.sub(r"^https?://(www\.)?", "", h).rstrip("/")
        if h and h not in links:
            links.append(h)
    if not links:
        for m in _LINK.finditer(_EMAIL.sub(" ", text)):
            if m.group(1) not in links:
                links.append(m.group(1))
    name = ""
    for line in re.split(r"[\n|,]|\$\|\$", text):
        # The name leads its segment, before any phone, email or link on the same line.
        t = _LINK.sub(" ", _PHONE.sub(" ", _EMAIL.sub(" ", line)))
        t = re.split(r"[@\d/:]", t)[0].strip()
        if t and 1 < len(t.split()) <= 4 and re.fullmatch(r"[^\W\d_][\w .'-]*", t):
            name = t
            break
    return {"name": name, "email": email, "phone": phone, "links": links[:3]}


def _one_line(v) -> str:
    """Boards send fields padded with newlines and indentation (seen live on a Workable job): one line, single spaces."""
    return " ".join(str(v or "").split())


def company_of(job: dict) -> str:
    c = job.get("company")
    return _one_line(c.get("name") if isinstance(c, dict) else c)


def place_of(job: dict) -> str:
    loc = job.get("location") if isinstance(job.get("location"), dict) else {}
    place = ", ".join(_one_line(x) for x in (loc.get("city"), loc.get("country")) if _one_line(x)) or _place_of(_one_line(loc.get("raw")))
    remote = str(job.get("remote") or "")
    if remote in ("remote", "hybrid"):
        place = f"{place} ({remote})" if place else remote.capitalize()
    return place


def frame(cv_tex: str, job: dict, today: dt.date) -> dict:
    """The parts of the letter around the body: header lines, salutation and sign-off."""
    c = contact(cv_tex)
    who = [x for x in (c["name"], " | ".join(x for x in (c["phone"], c["email"], *c["links"]) if x)) if x]
    header = [*who, "", f"{today.day} {today.strftime('%B %Y')}", "", "Hiring Manager"]
    header += [x for x in (company_of(job), place_of(job)) if x]
    header += ["", f"Subject: Application for {_one_line(job.get('title')) or 'the role'}"]
    return {"header": header, "salutation": "Dear Hiring Manager,", "sign_off": ["Kind regards,", *([c["name"]] if c["name"] else [])]}
