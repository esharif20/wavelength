# Ported from Resume-Matcher, apps/backend/app/services/writing_quality.py
# (_WORD_RE, _starts_sentence, _fact_tokens, _word_set and the added_term
# half of fact_violations) at commit 959e458,
# https://github.com/srbhr/Resume-Matcher, Copyright the Resume-Matcher
# authors, Apache License 2.0 (LICENSE-Apache-2.0 in this directory).
#
# Changes from the original: only additions are reported (a dropped term
# is not an untruth); tokens are returned as written, in order; a token
# whose parts are all source words ("FastAPI-based" against "FastAPI") is
# judged by its parts; an acronym of consecutive source words is not new;
# a capital at a sentence start counts unless the word is a common opener;
# there are no allowed additions, because a name from
# the job ad ("for Lumen Labs") is exactly what must not appear.
"""Names, acronyms and tool-like tokens a rewrite adds to its source."""

from __future__ import annotations

import re

_WORD_RE = re.compile(r"[^\W_][\w+#./&-]*", re.UNICODE)
_NON_WORD_RUN_RE = re.compile(r"\W*")
_SENTENCE_BREAK_RE = re.compile(r"[.!?;:]\s|\n")
_PART_RE = re.compile(r"[-/]")


def _starts_sentence(prefix: str) -> bool:
    """True when the text before a word ends at a sentence start: only
    non-word characters since the start, a newline, or sentence punctuation
    and a space. The trailing non-word run is matched on the reversed text,
    which keeps this linear."""
    run = _NON_WORD_RUN_RE.match(prefix[::-1])
    tail = run.end() if run else 0
    if tail == len(prefix):
        return True
    return _SENTENCE_BREAK_RE.search(prefix[len(prefix) - tail:]) is not None


# Words a CV bullet or sentence commonly opens with that are not names.
# Past tenses, gerunds and adverbs are recognised by their ending.
_OPENERS = frozenset("""
a an the this that these those our my their its it we i they he she
over across under within using with without for in on at as by from to into onto
and or but so then also after before during while when where through via per each
led ran won wrote made cut set grew drove took kept built rebuilt brought bought
own owns lead leads run runs build builds design designs ship ships
""".split())


def _opener(token: str) -> bool:
    w = token.casefold()
    if w in _OPENERS:
        return True
    return len(w) > 4 and w.isalpha() and w.endswith(("ed", "ing", "ly"))


def _clean(token: str) -> str:
    return token.rstrip(".-/")


_NUMBER_TOKEN = re.compile(r"[$€£]?\d[\d,.]*(?:%|x|k|m|b|ms|s|h|gb|mb|tb|st|nd|rd|th)?", re.I)


def _spans(text: str) -> list[tuple[str, int, int]]:
    """Tool-like (digits, +, #, an inner . or /), acronym, or capitalised
    mid-sentence tokens with their spans, in order. Plain numbers are left
    to the number check."""
    out: list[tuple[str, int, int]] = []
    for m in _WORD_RE.finditer(text):
        token = _clean(m.group(0))
        if len(token) < 2 or _NUMBER_TOKEN.fullmatch(token):
            continue
        tool_like = bool(re.search(r"[\d+#]|\w[./]\w", token))
        acronym = token.isupper() and any(c.isalpha() for c in token)
        # A capital at a sentence start says nothing, unless the word is
        # not a common sentence opener: "Monzo payments ledger" is a name.
        capitalised = token[0].isupper() and (not _starts_sentence(text[: m.start()]) or not _opener(token))
        if tool_like or acronym or capitalised:
            out.append((token, m.start(), m.start() + len(token)))
    return out


def fact_tokens(text: str) -> list[str]:
    return [t for t, _, _ in _spans(text)]


def word_set(text: str) -> set[str]:
    words = {_clean(m.group(0)).casefold() for m in _WORD_RE.finditer(text)}
    # "order-routing" in the source also vouches for "order" and "routing".
    for w in list(words):
        words.update(p for p in _PART_RE.split(w) if p)
    return words


def added(source: str, rewrite: str) -> list[str]:
    """Fact tokens of rewrite that source does not contain, as written.
    New tokens separated only by a space are one name ("Lumen Labs")."""
    have = word_set(source)
    spans: list[tuple[int, int]] = []
    for token, start, end in _spans(rewrite):
        key = token.casefold()
        if key in have or _abbreviates(token, source):
            continue
        parts = [p for p in _PART_RE.split(key) if p]
        # Only a compound with a capitalised or tool-like new part counts:
        # in "Redis-backed" the new part is "backed", which is not a fact.
        if len(parts) > 1:
            new = [p for p in _PART_RE.split(token) if p and p.casefold() not in have]
            if not any(_fact_like(p) for p in new):
                continue
        if spans and rewrite[spans[-1][1]:start] == " ":
            spans[-1] = (spans[-1][0], end)
        else:
            spans.append((start, end))
    out: list[str] = []
    for start, end in spans:
        name = rewrite[start:end]
        if name.casefold() not in {o.casefold() for o in out}:
            out.append(name)
    return out


def _abbreviates(token: str, source: str) -> bool:
    """An acronym spelled by the initials of consecutive source words ("Q&A"
    for "question answering", "PR" for "pull request") says nothing new."""
    if not token.isupper():
        return False
    letters = [c.lower() for c in token if c.isalpha()]
    if len(letters) < 2 or len(letters) != len(token.replace("&", "").replace("/", "")):
        return False
    words = [w.lower() for w in re.findall(r"[A-Za-z]+", source)]
    n = len(letters)
    return any([w[0] for w in words[i:i + n]] == letters for i in range(len(words) - n + 1))


def _fact_like(part: str) -> bool:
    """A part of a compound read as if mid-sentence."""
    if len(part) < 2 and not part.isupper():
        return False
    return bool(re.search(r"[\d+#]", part)) or part[0].isupper()
