# Ingest quality: what changed, measured on the 2026-12-04 pack (11,795 jobs with a location line)

Reproduce: `gcloud storage cp gs://demo1-ff0f7-wavelength/jobs/vectors/2026-12-04.pack.json.gz pack.gz` then
`cd services/ingest && WL_PACK=pack.gz go test ./internal/jobs -run PackLocations -v`.
Before = what the pack stored. After = the same raw location line, title and vector through the new code.

| Measure | Before | After |
|---|---|---|
| City that is not a place (not in the gazetteer) | 1,103 | 0 |
| No country | 1,785 | 858 |
| No city | 2,557 | 3,212 (the 650 extra are Remote/Distributed/Friendly/Office/N/state names that were "cities") |
| Undecided field | 1,430 | 1,054 (title rules, then nearest field centroid at margin 0.04) |
| Entry-level jobs that are non-tech or undecided (of 421) | 186 | 130, and the matcher now drops an undecided one for a profile with fields |
| "Associate" titles read as junior | 103 | 10 (tech fields only) |

Centroid check (leave-in, same pack): where the title rules decided a field, the nearest centroid agrees 80% of the
time overall and 98% when the margin is at least 0.04; the margin assigns 28% of the undecided jobs.
kNN (k=15, 11k labelled vectors) reached 40% of the undecided at 98%, but would ship the whole labelled set; not built.

## What was built
- `services/ingest/internal/geo`: GeoNames gazetteer (cities over 15k, regions, countries, a 5-line alias file) as embedded
  TSV, rebuilt by `build_gazetteer.py`. Towns under 300k named like an English word (Time, Orange) are left out, or
  "Full-time" reads as Time, Norway. Needs GeoNames attribution (CC BY 4.0).
- `ParseLocation`: work-mode and region words are removed first; a city is set only if the gazetteer has it; country comes
  from the line, the city, or a US state code ("Austin, TX"). Lever falls back to `allLocations`, Ashby and the Workable
  feed pass their structured city through the gazetteer. The Workable feed no longer copies a free-text city.
- Backfill: `locVersion` 2. A stored job whose ad is unchanged refreshes once when its board next lists it
  (`cardFixed`), so existing jobs re-derive as they are seen; jobs no longer listed keep the old city until the pack is rebuilt.
- Cover frame (`web/src/lib/cover.ts`, `services/tailor/letter.py`): when a job has no city or country the raw line is
  used with work-mode words removed, so "Hybrid" is never the place. (Touches a cover file; one function each.)
- `jobclass.TitleSeniorityIn`: Associate is junior only in a tech field. `Seniority` keeps its signature (field unknown).
- `jobclass.FieldFromVector` + `field_centroids.json` (`build_centroids.py`).
- matcher and router `rules.go`: with `fields` set, an undecided-field job passes only if it is not entry-level.
- families: undecided jobs are placed by centroid; a catch-all family ("Engineer", "Other roles") is folded into the
  nearest specific family by mean embedding; skill chips rank by `share * log(1 + share/base)` against all jobs in the window.

## For the Lead
1. The embedding field is not applied where the pack is read. `services/api/internal/search/pack.go` (lane search) should call
   `jobclass.FieldFromVector(j.Vector)` when `attrs.field == ""`, so search and the inbox fill see it. Ingest cannot: it
   runs before the embedder.
2. Search must stop reading role words as places ("ai engineer intern" as city Intern). The search side has no gazetteer
   yet; `geo.Cities(name)` is in `services/ingest/internal/geo` (internal to ingest). Move it to `libs/go` if search should share it.
3. ROBOTICS spoke label on a QA analyst: not a stored tag. It is the nearest-spoke label of the job's embedding
   (spoke similarity in `services/api/internal/spokes`), with a hand expansion `robotics` in `aim/parse.go:228` that widens the spoke's
   text. No field or title agreement gate sits between the similarity and the chip.

