"""Cover v2: the letter's shape around the model's body text.

The model writes only the five body paragraphs. Everything with the owner's name or contact details (the header and
the sign-off) is made here from the CV source and the job, and never goes into a prompt. The body is cleaned of the
punctuation the owner never uses (em dashes, semicolons, markdown), and each paragraph's length is checked against
its range, which the length dial scales (0.5 is the owner's own ranges).
"""
from __future__ import annotations

import datetime as dt
import re
from difflib import SequenceMatcher

import ukenglish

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
# A letter is finite (live wl-e2e: top-ups grew one to 794 words). A continuation may run this far past the target, to
# finish its closing paragraph, and no further.
OVER = 1.15

STOCK = ("delve", "tapestry", "passionate about leveraging", "fast-paced world", "testament to")

# Cover v4 F (stop-slop, references/phrases.md and structures.md, as they apply to a cover letter): the patterns a
# generated sentence must not have. Named by what the owner would see, checked locally (no model call).
SLOP: tuple[tuple[str, re.Pattern], ...] = tuple((name, re.compile(rx, re.I)) for name, rx in (
    ("generic opener", r"\bI am (?:writing|excited|thrilled|delighted|eager) (?:to|about)\b|\bI(?: would|'d) like to (?:express|apply)\b|"
                       r"\bplease accept (?:this|my)\b|\bI am applying for\b"),
    ("express interest", r"\bexpress(?:ing)? my (?:strong |keen |genuine )?interest\b"),
    ("throat-clearing", r"\bhere'?s (?:the thing|what|why|how)\b|\bthe truth is\b|\bit turns out\b|\blet me be clear\b"),
    ("not X but Y", r"\bnot (?:just|only|merely|simply) [^.,;]{1,60}[,;]? (?:but|it'?s|it is)\b"),
    ("jargon", r"\b(?:leverag(?:e|es|ed|ing)|synerg\w*|spearhead\w*|game[- ]changer|deep dive|landscape|navigat(?:e|ing) "
               r"(?:the )?challenges?|cutting[- ]edge|seamless(?:ly)?|robust|dynamic team|fast[- ]paced|proven track record|"
               r"unwavering|delve\w*|tapestry|testament to|resonat\w*|align(?:s|ed)? (?:perfectly |closely )?with my)\b"),
    ("passion words", r"\b(?:passionate|passion for|thrilled|excited to|eager to|love to)\b"),
    ("adverb", r"\b(?:truly|deeply|really|genuinely|incredibly|extremely|highly|particularly|especially|very|just|"
               r"actually|certainly|definitely|absolutely|seamlessly)\b"),
    ("filler joiner", r"(?:^|[.!?]\s+)(?:Moreover|Furthermore|Additionally|In addition|Ultimately|Notably|Importantly),"),
    ("em dash", r"\u2014|\s--\s"),
))

# The rules a letter and every rewrite get (the system prompt): short, so every call carries them cheaply.
STYLE = (
    "Write like a person, not a template: no generic opener (never 'I am writing to', 'I am excited to apply', "
    "'express my interest'); no adverbs such as truly, deeply, really, very or just; no jargon such as leverage, "
    "synergy, robust, cutting-edge, seamless, fast-paced or passionate; no 'not X but Y' contrasts; no Moreover, "
    "Furthermore or Additionally; no em dashes; active voice with the applicant as the subject; vary sentence length. "
    + ukenglish.PROMPT_RULE
)


def slop(text: str) -> list[str]:
    """The SLOP patterns `text` has, by name (empty when clean)."""
    return [name for name, rx in SLOP if rx.search(text)]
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


def target(length: float) -> int:
    """The body's word target at this length: the top of the range structure() asks for."""
    return int(round(TOTAL[1] * scale(length) / 10) * 10)


def cap(length: float) -> int:
    """No pass writes the body past this many words."""
    return int(target(length) * OVER)


def ranges(length: float) -> list[tuple[str, int, int]]:
    f = scale(length)
    return [(n, int(round(lo * f / 5) * 5), int(round(hi * f / 5) * 5)) for n, lo, hi in PARAS]


