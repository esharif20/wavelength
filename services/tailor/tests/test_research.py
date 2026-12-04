import datetime as dt
import json
import os

import pytest

import cover
import deps
import research
from llm import LLMError
from tests.test_cover import StreamLLM, run
from tests.test_tailoring import EID, UID, env  # noqa: F401  (fixture)

# The grounding redirects are resolved at research time; here the redirect host answers from a table, never the network.
FOLLOWED = {"https://vertexaisearch.cloud.google.com/grounding-api-redirect/abc": "https://ferrouslabs.com/blog/feature-store"}


@pytest.fixture(autouse=True)
def no_network(monkeypatch):
    asked: list[str] = []

    def follow(url, timeout=3.0):
        asked.append(url)
        if url not in FOLLOWED:
            raise OSError("gone")
        return FOLLOWED[url]
    monkeypatch.setattr(research, "_follow", follow)
    return asked


TEXT = ("- Ferrous Labs runs a feature store that serves 4 billion lookups a day.\n"
        "- Its main competitor is Tecton; Ferrous Labs is open source.\n"
        "- The office has a great vibe.\n")


def spans(line_no):
    b = TEXT.encode()
    lines = b.split(b"\n")
    start = sum(len(x) + 1 for x in lines[:line_no])
    return start, start + len(lines[line_no])


class SearchLLM(StreamLLM):
    """A writer that can also research: grounded text, its sources and which lines they support."""

    reports_usage = True

    def stream(self, prompt, system="", max_output=1024, usage=None):
        return super().stream(prompt, system, max_output)

    def json(self, prompt, schema, system="", usage=None):
        return super().json(prompt, schema, system)

    def __init__(self, pieces, fail=False, **kw):
        super().__init__(pieces, **kw)
        self.research_prompts, self.fail = [], fail

    def research(self, prompt, system="", usage=None):
        self.research_prompts.append(prompt)
        if self.fail:
            raise LLMError("gemini research failed: ServerError")
        if usage is not None:
            usage.update({"in": 100, "out": 200, "queries": 2})
        s0, e0 = spans(0)
        s1, e1 = spans(1)
        return {"text": TEXT,
                "chunks": [{"title": "ferrouslabs.com", "uri": "https://vertexaisearch.cloud.google.com/grounding-api-redirect/abc"},
                           {"title": "techcrunch.com", "uri": "https://vertexaisearch.cloud.google.com/grounding-api-redirect/def"},
                           {"title": "bad", "uri": "javascript:alert(1)"}],
                "supports": [{"start": s0, "end": e0, "chunks": [0]}, {"start": s1, "end": e1, "chunks": [1, 2]}],
                "queries": 2}


def test_research_sends_no_cv_text_and_keeps_only_sourced_facts(env):
    llm = SearchLLM(["I build payment systems in Go."])
    ev = run(env, llm)
    assert len(llm.research_prompts) == 1
    p = llm.research_prompts[0]
    assert "Acme" in p
    for bullet in env.bullets:
        assert bullet not in p
    for private in ("Alex Example", "alex@example.org", "07700 900000"):
        assert private not in p
    facts = next(d for n, d in ev if n == "facts")
    assert [f["text"] for f in facts["facts"]] == [
        "Ferrous Labs runs a feature store that serves 4 billion lookups a day.",
        "Its main competitor is Tecton. Ferrous Labs is open source."]
    # Each source is the page its grounding redirect pointed to (resolved once, here); one whose redirect is dead links
    # the publisher's home page from its domain title.
    assert facts["facts"][0]["sources"] == [{"title": "ferrouslabs.com", "url": "https://ferrouslabs.com/blog/feature-store"}]
    # A non-https source is dropped; an unsourced line is unverified, never given to the writer.
    assert facts["facts"][1]["sources"] == [{"title": "techcrunch.com", "url": "https://techcrunch.com/"}]
    assert facts["unverified"] == ["The office has a great vibe."]
    w = llm.prompts[0]
    assert "4 billion lookups" in w and "great vibe" not in w
    # The facts are what the claim check may count as support for company claims, and they are listed after the letter.
    assert "4 billion lookups" in json.dumps(cover.Note(env, UID, EID, {}, "")._data())
    assert ev[-1][1]["letter"]["facts"] == facts["facts"]
    # Events order: facts before the first chunk.
    names = [n for n, _ in ev]
    assert names.index("facts") < names.index("chunk")


def test_research_is_cached_per_company_for_seven_days(env):
    llm = SearchLLM(["I build payment systems in Go."])
    run(env, llm)
    run(env, llm)
    assert len(llm.research_prompts) == 1
    key = research.cache_key("Acme")
    env.store.docs["company_research/" + key]["created_at"] = (dt.datetime.now(dt.UTC) - dt.timedelta(days=8)).isoformat()
    run(env, llm)
    assert len(llm.research_prompts) == 2


