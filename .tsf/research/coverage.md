# Coverage gaps and source additions (2026-12-05)

Basis: seed/graduate-employers.json, services/ingest/internal/{store/firestore.go,sources,discover,jobs/attrs.go}.
External-practice claims below are from general knowledge, not fetched this session. Verify each endpoint and its terms before building.

## Diagnosis

Seed: 42 companies. greenhouse 19, ashby 11, workday 6, jsonld 2, workable_board 1, lever 1, oracle 1, amazon 1.
- Polled: 35 of 42. The six Workday tenants and Starling (workable_board, covered by the Workable feed) are not.
- Unpolled Workday (the biggest UK grad names in the seed): Barclays, Lloyds, NatWest, Kainos, Rolls-Royce, Dyson. Kainos and Dyson are tech-heavy.
- 30 of the 35 polled boards are quant firms, AI labs and scale-ups on greenhouse/ashby. They post few UK grad roles, and many post none (HRT, Jump, DRW, Point72, Schonfeld and Voleon are mostly US).
- Probable low yield: the two jsonld sites (BT, JET) depend on a sitemap plus JobPosting markup, so a layout change returns zero silently. One bad slug on a greenhouse/ashby board returns zero.
- Seed gaps: there are no tenants for the big-4 and consultancies, the banks other than JPM and Barclays, big tech other than Amazon, or the defence primes.
- Missing ATS kinds:
  - Workday (code exists in sources/workday.go but is switched off in `pollable`)
  - SuccessFactors
  - SmartRecruiters
  - Eightfold
  - Avature
  - iCIMS
  - Phenom
  - Taleo
  - Teamtailor
  - Recruitee
  - Personio
  - BambooHR
- `discover` probes only the public ATS APIs by name-derived slug. It cannot find a company whose board is on a tenant host like Workday (`tenant.wdN.site`).
- The level problem is separate: most roles state no level, and 216 AI/ML titles gave only 2 labelled grad/junior.
  - `jobclass.TitleSeniorityIn` reads title words only.
  - `seniorityHint` is used only when the source supplies a hint (Workable).
  - There is no years-of-experience, body-text or salary inference.

## Workday: why 429, and a polite plan

Likely causes of the 429s (hypotheses, not confirmed):
- Workday's edge throttles datacentre egress, and a shared Cloud Run IP range is a likely trigger.
- The POST list is paged 20 at a time, up to 60 pages, plus 150 detail GETs per poll. At a 1 s per-host interval that is a burst.
- The code treats 429 as "stop this poll" (`ErrRateLimited`), but the retries crowded the tick.

Plan. Do not evade the block: no IP rotation, no spoofed identity, no proxies. If the 429 persists after the plan, drop Workday for that tenant and use other routes.
1. Run Workday on its own slow lane, not the main tick. One job, one tenant at a time, `Interval` 3-5 s per host, descriptive User-Agent with a contact URL.
2. Per-tenant circuit breaker, stored in Firestore: on a 429 honour `Retry-After` if present, else back off 1 h, 3 h, 12 h, 24 h (capped). Never retry in the same tick. Add no state beyond a `next_try` and a failure count per board.
3. Narrow the request instead of paging everything. The list POST accepts `searchText`, `appliedFacets` (country, job category) and `limit`/`offset`. Filter to UK locations and to grad/intern/early-career terms. That is a handful of pages, not 60.
4. Keep `workdaySeen`, and persist it to Firestore so a restart does not refetch ads. Fetch details only for new paths, 20 a poll, spread across ticks.
5. Poll daily at most. Grad boards change slowly.
6. Test the 429 from a different egress before blaming Workday's per-tenant limit. A one-off check from the owner's home connection tells us if the block is IP-class based. A different legitimate egress (a fixed Cloud NAT IP) is fine. Rotating IPs to dodge limits is not.
7. Fallback route if the API stays blocked: the tenant's public sitemap (`https://{tenant}.wdN.myworkdayjobs.com/{site}/sitemap.xml` is commonly published, check robots.txt) plus JobPosting JSON-LD on each job page. This reuses `jsonld.go`: it already reads robots.txt, walks sitemaps and respects lastmod. Job pages are often client-rendered, so test one page for embedded JSON-LD before committing.
8. Read each tenant's robots.txt and ToS first. Drop any tenant that disallows the path.

## Ranked source additions and fixes

Yield is for UK grad/junior tech roles.

1. **Level inference fix (no new source).** Yield: high. It turns the 24k archive into usable grad/junior hits, since most roles state no level. Effort: S-M. Risk: none.
   - Add years-of-experience regex over the body: "0-2 years", "no experience required", "recent graduate", "final year", "2025/2026 start", "scheme", "programme", "apprentice", "placement".
   - Add title words: Analyst I, Associate (tech), Engineer I/1, Trainee, Early Careers.
   - Add a "N+ years" ceiling: 5+ means not junior, 3+ means mid.
   - Output a `level_source` (title/body/years/salary) and a confidence, so the UI can show "inferred". Aggregators do this with title keywords, years-of-experience extraction, and salary bands (for example a UK software salary under about £40k as a weak junior signal). Use salary only as a tiebreaker.
