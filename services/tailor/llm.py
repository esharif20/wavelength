"""The one seam to Gemini. Tests pass a fake with the same json() method; no call site imports
google-genai directly.

Gemini runs on Vertex AI only (no API keys, never the AI Studio free tier, which may train on
inputs): CV text is personal data.
"""
from __future__ import annotations

import json
import os
from typing import Protocol


class LLM(Protocol):
    model: str

    def json(self, prompt: str, schema: dict, system: str = "") -> dict: ...


class LLMError(RuntimeError):
    pass


class Gemini:
    def __init__(self, project: str | None = None, location: str | None = None, model: str | None = None):
        from google import genai  # imported here so tests never need the SDK configured

        self.model = model or os.environ.get("GEMINI_MODEL", "gemini-2.5-flash")
        self._client = genai.Client(
            vertexai=True,
            project=project or os.environ.get("GOOGLE_CLOUD_PROJECT"),
            location=location or os.environ.get("VERTEX_LOCATION", "europe-west1"),
        )

    def json(self, prompt: str, schema: dict, system: str = "") -> dict:
        from google.genai import types

        try:
            r = self._client.models.generate_content(
                model=self.model,
                contents=prompt,
                config=types.GenerateContentConfig(
                    system_instruction=system or None,
                    response_mime_type="application/json",
                    response_schema=schema,
                    temperature=0,
                ),
            )
            return json.loads(r.text)
        except Exception as e:  # the SDK raises many types; callers only need "it failed"
            # Never include the prompt: it holds CV text.
            raise LLMError(f"gemini call failed: {type(e).__name__}") from None