def structure(length: float) -> str:
    """The built-in letter instructions (used unless the owner saved their own prompt)."""
    r = ranges(length)
    lo, hi = int(round(TOTAL[0] * scale(length) / 10) * 10), target(length)
    # Cover v4 C: the owner's five-part structure, kept; what changed is that no paragraph restates research on its
    # own and the letter never opens with a stock line. Each company fact used is tied to the applicant's evidence.
    what = (
        "open with the strongest match between the applicant's evidence and this job: a named result from the CV "
        "bullets that answers the ad's main requirement, and the role applied for. Never open with 'I am writing to' "
        "or any stock line",
        # Owner 10:50: asked for 140 to 180 words on "the company", the model restated the ad for 400 words. The
        # paragraph is the applicant's reason, told through their own work; the company gets one or two sentences.
        "why the applicant wants to work at this company, told through their own work: the CV results that connect to "
        "one project, product or fact from the company facts (or the ad), and what they would bring to it. Name or "
        "describe the company in one or two of its sentences at most; every other sentence is about the applicant",
        "which of the applicant's own results the role builds on, in the first person",
        "the ad's requirements matched to the applicant: every skill backed by a named tool, project or number from "
        "the CV bullets",
        "availability for a conversation and thanks",
    )
    # Models write short (live: paragraph 2 at 85 to 123 words against 140 to 180, paragraph 4 at 86 to 87 against
    # 110 to 150), so each paragraph is given a sentence count and asked for the top of its range. The paragraphs go by
    # ordinal, not by name: "2. Why this company (...)" came back as a heading line in the letter (owner, 10:50).
    nth = ("The first", "The second", "The third", "The fourth", "The fifth")
    lines = [f"{nth[i]} paragraph ({a} to {b} words, about {max(2, round(b / 20))} sentences; aim for {b}): {w}."
             for i, ((_, a, b), w) in enumerate(zip(r, what))]
    return (
        f"Write only the body of the letter: exactly five paragraphs, separated by one blank line, {lo} to {hi} "
        "words in all, each inside its range:\n" + "\n".join(lines) + "\n"
        "The second and fourth paragraphs are the longest; drafts usually fall short there, so give each its full "
        "sentence count, every sentence carrying a fact, figure or named tool from the CV bullets, never a restatement "
        "of the ad.\n"
        # Owner 03:50: UK English with -ise ("Oxford spelling" asked for -ize, and the letter said "specialized").
        "British English with -ise spelling (organise, recognise, specialise, analyse). No em dashes, en "
        "dashes or semicolons. No headings, labels, paragraph names or numbers, versions, lists or markdown. "
        "No greeting, sign-off or name. Avoid stock "
        "phrases (delve, tapestry, passionate about leveraging, fast-paced world) and the 'not just X, it's Y' "
        "construction."
    )


_DASH = re.compile(r"\s*[\u2014\u2015]\s*|\s+[\u2013-]{1,2}\s+")
_SEMI = re.compile(r";\s*(\w?)")


def clean(sentence: str) -> str:
    """One sentence without em dashes, spaced en dashes, semicolons or markdown emphasis, in UK spelling."""
    s = sentence.replace("**", "").replace("__", "")
    s = re.sub(r"^#+\s*", "", s)
    s = _DASH.sub(", ", s)
    s = _SEMI.sub(lambda m: ". " + m.group(1).upper(), s)
    s = re.sub(r",\s*,", ",", s)
    s = re.sub(r",\s*([.!?])", r"\1", s)
    return ukenglish.uk(s)  # owner 03:50: UK spelling, whatever the model wrote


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
    # The SLOP names the stock list does not already say ("not X but Y" is the not-just line above).
    return found + [n for n in slop(body) if n not in found and n != "not X but Y"]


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


