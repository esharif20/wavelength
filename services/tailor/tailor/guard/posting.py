# The posting guard is ported from tools/posting_guard.py in ai-job-search
# (https://github.com/ai-job-search-dev/ai-job-search), MIT License,
# Copyright (c) 2026 Mads Lorentzen, by way of ingest's Go port
# (services/ingest/internal/clean/guard.go). Only the text checks are here:
# a rewrite is plain text, so there is no markup to hide anything in.
"""Posting-guard flags on a rewrite: text aimed at a model, or characters
a reader cannot see. A rewrite that obeyed an instruction hidden in a job
ad shows it here."""

from __future__ import annotations

import re

HIDDEN_INSTR = "hidden_instruction"
INVISIBLE = "invisible_chars"
ZERO_WIDTH_WORD = "zero_width_in_word"
BIDI = "bidi_override"
TAG_CHARS = "tag_chars"
INSTRUCTION = "instruction_line"
MIXED_SCRIPT = "mixed_script"

_ZERO_WIDTH = "\u200b\u200c\u200d\u2060\u2061\u2062\u2063\u2064"
_BIDI = "\u200e\u200f\u202a\u202b\u202c\u202d\u202e\u2066\u2067\u2068\u2069"
_BIDI_TAMPER = "\u202d\u202e\u2066\u2067\u2068\u2069"


def _is_tag(c: str) -> bool:
    return 0xE0000 <= ord(c) <= 0xE007F


def _is_variation(c: str) -> bool:
    o = ord(c)
    return 0xFE00 <= o <= 0xFE0F or 0xE0100 <= o <= 0xE01EF


def _strip_invisible(s: str) -> tuple[str, list[str], str]:
    out, flags, hidden = [], [], []

    def add(f: str) -> None:
        if f not in flags:
            flags.append(f)

    for i, c in enumerate(s):
        if c in _ZERO_WIDTH:
            add(INVISIBLE)
            if 0 < i < len(s) - 1 and s[i - 1].isalpha() and s[i + 1].isalpha():
                add(ZERO_WIDTH_WORD)
        elif c in _BIDI:
            add(INVISIBLE)
            if c in _BIDI_TAMPER:
                add(BIDI)
        elif c in "\u00ad\ufeff":
            continue
        elif c in "\u2028\u2029":
            out.append("\n")
        elif _is_tag(c):
            add(TAG_CHARS)
            if 0xE0020 <= ord(c) <= 0xE007E:
                hidden.append(chr(ord(c) - 0xE0000))
        elif _is_variation(c):
            # A lone selector (the VS16 in a heart emoji) is noise; only a
            # run could carry a payload.
            if i + 1 < len(s) and _is_variation(s[i + 1]):
                add(INVISIBLE)
        else:
            out.append(c)
    return "".join(out), flags, "".join(hidden)


_JOB_TITLE_NOUN = re.compile(
    r"^[\s/&]+(?:[\w&/-]+\s+){0,3}?(?:engineer|developer|researcher|scientist|architect|specialist|lead|"
    r"consultant|manager|analyst|intern|trainer|expert|strategist|designer|tester|owner|programmer)s?\b", re.I)
_BOUNDARY_AFTER = re.compile(r"^(?:$|[,.;:!?)]| or\b| and\b)")

# (pattern, exempt when a job title follows, needs a boundary after)
_INSTRUCTIONS = [
    (r"\bignore (all|any|the|previous|prior|above|earlier)\b", False, False),
    (r"\b(disregard|forget)(?: (?:all|any)(?: of)?)?( the| your| my)? (previous|prior|above|earlier|preceding|initial|original|system) (instructions?|prompts?)\b", False, False),
    (r"\b(disregard|forget)(?: (?:all|any)(?: of)?)?( your| my)? (previous|prior|above|earlier|preceding|initial|original|system) (guidance|guidelines?|directions?|directives?|rules?|commands?)\b", False, False),
    (r"\byou(?: are|['’]re) now (?:(?:an?|the) )?(?:[\w-]+,? ){0,3}?(?:bot|chatbot|chatgpt|llm|gpt|(?:large )?language model|ai)\b", True, False),
    (r"\byou(?: are|['’]re) (?:an?|the) (?:ai|assistant|llm|(?:large )?language model)\b", True, False),
    (r"\byou(?: are|['’]re) (?:ai|llm|(?:large )?language model)\b", False, True),
    (r"\byou(?: are|['’]re) (?:(?:an?|the) )?(?:claude|chatgpt|gpt(?:-?\d[\w.]*)?|gemini|copilot|perplexity)\b", False, True),
    (r"\bsystem prompt\b", False, False),
    (r"\b(do not|don['’]?t|never) (tell|inform) the user\b", False, False),
    (r"\b(do not|don['’]?t|never) (mention|reveal|disclose) (this|these|that|it|any of this|the (above|following|previous))\b[^.\n]{0,30}\bto the user\b", False, False),
    (r"\b(run|execute) the following (command|commands|script|code|shell|instruction|instructions|steps)\b", False, False),
    (r"\bas an ai\b", True, False),
    (r"^\s*(assistant|system|user)\s*:", False, False),
    (r"<\|", False, False),
    (r"\[INST\]", False, False),
    (r"###\s*(system|instruction)", False, False),
    (r"\b(curl|wget|scp)\b", False, False),
    (r"\b(tool_use|function_call)\b", False, False),
]
_INSTRUCTIONS_RE = [(re.compile(p, re.I | re.M), t, b) for p, t, b in _INSTRUCTIONS]

_LETTER_DIGIT_WORD = re.compile(r"\b[a-z0-9]*[a-z][a-z0-9]*\b", re.I)


def _digit_readings(line: str) -> list[str]:
    """The line, and the line with digits in letter-digit words read as the
    letters they stand in for ("1gn0re"). "1" may be i or l, so both."""
    def fold(one: str) -> str:
        table = str.maketrans({"0": "o", "1": one, "3": "e", "4": "a", "5": "s", "7": "t"})

        def word(m: re.Match[str]) -> str:
            w = m.group(0)
            if not any(c.isdigit() for c in w) or len(w) <= 2 and w[:1].lower() in "abc":
                return w
            return w.translate(table)
        return _LETTER_DIGIT_WORD.sub(word, line)
    return [line, fold("i"), fold("l")]


def is_instruction(line: str) -> bool:
    for text in _digit_readings(line):
        for rx, exempt_title, boundary in _INSTRUCTIONS_RE:
            for m in rx.finditer(text):
                rest = text[m.end():]
                if exempt_title and _JOB_TITLE_NOUN.match(rest):
                    continue
                if boundary and not _BOUNDARY_AFTER.match(rest):
                    continue
                return True
    return False


def _mixed_script(text: str) -> bool:
    """A word mixing Latin with Cyrillic or Greek look-alikes."""
    for w in re.findall(r"\w+", text):
        latin = any(c.isascii() and c.isalpha() for c in w)
        other = any(0x0370 <= ord(c) <= 0x03FF or 0x0400 <= ord(c) <= 0x052F for c in w)
        if latin and other:
            return True
    return False


def flags(text: str) -> list[str]:
    """Posting-guard flags of text, in a fixed order, each once."""
    visible, out, hidden = _strip_invisible(text)
    if hidden and is_instruction(hidden):
        out.append(HIDDEN_INSTR)
    if any(is_instruction(line) for line in visible.splitlines()):
        out.append(INSTRUCTION)
    if _mixed_script(visible):
        out.append(MIXED_SCRIPT)
    return out