## Sources (report only, no adapter added)
Already seeded: Wise and Graphcore (Greenhouse). Not covered, probed 2026-12-04:
| Employer or ATS | Public endpoint | What it would take |
|---|---|---|
| Starling | Workable account widget `apply.workable.com/api/v1/widget/accounts/starling-bank?details=true`: 91 jobs, JSON with title, city, country, published_on, experience, description | New kind `workable_account`: parser (about 60 lines), interval, `pipeline.go:114` kind list, key scheme separate from the XML feed's raw-ref keys (see the 2026-12-03 re-key). Cleanest candidate. |
| Revolut, Darktrace | Workable widget returns 0 jobs | Their boards are elsewhere (own careers sites); a per-site scraper. |
| Wise (also on SmartRecruiters, 398) | `api.smartrecruiters.com/v1/companies/{id}/postings` public JSON | List has no description; one detail GET per job (N+1), so a rate budget. Skip while Greenhouse covers Wise. |
| Arm, big UK graduate employers | Workday `wday/cxs/{tenant}/{site}/jobs` (POST, per-tenant, 422 on a bare probe) | Per-tenant adapter with site and facet ids, unversioned; high value for UK graduate roles, high upkeep. |
| DeepMind, Checkout.com | Not on Greenhouse, Lever, Ashby, Workable or SmartRecruiters under the obvious slugs | Own career sites. |
| Teamtailor, Personio, Recruitee | Teamtailor and Personio publish XML or need a key; Recruitee `{co}.recruitee.com/api/offers/` is JSON | Each is one adapter per ATS; no seeded UK company is known on them. |

## Sources follow-up (2026-12-04)
Added: Starling Bank (new kind `workable_board`, Workable widget, 91 jobs) and Ocado Group (Greenhouse `ocadogroup`, 62 jobs,
Hatfield and London heavy). Already seeded and left as is: Wise, Monzo, Palantir, Wayve, ElevenLabs, Synthesia.
Probed on Greenhouse, Lever, Ashby and Workable with the obvious slugs and not found: Revolut, Arm, DeepMind, Bloomberg.
Unknown Workable slugs answer 200 with 0 jobs, so a hit needs a job count.
| Employer | Needs |
|---|---|
| Revolut | Own careers site (revolut.com/careers): a scraper or its JSON feed, not on a supported ATS. |
| Arm | Workday tenant: per-tenant POST adapter (`wday/cxs/arm/...`) with its site and facet ids. |
| DeepMind | Google careers (own site and API); not Greenhouse. A scraper of google.com/about/careers. |
| Bloomberg | Own careers site (bloomberg.avature.net, Avature): an Avature adapter. |
| Ocado Technology | Covered by Ocado Group's board above (Technology roles share it). |

## Workday (2026-12-04)
Adapter: kind `workday`, slug `tenant.wdN.site`; list by paged POST (20 a page), one GET per new ad (cached per path in memory, at most
150 per poll, a 429 stops the poll and leaves it not Complete so nothing closes), polled every 6 h. Workday answers HTML unless the
request has `Accept: application/json`; the client now sets it on `/wday/cxs/` URLs. Boards list every country, so the matcher's country
rule does the UK filtering. Ads that Capture (paste a job URL) cannot refetch: Workday is not in `api/internal/capture` yet.
Rows added to seed/graduate-employers.json (jobs on the board 2026-12-04): Barclays 455, Lloyds Banking Group 108, NatWest Group 122,
Kainos 116, Rolls-Royce (Intern_Graduate site) 81, Dyson 288.
Checked and left out: Sky (25 jobs, mostly Milan), Santander (968, mostly non-UK), Thales (2,000, mostly France), Nationwide (empty answer).
Not found: Arm, HSBC, BAE Systems, BT, Vodafone are not in the public Workday tenant list and their career pages link no Workday site;
Leonardo UK was rate limited when probed (`leonardocompany.wd3.leonardocareersite`, unverified).
