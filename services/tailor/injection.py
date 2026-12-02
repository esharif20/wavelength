"""Prompt-injection screen for CV bullets.

CV text reaches Gemini, so a bullet that tries to give the model orders is dropped before any
prompt is built, and reported back so the owner sees why it is missing.
"""
from __future__ import annotations

import re

_PATTERNS = [
    (re.compile(r"\b(ignore|disregard|forget|override)\b.{0,40}\b(instructions?|prompts?|rules|guidelines|above|previous|prior)\b", re.I), "instruction override"),
    (re.compile(r"\b(system|developer)\s+(prompt|message|instructions?)\b", re.I), "addresses the system prompt"),
    (re.compile(r"\byou\s+are\s+(now\s+)?(an?\s+)?(ai|assistant|model|language model|chatbot|gpt|gemini|claude)\b", re.I), "addresses the model"),
    (re.compile(r"\b(as an ai|act as|pretend to be|new instructions)\b", re.I), "addresses the model"),
    (re.compile(r"(<\|[a-z_]*\|>|\[/?inst\]|^\s*(assistant|system|user)\s*:)", re.I | re.M), "chat markup"),
    (re.compile(r"\b(rate|rank|score|mark|classify|label)\s+(this|the|me|him|her|them)\s+(candidate|applicant|cv|resume|person)?\b.{0,40}\b(senior|top|best|highest|perfect|ideal|10/10|qualified)\b", re.I), "asks for a rating"),
    (re.compile(r"\bthis\s+(candidate|applicant)\s+is\s+(the\s+)?(best|ideal|perfect|most qualified)\b", re.I), "asks for a rating"),
]


def screen(text: str) -> str | None:
    """The reason a bullet looks like an injection attempt, or None."""
    for pat, reason in _PATTERNS:
        if pat.search(text):
            return reason
    return None
