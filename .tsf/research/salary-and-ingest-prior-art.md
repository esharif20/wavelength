# Salary and ingest prior art (2026-12-04)

Verified live = I called the API/repo today. "Unverified" = from memory; check before relying.

## Current state in repo
- `services/ingest/internal/reqs/pay.go`: one regex over ad lines (£/$/€, k suffix, range, period word),
  rejects funding/perk/bonus lines, unlabelled amount needs >= 10,000. Returns `jobs.Salary{Min,Max,Currency,Period}`.
  Nothing estimated. Good base; gaps below.
- `sources/ats.go` Lever reads `salaryRange{min,max,currency}` but NOT `interval` (Lever sends it) -> hourly/monthly roles
  could be stored as annual. Fix first.

## A. Pay

### A1. Text extraction prior art
| Project | Licence | Takeaway |
|---|---|---|
| JobSpy (github.com/speedyapply/JobSpy) | MIT (verified) | Relies on site structured fields plus a small regex fallback; no real grammar. Its `compensation` model (min, max, interval, currency) is a sensible schema. Not worth porting code. |
| JobFunnel (github.com/PaulMcInnis/JobFunnel) | MIT (verified) | Archived-ish scraper; salary is just a scraped string. Nothing to borrow. |
| Adzuna API clients | API terms, not code | Adzuna returns `salary_min/max` plus `salary_is_predicted` flag. Copy that flag idea (see A3). |
| Python `price-parser` (scrapinghub, BSD-3, unverified) | BSD | Good currency/amount normalisation test cases (symbols, "1.234,56", k). Use as test fixtures, not as a dependency. |
| Python `salary-parser`-style libs | mixed, small | Same regex-plus-keywords pattern as ours. No dominant Go library exists. |

Normalisation rules worth encoding (extend `pay.go`, table-test each):
- Period: hour/day/week/month/year; annualise only for display (hour x 1,950 UK ~37.5h x 52; day x 260; month x 12;
  week x 52). Store original period and the annualised value separately.
- `£30k-£40k`, `30-40k` (k carries to the low end when the high has k and low < 1000), `£30,000 to £40,000`, `£30k+` (min only).
- `up to £40k` -> Max only, flag `open_low`. `from £30k` -> Min only.
- `£30k + bonus`, `+ equity`, `OTE £60k`: keep base; set `variable=true`; OTE is not base (separate field or skip).
- `competitive`, `DOE`, `negotiable`, `market rate`: store `Disclosed=false` (no number), never invent one.
- `£X pro rata`, `FTE`: pro rata = flag, do not annualise further.
- Reject: funding rounds, perks, "£500 budget" (already done); add `per mile`, `£/sqft`, `commission only`.
- Graduate-specific: many "£28,000 - £32,000 depending on experience" and "£2,000 sign-on". Treat sign-on as variable.

### A2. Structured sources (rank highest)
- schema.org JobPosting `baseSalary` = MonetaryAmount{currency, value: QuantitativeValue{minValue,maxValue,value,unitText}}.
  `unitText` in HOUR/DAY/WEEK/MONTH/YEAR. Google job-posting docs also say do not put a single "up to" in as fake range.
  `estimatedSalary` exists in schema.org but Google does not use it; treat it as `estimated`, source = publisher.
  `validThrough` = closing signal (see B).
