"""Cover improve I3: a mechanical check that steered text invents no fact.

A steered continuation may reword and reorder, never add a number, percentage, year, money amount or a capitalised name
(an organisation, a tool) that the CV, the ad, the company facts and the letter so far do not already contain. No model
call: the new sentence is compared with those texts. A miss trims the pass back to before that sentence.
"""
from __future__ import annotations

import re

_NUM = re.compile(r"(?<![\w.])\d[\d,]*(?:\.\d+)?[kKmMbB]?%?(?![\w])")
_WORD = re.compile(r"[A-Za-z][\w'’-]*")
# Capitalised words that are not names: the pronoun and its contractions, months, weekdays.
_PLAIN = {"i", "i'm", "i've", "i'd", "i'll", "i’m", "i’ve", "i’d", "i’ll", "january", "february", "march", "april", "may",
          "june", "july", "august", "september", "october", "november", "december", "monday", "tuesday", "wednesday",
          "thursday", "friday", "saturday", "sunday"}


def _num(t: str) -> str:
    return t.replace(",", "").replace("%", "").lower()


def _numbers(text: str) -> set[str]:
    return {_num(m.group(0)) for m in _NUM.finditer(text)}


def _words(text: str) -> set[str]:
    return {w.lower().replace("’", "'") for w in _WORD.findall(text)}


def names(sentence: str) -> list[str]:
    """Runs of capitalised words: any mid-sentence capital, and a sentence-initial one only when a capital follows it
    ("Acme Cloud", not "Building")."""
    toks = _WORD.findall(sentence)
    out, run = [], []
    for i, w in enumerate(toks):
        cap = w[:1].isupper() and w.lower().replace("’", "'") not in _PLAIN
        if cap:
            run.append((i, w))
        if (not cap or i == len(toks) - 1) and run:
            if not (run[0][0] == 0 and len(run) == 1):
                out.append(" ".join(w for _, w in run))
            run = []
    return out


def unsupported(sentence: str, corpus: str) -> str | None:
    """Why `sentence` adds a fact the corpus lacks (the first one found), or None."""
    have_nums, have_words = _numbers(corpus), _words(corpus)
    for m in _NUM.finditer(sentence):
        if _num(m.group(0)) not in have_nums:
            return f"{m.group(0)} is not in the CV, the ad or the letter"
    for n in names(sentence):
        for w in n.split():
            if w.lower().replace("’", "'") not in have_words:
                return f"{n} is not in the CV, the ad or the letter"
    return None
