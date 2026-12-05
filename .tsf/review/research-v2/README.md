# research-v2 live check (2026-12-05, Vertex EU, research only, no CV text, no letter)
Run directly against Gemini with `research.prompt(company, role, place)`; facts in live.json. Not through the e2e account or the deployed API (not run).

| company | facts kept | unverified dropped | searches | sections (facts) |
|---|---|---|---|---|
| Monzo | 20 | 0 | 6 | work 4, industry 4, competitors 4, culture 4, community 4 |
| Wise | 8 | 15 | 7 | industry 4, competitors 4 (call A returned no grounding sources: 0 chunks, so all its lines were dropped) |
| Faculty | 14 | 8 | 8 | work 4, culture 4, community 3, news 3 (call B facts all dropped) |

Grounding metadata is sometimes empty for a whole call; those lines are never shown or given to the writer. Screenshots: not taken (CompanyBrief covered by CompanyBrief.test.tsx only).
