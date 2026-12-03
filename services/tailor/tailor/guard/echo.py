"""The echo trap: a rewrite that copies the job ad's own phrasing reads as
keyword stuffing and often claims what the ad asks for rather than what
the candidate did."""

from __future__ import annotations

import re

RUN = 5
_WORD = re.compile(r"[a-z0-9][a-z0-9+#.]*[a-z0-9+#]|[a-z0-9]")


def _words(text: str) -> list[str]:
    return _WORD.findall(text.lower())


def _grams(words: list[str]) -> set[tuple[str, ...]]:
    return {tuple(words[i:i + RUN]) for i in range(len(words) - RUN + 1)}


def copied(source: str, rewrite: str, job_text: str) -> list[str]:
    """Runs of RUN or more rewrite words that appear together in the job ad
    but not in the source, joined into maximal runs. A run made only of
    source words is the source reworded, not copied."""
    src, rw = _words(source), _words(rewrite)
    job, src_grams, src_set = _grams(_words(job_text)), _grams(src), set(src)
    hit = [False] * len(rw)
    for i in range(len(rw) - RUN + 1):
        g = tuple(rw[i:i + RUN])
        if g in job and g not in src_grams and not set(g) <= src_set:
            for k in range(i, i + RUN):
                hit[k] = True
    runs, cur = [], []
    for w, h in zip(rw, hit):
        if h:
            cur.append(w)
        elif cur:
            runs.append(" ".join(cur))
            cur = []
    if cur:
        runs.append(" ".join(cur))
    return runs
