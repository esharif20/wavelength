"""The one seam to Gemini. Tests pass a fake with the same json() method; no call site imports
google-genai directly.

Gemini runs on Vertex AI only (no API keys, never the AI Studio free tier, which may train on
inputs): CV text is personal data.
"""
from __future__ import annotations

import json
import math
import os
from typing import Iterator, Protocol


class LLM(Protocol):
    model: str

    def json(self, prompt: str, schema: dict, system: str = "") -> dict: ...

    def stream(self, prompt: str, system: str = "", max_output: int = 1024) -> Iterator[str]: ...


class LLMError(RuntimeError):
    pass


# Vertex prices in micro-USD per token, which is the same number as USD per 1M tokens:
# (input, output), thinking billed as output. Non-global (eu) rates from the README table,
# read 2026-12-03; update both together. A model missing here is refused (deps.Budgeted), so
# a GEMINI_MODEL change cannot run unpriced against the monthly ceiling.
DEFAULT_MODEL = "gemini-3.1-flash-lite"
PRICES: dict[str, tuple[float, float]] = {
    "gemini-3.1-flash-lite": (0.275, 1.65),
    "gemini-3.5-flash-lite": (0.33, 2.75),
    "gemini-3.5-flash": (1.65, 9.90),
}


# Grounding with Google Search on Gemini 3 bills per search query the model runs: USD 14 per 1,000 (Vertex
# pricing page, read 2026-12-03). A research call is capped at RESEARCH_MAX_QUERIES in its worst case.
SEARCH_MICRO_USD = 14_000
RESEARCH_MAX_QUERIES = 6
RESEARCH_MAX_OUTPUT = 1500


def cost_micro_usd(model: str, tokens_in: int, tokens_out: int) -> int:
    """What a call cost, rounded up. KeyError for an unpriced model."""
    p_in, p_out = PRICES[model]
    return math.ceil(tokens_in * p_in + tokens_out * p_out)


# Output (thinking included) bills at about 6x input, so this caps the cost of any one call;
# the largest prompt (8 ladders of 4 versions) needs about 2.5k.
MAX_OUTPUT_TOKENS = 4096


def _usage(u) -> dict:
    """Billed tokens from a response's usage metadata: thinking bills as output."""
    if not u:
        return {}
    return {"in": u.prompt_token_count or 0,
            "out": (u.candidates_token_count or 0) + (getattr(u, "thoughts_token_count", 0) or 0)}


class Gemini:
    # Budgeted passes a usage dict to fill, so the monthly ceiling sees the actual cost.
    reports_usage = True

    def __init__(self, project: str | None = None, location: str | None = None, model: str | None = None):
        from google import genai  # imported here so tests never need the SDK configured

        # Cheapest current model on Vertex; prices, retirement date and the cap they set are in
        # README.md. gemini-2.5-flash retired on 2026-10-20.
        self.model = model or os.environ.get("GEMINI_MODEL", DEFAULT_MODEL)
        self.thinking = os.environ.get("GEMINI_THINKING", "LOW")
        # Streamed prose waits on thinking before the first token, so it thinks least.
        self.stream_thinking = os.environ.get("GEMINI_STREAM_THINKING", "MINIMAL")
        self.max_output = int(os.environ.get("GEMINI_MAX_OUTPUT_TOKENS", str(MAX_OUTPUT_TOKENS)))
        self._client = genai.Client(
            vertexai=True,
            project=project or os.environ.get("GOOGLE_CLOUD_PROJECT"),
            location=location or os.environ.get("VERTEX_LOCATION", "eu"),
        )

    def json(self, prompt: str, schema: dict, system: str = "", usage: dict | None = None) -> dict:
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
            # Token counts only, for the monthly ceiling, the README estimate and the live test.
            self.last_usage = _usage(r.usage_metadata)
            if usage is not None:
                usage.update(self.last_usage)
            return json.loads(r.text)
        except Exception as e:  # the SDK raises many types; callers only need "it failed"
            # Never include the prompt: it holds CV text.
            raise LLMError(f"gemini call failed: {type(e).__name__}") from None

    def research(self, prompt: str, system: str = "", usage: dict | None = None) -> dict:
        """Cover v2 part 3: one call grounded with Google Search. Returns the text, the web sources (title, uri)
        and which byte spans of the text each source supports, from the response's grounding metadata."""
        from google.genai import types

        try:
            r = self._client.models.generate_content(
                model=self.model,
                contents=prompt,
                config=types.GenerateContentConfig(
                    system_instruction=system or None,
                    tools=[types.Tool(google_search=types.GoogleSearch())],
                    temperature=0,
                    max_output_tokens=RESEARCH_MAX_OUTPUT,
                    thinking_config=types.ThinkingConfig(thinking_level=self.stream_thinking),
                ),
            )
            gm = getattr(r.candidates[0], "grounding_metadata", None) if r.candidates else None
            chunks = [{"title": getattr(c.web, "title", "") or "", "uri": getattr(c.web, "uri", "") or ""}
                      for c in (getattr(gm, "grounding_chunks", None) or []) if getattr(c, "web", None)]
            supports = [{"start": s.segment.start_index or 0, "end": s.segment.end_index or 0,
                         "chunks": list(s.grounding_chunk_indices or [])}
                        for s in (getattr(gm, "grounding_supports", None) or []) if getattr(s, "segment", None)]
            queries = len(getattr(gm, "web_search_queries", None) or [])
            got = {**_usage(r.usage_metadata), "queries": queries}
            self.last_usage = got
            if usage is not None:
                usage.update(got)
            return {"text": r.text or "", "chunks": chunks, "supports": supports, "queries": queries}
        except Exception as e:
            raise LLMError(f"gemini research failed: {type(e).__name__}") from None

    def stream(self, prompt: str, system: str = "", max_output: int = 1024,
               usage: dict | None = None) -> Iterator[str]:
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
                # Each chunk carries the running totals; the last one is the bill.
                if usage is not None and getattr(chunk, "usage_metadata", None):
                    usage.update(_usage(chunk.usage_metadata))
                if chunk.text:
                    yield chunk.text
        except Exception as e:
            raise LLMError(f"gemini stream failed: {type(e).__name__}") from None
        finally:
            if it is not None and hasattr(it, "close"):
                it.close()
