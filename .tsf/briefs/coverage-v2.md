# Coverage v2: more of the right jobs, politely (queued)
Research: .tsf/research/coverage.md. Its endpoint and terms claims are from memory, so VERIFY each one (curl the public endpoint and read robots.txt and the terms) before building.

1. **SmartRecruiters public postings API** as a new pollable kind: `api.smartrecruiters.com/v1/companies/{id}/postings`, filtered to the UK. Discover UK grad employers on it and add them to the seed.
2. **Seed expansion on existing kinds.** Run `discover` against a UK graduate top-100 employer list (names only, from public lists). Add the boards that answer. Report the yield (UK grad/junior tech jobs per board).
3. **Workday polite lane.** One tenant at a time:
   - 3–5 s between requests, an identifying User-Agent, and Retry-After honoured;
   - a per-tenant breaker in Firestore (1 h, 3 h, 12 h, 24 h);
   - the list POST narrowed with UK/graduate facets and searchText;
   - fetch ≤20 new ads per poll, poll daily at most;
   - read each tenant's robots.txt and terms first.

   If 429 persists, try the sitemap + job-page JSON-LD route (jsonld.go). No IP rotation or evasion, ever.
4. **Teamtailor / Recruitee / Personio feeds** only if (2) shows UK grad employers on them.

Gate:
- the new jobs/day for UK grad/junior tech roles, by source;
- zero 429 storms in the ingest logs over 2 hours;
- make test-go.

Files: services/ingest/** and seed/graduate-employers.json (seeded via filtered JSON only, as before).