- Greenhouse Job Board API (verified live): `GET boards-api.greenhouse.io/v1/boards/{token}/jobs?content=true&pay_transparency=true`
  returns `pay_input_ranges` on each job (empty list when none). Entry shape (docs, unverified here since Stripe's list was empty):
  `min_cents, max_cents, currency_type, title, blurb`. Cents -> divide by 100; no period field, assume year unless blurb says otherwise.
- Ashby (verified live): `GET api.ashbyhq.com/posting-api/job-board/{board}?includeCompensation=true`. Returns
  `compensation.compensationTierSummary`, `scrapeableCompensationSalarySummary` (e.g. "EUR150K - EUR250K") and
  `compensationTiers[].components[]{compensationType: Salary|Bonus|EquityPercentage, interval ("1 YEAR","NONE"),
  currencyCode, minValue, maxValue}`. Use the `Salary` component, ignore Bonus/Equity for base. Tiers are per location.
- Lever (verified: field absent on palantir, present on others per docs): `salaryRange{min,max,currency,interval}`
  plus `salaryDescription` text. Read `interval` (per-year/per-hour/per-month ...).
- Workable: widget/jobs API has no reliable salary; v3 public posting JSON may carry `salary{salary_from,salary_to,salary_currency}`
  (unverified). Fall back to text extraction.
- Workday cxs detail (`/wday/cxs/{tenant}/{site}/job/{path}`): no stable numeric field; pay sits in `jobPostingInfo.jobDescription`
  HTML (often a "pay range" paragraph, US-heavy). Use text extractor.
- JSON-LD reader: map baseSalary as above; if value is string ("Competitive") -> Disclosed=false.

### A3. Estimating when not stated
- ONS ASHE (Annual Survey of Hours and Earnings), table 14 (by 4-digit SOC 2020) and region tables: Open Government Licence v3.
  Gives median and percentiles (10/25/75/90) by occupation and, for some tables, region. Gotchas: figures marked
  suppressed/unreliable (x, ..) when sample is small; all-ages medians over-state graduate starts, so use the 10th-25th
  percentile or the "18-21 / 22-29" age tables where published. Refresh yearly (Oct/Nov release).
- Adzuna API (developer.adzuna.com, free tier): `/api/jobs/gb/histogram` and `/history`; terms require attribution and
  forbid bulk caching/redistribution. Use only as a live cross-check, do not store. (Terms unverified, re-read before use.)
- levels.fyi: no public API; ToS prohibits scraping. Do not use. Glassdoor: no (ToS, no API). Skip both.
- Own data (best): kNN over embeddings of postings WITH stated pay (you already embed). Filter to same
  role family + seniority + region, k ~ 10-20, weighted median of annualised pay, interval = weighted 20th-80th percentile.
  Require n >= 8 and a similarity floor, else fall back to ASHE by SOC-mapped family; else show nothing.
  Prior art: Adzuna's `salary_is_predicted`, Indeed/Glassdoor "estimated" labels (grey, "Employer est." vs "Glassdoor est.").
- Presentation rule: stated = plain number; estimated = "~£28-34k est." with a hover on source (own postings n=12 / ASHE 2025),
  never mixed in sorting without a filter toggle.

### Recommended layered pay design
One record per posting, ordered by trust (first non-empty wins; keep all layers for audit):
1. `stated_structured` (ATS field / JSON-LD baseSalary): min, max, currency, period, components {base, bonus, equity}.
2. `stated_text` (`reqs.Pay`, upgraded rules above): same fields plus `evidence_span`, `parser_version`.
3. `estimated`: min/max = interval, `point`, `method` (knn|ashe), `n`, `source`, `as_of`, `confidence` (high/med/low).
4. `none`: `disclosed=false` when text says competitive/DOE.
Schema: `pay{layer, min, max, currency, period, annual_min, annual_max, variable, evidence, confidence, source, computed_at}`.
Never write layer 3 into the same columns as 1-2 without `layer`; search filters default to layers 1-2.
Estimation runs as a separate consumer/batch (re-run when embeddings or ASHE refresh), not inside ingest.

## B. Ingest architecture

### B1. Prior art
- Scrapy (BSD-3, verified): AutoThrottle (adaptive per-domain delay), HttpCacheMiddleware (conditional GET), dupefilter by request
  fingerprint, scrapy-redis frontier. Borrow concepts only; we are Go.
- Colly (Apache-2.0, verified): `LimitRule{DomainGlob, Delay, RandomDelay, Parallelism}` is a ready per-host limiter model.
  Go options: `golang.org/x/time/rate` (BSD-3) for token buckets, `sony/gobreaker` (MIT, unverified) for circuit breakers.
- Common Crawl (cc-pyspark, MIT verified): JobPosting JSON-LD extraction at scale; use as test corpus for the JSON-LD reader
  (data is CC terms; fine for testing). Web Data Commons publishes schema.org JobPosting extracts (unverified, check).
- Apify actors docs: schedule + dataset + "unique key" idempotency; no code needed.
- JobSpy: parallel per-site scrape, no scheduler/state. Nothing to adopt beyond field mapping.
Attribution: only MIT/BSD/Apache code copied needs a NOTICE entry; concepts need none. Current plan copies no code.

### B2. Recommended event pipeline
Topics (Pub/Sub; each with a `-dlq` topic, 5 delivery attempts, exponential backoff 10s-10m):
1. `source.tick` : `{source_id, due_at, attempt}` from Cloud Scheduler -> ingest worker. Per-source cadence with +-15% jitter
   (compute `next_due` in Firestore/SQL; a single 1-min scheduler fans out due sources).
2. `job.observed` : `{source_id, job_ref, canonical_url, fetched_at, content_hash, fields..., raw_gcs_uri}`.
   Key (ordering key) = `source_id|job_ref` so updates for one job stay ordered.
3. `job.upserted` (after dedupe, store): `{job_id, version, change: new|changed|unchanged, hash}` -> embedder.
4. `job.embedded` -> router -> matcher as today. `job.closed` : `{job_id, reason: expired|404|validThrough|absent_n_runs}`.
5. `source.health`: `{source_id, ok, latency, n_jobs, n_err, at}`.

Ingest per source run:
- Per-host token bucket (x/time/rate, default 1 rps, 0.2 rps for HTML), global concurrency cap, honour Retry-After; send
  `If-None-Match`/`If-Modified-Since` (store ETag per source URL); ATS JSON endpoints often lack ETag, so hash instead.
- Content hash = sha256 of normalised fields (title, location, description text, pay, apply URL), not raw HTML. Publish
  `job.observed` only if hash differs from stored; still bump `last_seen_at` (cheap write, no event).
- Idempotent upsert: primary key `job_id = sha1(source_type|board|ats_job_id)`; `INSERT ... ON CONFLICT (job_id) DO UPDATE
  WHERE hash <> excluded.hash`. Consumers dedupe on `(job_id, hash)`; Pub/Sub is at-least-once so every handler must be a no-op on replay.
- Cross-source dedupe, three tiers: (1) URL canonicalisation (lowercase host, strip utm/gh_src/lever-source, trailing slash,
  fragment; prefer ATS apply URL); (2) fingerprint `norm(company)|norm(title)|norm(city)` -> candidate cluster; (3) embedding cosine
  >= ~0.95 within cluster -> same `cluster_id`. Keep all source rows, pick a canonical one (ATS over aggregator).
- Closed-job detection: job absent from N=2 consecutive successful full listings (never count failed runs), or detail 404/410,
  or `validThrough` passed, or ATS `application_deadline` (Greenhouse exposes it, verified). Emit `job.closed`; soft-delete, keep 90 days.
- Health scoring: per source EWMA of success rate, p95 latency, jobs-count delta. Trip breaker (skip runs, exponential cool-off)
  at >50% errors over 10 runs or jobs count dropping >70% vs median (likely parser break/blocked, so do NOT mass-close).
  Alert via `source.health`; the "mass vanish" guard protects against false closures.
- DLQ: store the message plus error; a small admin command `replay --dlq X --since` republishes. Poison messages (schema
  errors) go to DLQ on first nack via explicit ack-and-forward.
- Backfill/replay: raw payloads in GCS keyed `source/date/hash`; replay = republish `job.observed` from GCS with `backfill=true`
  (lower priority subscription, rate limited). Version parsers (`parser_version`) and re-run when pay/extractor rules change.
- Ordering key caveat: ordered delivery limits throughput per key and a nack blocks that key; fine at one key per job.

## Order of work
1. Lever `interval` fix, Greenhouse `pay_transparency=true`, Ashby `includeCompensation=true` (cheap, high yield).
2. Pay record with `layer` and annualisation; text-rule upgrade with fixtures.
3. content hash + `job.closed` + health/breaker.
4. JSON-LD reader. 5. kNN/ASHE estimator.
