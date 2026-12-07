# Ingest supply 2 (2026-12-07)

Read from `ingest_sources/*` in demo1-ff0f7 at about 00:30Z on 2026-12-07 (read-only; no counters or states written). Follows `search-health-1206.md` problem 3.

## 1. Workday graduate boards

State now: barclays, dyson, kainos, lbg, rbs, rollsroyce.Intern_Graduate all have `last_good_at` unset, `fails` 5, outcome `error`, error `POST .../jobs: rate limited`, `next_due_at` 7 days out. The 429 comes on the first list POST of a poll, so the failure is not caused by our request spacing within a poll (one POST per poll per host). Whether Workday refuses GCP egress addresses or the tenants rate limit this client is not measured. No Retry-After value was ever stored, so it is not known whether the host sends one.

Changes (lane supply2):
- A 429 now sets the next poll by a ladder of 1 h, 4 h, 12 h, then 24 h per failure in a row. A Retry-After from the host (seconds or HTTP date, GET and POST) wins when longer than the step, capped at 24 h. Before: 24 h doubling to 7 days.
- A rate-limited failure no longer opens the source breaker (its cool-off is the source interval, 6 h to 24 h, and would only lengthen the ladder).
- Fix found on the way: a source was due again once `now - polled_at >= interval` whatever `next_due_at` said. Workday's interval is 6 h, so the day-long back-off was never held. A failed poll's back-off up to a day now holds until `next_due_at`.
- `*.myworkdayjobs.com` is spaced 10 s per call (other hosts keep 1 s). Ad fetches per poll drop from 150 to 60 so a cold poll stays near 10 minutes. Requests to one host stay serial.
- No IP, user-agent or parallelism changes.

Expected effect on daily new jobs: not measured. If the 429 is a block on our egress, the ladder only makes one polite attempt per step and the six boards stay at 0 jobs. If the earlier 429s were load-related, the first success would be a cold read of each board (the graduate boards list on the order of 100 to 600 jobs; not measured). Measure after one deploy cycle: `fails` and `last_good_at` on the six `workday:*` docs, and `day_opened` after the first good poll.

## 2. Stale sources (lever, oracle)

Not a silent failure. Every lever board (binance, octoenergy, outreach, palantir, shieldai, sonarsource, spotify) polled within the last hour with `fails` 0, `last_good_at` within seconds of `polled_at` and outcome `unchanged`. The oracle board `jpmc.fa.oraclecloud.com:CX_1001` also polled at 00:15Z, good at 00:18Z, `unchanged`, `fails` 0. They are quiet, not failing. No code change.

One thing to check: oracle `jobs` is 300 now against 524 in the 12-06 report. An `unchanged` outcome with a smaller count could be the UK filter or the detail cap leaving a poll incomplete (closes are not issued then); not investigated further.

## 3. Zero-job sources

`rss:sifted`, `rss:uktn` and `yc:directory` are signal feeds (news and the YC directory feeding the hiring_soon match). They list no jobs, so 0 jobs is expected. They polled with `fails` 0. They looked broken because the signal tick never recorded health, so `last_good_at` stayed unset and the health report counted them stale.

Changes: the signal tick now records each poll with `Health.Record` (sets `last_good_at`, `fails`, `ok_rate`; jobs stays 0), and sets `signal: true` on the state. `GET /sources/health` carries `signal` per source. The same applies to the `ch:` and `github:` sources. The signal tick only runs when someone watches a company, as before.

## Effect on daily new jobs

Steady state before: about 40 new jobs a day. Changes 2 and 3 add no jobs (lever and oracle are quiet; signals carry no jobs). Only the Workday boards could add supply, and only if Workday stops answering 429. Not measured; re-read `ingest_sources` after one deploy cycle.
