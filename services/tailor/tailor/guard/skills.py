"""Tool and library names, read with the same taxonomy and the same rules
as ingest's skills.Extract (services/ingest/internal/skills), so a rewrite
and a job ad agree on what counts as naming a tool."""

from __future__ import annotations

import json
import os
from dataclasses import dataclass, field
from functools import lru_cache
from pathlib import Path

ENV = "SKILLS_FILE"
_IMAGE_PATH = Path("/radars/skills/tech.json")


@dataclass(frozen=True)
class _Skill:
    name: str
    aliases: tuple[str, ...]
    exact_case: bool
    reject: tuple[str, ...] = field(default=())


class Taxonomy:
    def __init__(self, skills: list[_Skill]):
        self._skills = skills

    @classmethod
    def parse(cls, doc: dict) -> "Taxonomy":
        return cls([_Skill(s["name"], tuple(s.get("aliases") or [s["name"]]), bool(s.get("exact_case")),
                           tuple(s.get("reject") or ())) for s in doc["skills"]])

    def extract(self, text: str) -> list[str]:
        """Canonical skill names named in text, sorted, each once."""
        lower = text.lower()
        return sorted({s.name for s in self._skills if any(_matches(s, text, lower, a) for a in s.aliases)})


def _path() -> Path:
    if os.environ.get(ENV):
        return Path(os.environ[ENV])
    # In the repo: radars/ sits at the root, above services/tailor.
    for parent in Path(__file__).resolve().parents:
        p = parent / "radars" / "skills" / "tech.json"
        if p.is_file():
            return p
    return _IMAGE_PATH


@lru_cache(maxsize=1)
def default() -> Taxonomy:
    """The taxonomy at $SKILLS_FILE, else radars/skills/tech.json in the
    repo, else /radars/skills/tech.json in the image. A missing file is an
    error: a guard that cannot see tools would pass invented ones."""
    with open(_path(), encoding="utf-8") as f:
        return Taxonomy.parse(json.load(f))


def _word_char(c: str) -> bool:
    return c.isalnum() or c == "_"


def _ascii_word(c: str) -> bool:
    return c.isascii() and c.isalnum()


def _boundary_before(s: str, i: int) -> bool:
    if i == 0:
        return True
    c = s[i - 1]
    return not (_word_char(c) or c == "." and i >= 2 and _ascii_word(s[i - 2]))


def _boundary_after(s: str, i: int) -> bool:
    if i >= len(s):
        return True
    c = s[i]
    if c == ".":
        # A full stop ends a sentence; ".js" or ".NET" continues the name.
        return i + 1 >= len(s) or not _ascii_word(s[i + 1])
    return not (_word_char(c) or c in "+#" or c == "-" and i + 1 < len(s) and _ascii_word(s[i + 1]))


def _matches(s: _Skill, text: str, lower: str, alias: str) -> bool:
    hay, needle = (text, alias) if s.exact_case else (lower, alias.lower())
    rejects = []
    for r in s.reject:
        rl, start = r.lower(), 0
        while (i := lower.find(rl, start)) >= 0:
            rejects.append((i, i + len(rl)))
            start = i + 1
    start = 0
    while (i := hay.find(needle, start)) >= 0:
        end = i + len(needle)
        start = i + 1
        if not _boundary_before(hay, i) or not _boundary_after(hay, end):
            continue
        if not any(a <= i and end <= b for a, b in rejects):
            return True
    return False