# Owner 10:50 (brief cover-draft-quality): a draft showed a "Version 1" line, an outline heading ("Paragraph 2: Why this
# company"), the model's own notes about its draft, and a paragraph that restated the job ad. Every model output that
# enters the letter passes these checks, locally, before a word of it is shown.
_SECTION = r"(?:opening|introduction|intro|closing|conclusion|sign[- ]?off|body|why (?:this|the) (?:company|role|firm|team|job)|why (?:i|me)(?: fit| am a fit)?|fit|motivation)"
_NUMBERED = r"(?:version|option|spoke|draft|alternative|alt|variant|ending|paragraph|para|section|part|sentence)\s*#?\s*\d+"
# A label at the start of a line: "Version 1", "Paragraph 2: Why this company", "**Opening:**", "1. Why I fit:". A bare
# section name counts only with a colon or dash after it, or alone on its line, so "Opening a new office" is prose.
_LABEL = re.compile(
    r"^[\s>*_#]*(?:\d+[.)]\s*)?(?:(?:" + _NUMBERED + r")\s*(?:\((?:[^)]{0,40})\))?\s*[:.)\-–—]*\s*"
    r"(?:" + _SECTION + r"\b\s*(?:paragraph)?\s*(?:\([^)]{0,40}\))?\s*[:.\-–—]*\s*)?"
    r"|" + _SECTION + r"\s*(?:paragraph)?\s*(?:\([^)]{0,40}\))?\s*(?:[:\-–—]+\s*|$))[*_]*\s*", re.I)
_RULE_LINE = re.compile(r"^\s*(?:[-*_=]{3,}|#+)\s*$")
# Sentences about the draft or the task, never about the applicant.
_META = re.compile(
    r"\b(?:I(?:'ll| will| am going to| shall| need to| should)(?: now)? (?:rewrite|revise|redo|rework)\b"
    r"|I(?:'ll| will| am going to| shall| need to| should)(?: now)? (?:write|draft|fix|remove|correct|adjust|shorten|expand) "
    r"(?:the|this|a|an|my) (?:\w+ )?(?:letter|paragraph|sentence|draft|version|text|opening|closing)\b"
    r"|let me (?:rewrite|revise|redo|fix|try)\b"
    r"|(?:the|this|my|that) (?:current|previous|above|earlier|revised) (?:draft|version|rewrite|output|response|paragraph|letter)\b"
    r"|(?:this|the) (?:cover letter )?draft\b|(?:prohibited|banned|forbidden|disallowed) (?:terms?|words?|phrases?|patterns?)"
    r"|as an AI\b|language model\b|here(?: is|'s) (?:a|an|the|my|your) (?:revised |rewritten |new |updated |cover )?(?:draft|version|letter|paragraph|sentence|rewrite)"
    r"|word count\b|the (?:prompt|instructions)\b|(?:rewrite|rewriting) the (?:entire|whole|paragraph|sentence|letter)"
    r"|(?:uses?|using|repeats?|repeating) (?:the )?(?:word|term|phrase|company name)s?\b|\bversion \d"
    r"|^\s*(?:note|notes|output|answer|response|draft|revision)\s*:)", re.I)
# The role in the second person ("You evaluate business requirements"): the ad's voice, not the applicant's.
_YOU = re.compile(r"^\W*(?:you|your)\b(?! (?:for|very much)\b)|\byou(?:'ll| will| would be| are expected| shall)\b", re.I)
AD_OVERLAP = 0.5  # share of a sentence's 4-grams found in the ad at which the sentence is a copy of it
AD_MIN_GRAMS = 3  # a short sentence naming the role ("the AI Solutions Engineer role") is not a copy


def unlabel(text: str) -> str:
    """`text` without label lines or label prefixes ("Version 1", "Paragraph 2: Why this company", "---"); a line that
    was only a label is taken out with its line break, so no blank gap is left in its place."""
    out = []
    for ln in text.split("\n"):
        if _RULE_LINE.match(ln):
            continue
        stripped = ln
        for _ in range(2):  # "Version 1" then "Opening:" on the same line
            m = _LABEL.match(stripped)
            if not m or not m.group(0).strip():
                break
            stripped = stripped[m.end():]
        if stripped is not ln and not stripped.strip():
            continue
        out.append(stripped)
    return "\n".join(out)


def is_meta(sentence: str) -> bool:
    """A sentence about the draft or the task (the model's notes to itself), or one that is only a label."""
    s = sentence.strip()
    return bool(_META.search(s)) or (bool(s) and not unlabel(s).strip())


def grams(text: str, n: int = 4) -> list[tuple[str, ...]]:
    w = re.findall(r"[a-z0-9']+", text.lower())
    return [tuple(w[i:i + n]) for i in range(len(w) - n + 1)]