2. **SmartRecruiters public API.** Yield: medium-high (Visa, Bosch, many UK mid-size firms). Effort: S. Risk: low, it is a documented public Posting API.
   - `GET https://api.smartrecruiters.com/v1/companies/{id}/postings?limit=100&offset=N&country=gb`, then `/postings/{id}` for the ad.
   - Fits `Board(kind, slug, company)` and the `discover` slug probe.
3. **Workday, polite lane (plan above).** Yield: high (Barclays, Lloyds, NatWest, Kainos, Rolls-Royce, Dyson, and then most UK banks and big employers). Effort: M (the code exists; the work is the scheduler, breaker and facets). Risk: medium, the endpoint is public but undocumented and rate-limited. Respect 429.
   - `POST https://{host}/wday/cxs/{tenant}/{site}/jobs` with `{"appliedFacets":{},"limit":20,"offset":0,"searchText":"graduate"}`.
   - Detail: `GET .../wday/cxs/{tenant}/{site}{externalPath}`.
4. **Seed expansion on existing kinds.** Yield: medium-high. Effort: S, data only. Risk: none.
   - Probe more greenhouse/lever/ashby/smartrecruiters slugs for UK grad employers (fintech, scale-ups, consultancies with Greenhouse boards such as Monzo-class firms).
   - Add Lever EU (`api.eu.lever.co`) and Greenhouse boards under alternate slugs.
   - Run `discover` against a list of the UK grad top 100.
5. **JSON-LD generalisation (Google for Jobs route).** Yield: medium-high, since any career site that ranks in Google for Jobs must carry JobPosting markup. Effort: M. Risk: low if robots-respecting.
   - Reuse `jsonld.go`: robots.txt, sitemap, JobPosting. Add per-site health (zero jobs for N polls raises an alert) and a seed list of own-site employers (big-4, consultancies, defence, retailers).
   - Covers SuccessFactors, Phenom, Avature, Eightfold and iCIMS sites that publish a sitemap and markup.
6. **Small ATS with public JSON.** Yield: low-medium each, cheap together. Effort: S each. Risk: low.
   - Teamtailor: public `/jobs.rss` or a career-site feed, and an API needing a token.
   - Recruitee: `https://{co}.recruitee.com/api/offers/`.
   - Personio: `https://{co}.jobs.personio.de/xml` (XML feed).
   - BambooHR: `https://{co}.bamboohr.com/careers/list` (JSON).
   - All are per-company slugs, so the value is bounded by what is seeded.
7. **Graduate boards: use only with terms.** Yield: high for grad volume (Gradcracker, Bright Network, Prospects, TARGETjobs, Milkround). Effort: M. Risk: high.
   - These have no public feeds that I know of. Their terms mostly forbid scraping, and Gradcracker's does.
   - Use them as a source of employer names (a seed list gathered by hand) and not as a job feed. If we want listings, email them for a partner or affiliate feed.
   - Adzuna has a public API (`api.adzuna.com/v1/api/jobs/gb/search/{page}?app_id&app_key&what=graduate`). It needs a key, has free-tier limits and attribution rules, and the terms must be read. This is a legitimate aggregator fallback and could fill gaps cheaply.
8. **Eightfold / iCIMS / SuccessFactors / Avature / Taleo API routes.** Yield: medium (many banks and big tech). Effort: L (a parser per vendor). Risk: medium-high.
   - Eightfold has `/api/apply/v2/jobs?domain={d}` on career pages (undocumented).
   - iCIMS and SuccessFactors vary per tenant and are mostly HTML or RSS.
   - Prefer route 5 (JSON-LD) per site, and add a dedicated adapter only for the top few employers after measuring.

## Notes on others
- Google for Jobs relies on JobPosting JSON-LD, which is our route 5. Indeed, Adzuna and JobSpy scrape or hold partner feeds. JobSpy hits Indeed/LinkedIn directly and gets blocked often; do not copy that.
- Otta / Welcome to the Jungle and Levels.fyi rely on direct employer relationships and manual curation. Our equivalent is the seed.

## Top 3 to build first
1. Level inference (item 1). It has the biggest effect on the numbers we already have and carries no source risk. Measure on the 216 AI/ML titles: grad/junior should rise from 2 to a plausible count, spot-check 30 by hand.
2. Seed expansion plus SmartRecruiters (items 4 and 2). Cheap, safe, immediate new UK roles. Measure new jobs per added board.
3. Workday polite lane (item 3), with the JSON-LD sitemap fallback ready (item 5) if 429 persists. Highest strategic value, since it unlocks the banks, but it must ship with the circuit breaker so it cannot crowd the tick again.
