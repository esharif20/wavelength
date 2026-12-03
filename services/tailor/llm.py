"""The one seam to Gemini. Tests pass a fake with the same json() method; no call site imports
google-genai directly.

Gemini runs on Vertex AI only (no API keys, never the AI Studio free tier, which may train on
inputs): CV text is personal data.
"""
from __future__ import annotations

import json
import os
from typing import Iterator, Protocol


class LLM(Protocol):
    model: str

    def json(self, prompt: str, schema: dict, system: str = "") -> dict: ...

    def stream(self, prompt: str, system: str = "", max_output: int = 1024) -> Iterator[str]: ...


class LLMError(RuntimeError):
    pass


# Output (thinking included) bills at about 6x input, so this caps the cost of any one call;
# the largest prompt (8 ladders of 4 versions) needs about 2.5k.
MAX_OUTPUT_TOKENS = 4096


class Gemini:
    def __init__(self, project: str | None = None, location: str | None = None, model: str | None = None):
        from google import genai  # imported here so tests never need the SDK configured

        # Cheapest current model on Vertex; prices, retirement date and the cap they set are in
        # README.md. gemini-2.5-flash retired on 2026-10-20.
        self.model = model or os.environ.get("GEMINI_MODEL", "gemini-3.1-flash-lite")
        self.thinking = os.environ.get("GEMINI_THINKING", "LOW")
        # Streamed prose waits on thinking before the first token, so it thinks least.
        self.stream_thinking = os.environ.get("GEMINI_STREAM_THINKING", "MINIMAL")
        self.max_output = int(os.environ.get("GEMINI_MAX_OUTPUT_TOKENS", str(MAX_OUTPUT_TOKENS)))
        self._client = genai.Client(
            vertexai=True,
            project=project or os.environ.get("GOOGLE_CLOUD_PROJECT"),
            location=location or os.environ.get("VERTEX_LOCATION", "eu"),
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
                    max_output_tokens=self.max_output,
                    thinking_config=types.ThinkingConfig(thinking_level=self.thinking),
                ),
            )
            u = r.usage_metadata
            # Token counts only, for the cost estimate in the README and the live test.
            self.last_usage = {"in": u.prompt_token_count or 0, "out": (u.candidates_token_count or 0)
                               + (getattr(u, "thoughts_token_count", 0) or 0)} if u else {}
            return json.loads(r.text)
        except Exception as e:  # the SDK raises many types; callers only need "it failed"
            # Never include the prompt: it holds CV text.
            raise LLMError(f"gemini call failed: {type(e).__name__}") from None

    def stream(self, prompt: str, system: str = "", max_output: int = 1024) -> Iterator[str]:
        """Text pieces as Gemini writes them. Closing the generator (the client went away or a
        dial changed) closes the HTTP stream, so Vertex stops generating."""
        from google.genai import types

        it = None
        try:
            it = self._client.models.generate_content_stream(
                model=self.model,
                contents=prompt,
                config=types.GenerateContentConfig(
                    system_instruction=system or None,
                    temperature=0.7,
                    max_output_tokens=max_output,
                    thinking_config=types.ThinkingConfig(thinking_level=self.stream_thinking),
                ),
            )
            for chunk in it:
                if chunk.text:
                    yield chunk.text
        except Exception as e:
            raise LLMError(f"gemini stream failed: {type(e).__name__}") from None
        finally:
            if it is not None and hasattr(it, "close"):
                it.close()