def ad_overlap(sentence: str, ad: set) -> float:
    """The share of `sentence`'s 4-grams that are in the ad's (`ad` is grams(ad_text) as a set); 0 under AD_MIN_GRAMS."""
    g = grams(sentence)
    hit = sum(1 for x in g if x in ad)
    return hit / len(g) if g and hit >= AD_MIN_GRAMS else 0.0


def problem(sentence: str, ad: set, seen: set | None = None) -> str | None:
    """Why `sentence` may not go in the letter, as a plain reason for a rewrite prompt, or None when it may.
    `seen` is the normalised sentences already in the letter (no sentence twice)."""
    s = sentence.strip()
    if not s:
        return "empty"
    if is_meta(s):
        return "meta"
    if seen is not None and (n := norm(s)) and any(near(n, x) for x in seen):
        return "repeat"
    if _YOU.search(s):
        return "it describes the role in the second person; say what the applicant did, in the first person"
    if ad and ad_overlap(s, ad) >= AD_OVERLAP:
        return "it restates the job ad; say what the applicant did, in the first person, from a CV bullet"
    return None


def norm(sentence: str) -> str:
    return " ".join(re.findall(r"[a-z0-9']+", sentence.lower()))


# Cover feel D: the owner's saved letter said its first sentence twice, the second with a word changed. Two sentences
# are the same when their words match this closely; under REPEAT_MIN_WORDS a sentence is too short to judge ("Thank
# you." and "Thank you all." are both fine), and one sentence inside another counts only when it is most of it.
REPEAT_RATIO = 0.9
REPEAT_MIN_WORDS = 12
REPEAT_INSIDE_MIN_WORDS = 6
REPEAT_INSIDE_SHARE = 0.6
# The same sentence with another lead-in ("In my last role I built X" and "Earlier on, I built X"): a run of words in
# common at least this long and at least this share of the shorter sentence.
REPEAT_RUN_WORDS = 10
REPEAT_RUN_SHARE = 0.7


def near(a: str, b: str) -> bool:
    """Whether two normalised sentences (norm) are the same sentence or nearly so."""
    if a == b:
        return bool(a)
    wa, wb = a.split(), b.split()
    short, long = (wa, wb) if len(wa) <= len(wb) else (wb, wa)
    if len(short) >= REPEAT_INSIDE_MIN_WORDS and len(short) >= REPEAT_INSIDE_SHARE * len(long) \
            and f" {' '.join(short)} " in f" {' '.join(long)} ":
        return True
    m = SequenceMatcher(None, wa, wb, autojunk=False)
    run = m.find_longest_match(0, len(wa), 0, len(wb)).size
    if run >= REPEAT_RUN_WORDS and run >= REPEAT_RUN_SHARE * len(short):
        return True
    if len(short) < REPEAT_MIN_WORDS:
        return False
    return m.ratio() >= REPEAT_RATIO


def ended(sentence: str) -> bool:
    """A whole sentence: it ends in . ! or ? (closing quotes or brackets allowed)."""
    return bool(re.search(r"[.!?][\"')\]”’]*\s*$", sentence))


_VERSION_HEAD = re.compile(r"^[\s>*_#]*(?:\d+[.)]\s*)?(?:version|option|alternative|alt|variant|spoke)\s*#?\s*\d+\b", re.I)


def versions(raw: str) -> list[str]:
    """A reply of several versions as its parts: split at a line of only --- or at a "Version N" (Option, Spoke)
    heading, each part without its labels. A model told to use --- sometimes numbers its versions instead, and the
    heading then reached the letter (owner 10:50, "Version 1")."""
    parts: list[list[str]] = [[]]
    for ln in raw.split("\n"):
        if _RULE_LINE.match(ln) or _VERSION_HEAD.match(ln):
            if any(x.strip() for x in parts[-1]):
                parts.append([])
            if _RULE_LINE.match(ln):
                continue
        parts[-1].append(ln)
    out = [unlabel(re.sub(r"^\s*\d+[.)]\s+", "", "\n".join(p).strip())).strip() for p in parts]
    return [p for p in out if p]
