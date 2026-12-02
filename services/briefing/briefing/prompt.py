"""Build the Briefing prompt from a subscription's recent deliveries."""

from __future__ import annotations

import json
from pathlib import Path

DATA = Path(__file__).parent / "data"

SYSTEM = (
    "You write the Briefing for a Wavelength reader: a short, plain summary of the items that "
    "matched their subscription. Refer to items by title. Do not invent facts beyond the titles. "
    "No preamble."
)


def build_messages(sub_text: str | None, deliveries: list[dict], max_items: int = 8) -> list[dict]:
    lines = []
    for d in deliveries[:max_items]:
        ev = d.get("event", d)
        date = str(ev.get("published_at", ""))[:10]
        lines.append(f"- {ev.get('title', '').strip()} ({ev.get('source', '')}, {date})")
    user = ""
    if sub_text:
        user += f"Subscription: {sub_text}\n\n"
    user += "Items that matched:\n" + "\n".join(lines) + "\n\nWrite the briefing in under 150 words."
    return [{"role": "system", "content": SYSTEM}, {"role": "user", "content": user}]


def load_fixture() -> tuple[str, list[dict]]:
    d = json.loads((DATA / "fixture_deliveries.json").read_text())
    return d["subscription_text"], d["deliveries"]


def render(tok, messages: list[dict]) -> str:
    """Apply the tokenizer's chat template; models without one (test models) get plain text."""
    if getattr(tok, "chat_template", None):
        return tok.apply_chat_template(messages, tokenize=False, add_generation_prompt=True)
    return "\n\n".join(m["content"] for m in messages) + "\n\n"