def test_a_failed_search_writes_the_letter_without_facts(env):
    llm = SearchLLM(["I build payment systems in Go."], fail=True)
    ev = run(env, llm)
    assert next(d for n, d in ev if n == "facts") == {"facts": [], "unverified": [], "error": "unavailable"}
    assert ev[-1][0] == "done" and "Company facts" not in llm.prompts[0]


def test_a_writer_without_search_skips_research(env):
    ev = run(env, StreamLLM(["I build payment systems in Go."]))
    assert "facts" not in [n for n, _ in ev]


def test_research_reserves_the_searches_worst_case_and_settles_the_real_count(env):
    llm = SearchLLM([])
    b = deps.Budgeted(llm, env.store, 10, name="cover")
    out = b.research("Acme", "")
    assert out["queries"] == 2
    month = next(iter(env.store.months.values()))
    assert month["micro_usd"] == research_cost(b, 100, 200, 2)


def research_cost(b, tin, tout, q):
    import llm as llmmod
    return llmmod.cost_micro_usd(b.model, tin, tout) + q * llmmod.SEARCH_MICRO_USD


@pytest.mark.live
@pytest.mark.skipif(os.environ.get("WAVELENGTH_LIVE_GEMINI") != "1", reason="set WAVELENGTH_LIVE_GEMINI=1 with Vertex credentials")
def test_live_research_returns_sourced_facts():
    """One grounded call for a well-known public company (no CV involved); prints what came back."""
    import time

    from llm import Gemini

    g = Gemini()
    t0 = time.monotonic()
    got = g.research(research.prompt("Monzo", "Backend Engineer", "London"), research.SYSTEM)
    out = research.facts_of(got)
    print(f"\nresearch {time.monotonic() - t0:.1f} s, {got['queries']} searches, {len(got['chunks'])} sources, "
          f"{len(out['facts'])} facts, {len(out['unverified'])} unverified, usage {g.last_usage}")
    for f in out["facts"]:
        print(" -", f["text"], [s["title"] for s in f["sources"]])
    assert out["facts"] and all(s["url"].startswith("https://") for f in out["facts"] for s in f["sources"])


def test_resolve_keeps_only_https_targets_and_never_asks_twice(no_network):
    r = "https://vertexaisearch.cloud.google.com/grounding-api-redirect/"
    out = {"facts": [
        {"text": "a", "sources": [{"title": "x.com", "url": r + "1"}, {"title": "Some Paper", "url": r + "2"}]},
        {"text": "b", "sources": [{"title": "x.com", "url": r + "1"}, {"title": "y.org", "url": "https://y.org/p"}]}]}
    seen = []

    def follow(u):
        seen.append(u)
        return {r + "1": "http://x.com/plain", r + "2": "https://paper.example/abs"}[u]
    research.resolve(out, follow)
    assert sorted(seen) == [r + "1", r + "2"]  # one request per redirect; the y.org page is never fetched
    # http is refused (falls back to the domain title); a non-domain title keeps the resolved https page.
    assert out["facts"][0]["sources"] == [{"title": "x.com", "url": "https://x.com/"}, {"title": "Some Paper", "url": "https://paper.example/abs"}]
    assert out["facts"][1]["sources"][1] == {"title": "y.org", "url": "https://y.org/p"}


def test_research_has_its_own_daily_count_so_spent_rewrites_cannot_starve_it(env, monkeypatch):
    # Live 2026-12-04: "research …: daily cover call budget spent" once rewrites had used the cover cap.
    day = f"{dt.date.today():%Y-%m-%d}"
    env.store.calls[f"cover_{UID}_{day}"] = 16
    llm = SearchLLM(["I build payment systems in Go."])
    d = env
    d.cover_llm = deps.Budgeted(llm, env.store, 16, name="cover").for_uid(UID)
    got = research.find(d, "Acme", "Backend Engineer", "London")
    assert got and got.get("facts") and len(llm.research_prompts) == 1
    assert env.store.calls[f"cover_{UID}_{day}"] == 16 and env.store.calls[f"coverresearch_{UID}_{day}"] == 1
    # Its own ceiling holds: COVER_DAILY_RESEARCH spent, no search runs (the letter goes without facts).
    monkeypatch.setenv("COVER_DAILY_RESEARCH", "1")
    env.store.docs.pop("company_research/" + research.cache_key("Beta"), None)
    got = research.find(d, "Beta", "Backend Engineer", "London")
    assert len(llm.research_prompts) == 1 and not (got or {}).get("facts")
