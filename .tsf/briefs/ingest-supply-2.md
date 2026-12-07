# Search supply 2 (Lead, 2026-12-07)

Problem 3 in `.tsf/research/search-health-1206.md` §3 is still open. By December the graduate supply is thin: about 40 new jobs a day.

## Do
1. **Workday graduate boards that never succeeded:** `workday:barclays`, `dyson`, `kainos`, `lbg`, `rbs`, `rollsroyce.Intern_Graduate`.
   - Read their current `ingest_sources/*` state. Their first poll on 12-04 got "rate limited", and they may never have been polled again.
   - Make ingest retry a rate-limited source on a **back-off** that honours `Retry-After`: 1 h, 4 h, 12 h, then daily. Space requests to each Workday host at no more than 1 per 10 s.
   - Never work around a limit: no IP or user-agent tricks, and no parallel requests to the same host.
   - Failing test first (Go, fake clock).
2. **Stale sources:** lever had nothing new for 29 h, and oracle for 31 h. Read whether those polls succeed and return 304 or 200 with nothing new (genuinely quiet), or are failing silently. Fix any silent failure, test first.
3. **Zero-job sources:** `rss:sifted`, `rss:uktn` and `yc:directory` were polled with 0 jobs and no error. These are signal feeds, not job feeds, so confirm 0 jobs is expected. If it is, mark them so health reports don't read them as broken.
4. Write `.tsf/research/ingest-supply-1207.md`: what each source does now and the expected effect on daily new jobs. Measure it after one deploy cycle if you can.

## Rules
- Respect robots.txt and the limits.
- Read Firestore with gcloud; never edit usage counters.
- Verify: `make test-go` for ingest.
