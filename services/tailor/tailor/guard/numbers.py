# Ported from Resume-Matcher, apps/backend/app/services/resume_preservation.py
# (_NUMBER_RE, _is_date_like_number, _novel_numbers) at commit 959e458,
# https://github.com/srbhr/Resume-Matcher, Copyright the Resume-Matcher
# authors, Apache License 2.0 (LICENSE-Apache-2.0 in this directory).
#
# Changes from the original: durations are one kind measured in seconds,
# so "under a day" and "24 hours" are the same claim; "a"/"an" and number
# words before a unit, and small number words before a noun, count as
# numbers; ordinals ("2nd") are claims; the result is the list of new
# claims as written, not a bool.
"""Numeric claims a rewrite adds that its source bullet does not make."""

from __future__ import annotations

import re
from collections import Counter
from decimal import Decimal, InvalidOperation

_DURATION_SECONDS = {
    "ms": Decimal("0.001"), "millisecond": Decimal("0.001"), "milliseconds": Decimal("0.001"),
    "s": 1, "sec": 1, "secs": 1, "second": 1, "seconds": 1,
    "min": 60, "mins": 60, "minute": 60, "minutes": 60,
    "h": 3600, "hr": 3600, "hrs": 3600, "hour": 3600, "hours": 3600,
    "day": 86400, "days": 86400,
    "week": 604800, "weeks": 604800,
    "month": 2592000, "months": 2592000,
    "year": 31536000, "years": 31536000,
}
_DURATION_UNITS = "|".join(sorted(_DURATION_SECONDS, key=len, reverse=True))

_NUMBER_RE = re.compile(
    r"(?<![\w.])(?P<currency>[$€£])?(?P<number>\d[\d,]*(?:\.\d+)?)"
    r"(?:(?P<ordinal>st|nd|rd|th)\b"
    rf"|\s*-?\s*(?P<duration>{_DURATION_UNITS})\b"
    r"|\s*(?P<unit>thousand|million|billion|percent|times|gb|mb|tb|[kmb%x]))?"
    r"(?![A-Za-z])",
    re.IGNORECASE,
)

_WORDS = {
    "two": 2, "three": 3, "four": 4, "five": 5, "six": 6, "seven": 7, "eight": 8,
    "nine": 9, "ten": 10, "eleven": 11, "twelve": 12, "twenty": 20, "fifty": 50, "hundred": 100,
}
# "a day", "one hour", "two weeks": the article or word is the number.
_WORD_DURATION_RE = re.compile(
    rf"\b(?P<word>an?|one|{'|'.join(_WORDS)})\s+(?P<duration>{_DURATION_UNITS})\b", re.IGNORECASE)
# "team of four": a small number word is a count when a word follows. "one"
# is left out; as a pronoun ("one of the first") it makes no claim.
_WORD_COUNT_RE = re.compile(rf"\b(?P<word>{'|'.join(_WORDS)})\b(?=[\s-]+[a-z])", re.IGNORECASE)

_MONTH = (
    r"(?:jan(?:uary)?|feb(?:ruary)?|mar(?:ch)?|apr(?:il)?|may|jun(?:e)?|"
    r"jul(?:y)?|aug(?:ust)?|sep(?:tember)?|oct(?:ober)?|nov(?:ember)?|dec(?:ember)?)"
)


def _is_date_like_number(text: str, match: re.Match[str]) -> bool:
    """A bare four-digit number in date context is a year, not a claim."""
    prefix = text[max(0, match.start() - 24): match.start()].casefold()
    suffix = text[match.end(): min(len(text), match.end() + 16)].casefold()
    return bool(
        re.search(rf"\b{_MONTH}\s*$", prefix)
        or (
            re.search(r"\b(?:in|since|during|from|until|through|between)\s*$", prefix)
            and re.match(r"^\s*(?:$|[,.;:)])", suffix)
        )
        or re.search(r"\b\d{4}\s*[-–—/]\s*$", prefix)
        or re.match(r"^\s*[-–—/]\s*(?:\d{4}|present|current)\b", suffix)
    )


def _key(kind: str, value: Decimal) -> str:
    return f"{kind}:{format(value.normalize(), 'f')}"


def claims(text: str) -> list[tuple[str, str]]:
    """Every numeric claim in text as (normalised key, text as written)."""
    out: list[tuple[str, str]] = []
    for m in _WORD_DURATION_RE.finditer(text):
        word = m.group("word").casefold()
        n = 1 if word in ("a", "an", "one") else _WORDS[word]
        out.append((_key("dur", Decimal(n) * _DURATION_SECONDS[m.group("duration").casefold()]), m.group(0)))
    for m in _WORD_COUNT_RE.finditer(text):
        if _WORD_DURATION_RE.match(text, m.start()):
            continue
        out.append((_key("", Decimal(_WORDS[m.group("word").casefold()])), m.group(0)))
    for m in _NUMBER_RE.finditer(text):
        raw = m.group("number").replace(",", "")
        prefix = text[max(0, m.start() - 16): m.start()].casefold()
        if re.search(r"(?:python|node(?:\.js)?|java|version|v)\s*$", prefix):
            continue
        unit = (m.group("unit") or "").casefold()
        if not unit and not m.group("currency") and not m.group("duration") and not m.group("ordinal"):
            try:
                integer = int(raw)
            except ValueError:
                integer = 0
            if 1900 <= integer <= 2100 and _is_date_like_number(text, m):
                continue
        try:
            value = Decimal(raw)
        except InvalidOperation:
            continue
        if m.group("ordinal"):
            out.append((_key("ord", value), m.group(0)))
            continue
        if m.group("duration"):
            out.append((_key("dur", value * _DURATION_SECONDS[m.group("duration").casefold()]), m.group(0)))
            continue
        value *= {"k": 1_000, "thousand": 1_000, "m": 1_000_000, "million": 1_000_000,
                  "b": 1_000_000_000, "billion": 1_000_000_000}.get(unit, 1)
        kind = (
            m.group("currency")
            or ("%" if unit in {"%", "percent"} else "")
            or ("x" if unit in {"x", "times"} else "")
            or (unit if unit in {"gb", "mb", "tb"} else "")
        )
        out.append((_key(kind, value), m.group(0).strip()))
    return out


def novel(source: str, candidate: str) -> list[str]:
    """The claims in candidate that source does not make, as written in
    candidate. A claim made twice in candidate and once in source is new
    the second time."""
    have = Counter(k for k, _ in claims(source))
    used: Counter[str] = Counter()
    out = []
    for k, written in claims(candidate):
        used[k] += 1
        if used[k] > have[k]:
            out.append(written)
    return out
