"""The truth guard: a deterministic check that a tailored bullet says
nothing its source bullet does not. No model is called.

    check(source_bullet, rewrite, job_text) -> Result(ok, new_tokens, reasons)

A rewrite fails when it adds a number (a unit or format change of the same
quantity is not new: "under a day" and "24 hours" agree), a tool or library
from the skills taxonomy, a name, acronym or tool-like token, a run of
echo.RUN or more words copied from the job ad, or text the posting guard
flags. Whether a reworded claim is still true ("improving reliability")
is the claim check in tailoring, not here.
"""

from __future__ import annotations

from dataclasses import dataclass, field

from . import echo, facts, numbers, posting, skills

__all__ = ["Result", "check"]


@dataclass
class Result:
    ok: bool
    # What the rewrite adds, as written in it, in order: numbers, tools,
    # then names; echo runs and flags are only in reasons.
    new_tokens: list[str] = field(default_factory=list)
    # One per finding: "new_number:<n>", "new_tool:<skill>",
    # "new_name:<token>", "echo:<run>", "posting_guard:<flag>".
    reasons: list[str] = field(default_factory=list)


def check(source_bullet: str, rewrite: str, job_text: str = "",
          taxonomy: skills.Taxonomy | None = None) -> Result:
    tx = taxonomy or skills.default()
    tokens: list[str] = []
    reasons: list[str] = []

    def add(kind: str, token: str, as_token: bool = True) -> None:
        if as_token and token.casefold() not in {t.casefold() for t in tokens}:
            tokens.append(token)
        reasons.append(f"{kind}:{token}")

    for n in numbers.novel(source_bullet, rewrite):
        add("new_number", n)
    have = set(tx.extract(source_bullet))
    tools = [s for s in tx.extract(rewrite) if s not in have]
    for t in tools:
        add("new_tool", t)
    for name in facts.added(source_bullet, rewrite, facts.common_words(job_text)):
        # A token that is a new tool ("PyTorch", "LLM") is reported once,
        # as the tool; one that only contains it ("FastAPI-based", which
        # the taxonomy does not read as FastAPI) is a name.
        if set(tx.extract(name)) & set(tools):
            continue
        add("new_name", name)
    for run in echo.copied(source_bullet, rewrite, job_text):
        add("echo", run, as_token=False)
    for f in posting.flags(rewrite):
        add("posting_guard", f, as_token=False)
    return Result(ok=not reasons, new_tokens=tokens, reasons=reasons)
