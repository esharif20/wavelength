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

Oracle jpmc 524 to 300, checked: no open job is lost or wrongly kept. The UK filter is the same as before (location facet plus GB country). The state at 00:15Z shows `jobs` 300, `jobs_delta` 150, `opened` 0, `closed` 0, `latency_ms` 173196. The cause is the detail cap on a cold cache: `oracleSeen` is in memory, so after an instance restart each poll reads at most 150 ads (about 3 minutes), leaves the rest out and returns `Complete: false`. `jobs` was `len(Postings)`, the ads read so far (150, then 300, rising by 150 a poll until all are read), not the board's size. The ads were already stored as events, so the polls published nothing (`unchanged`). An incomplete poll closes nothing (`pipeline.go` skips absent jobs when `!Complete`) and does not count a miss, so nothing was closed or kept wrongly.

Fix: `Result.Listed` (oracle sets it to the UK requisitions listed) and the tick reports `max(len(Postings), Listed)` as the board's size, so the count no longer dips after a restart. Test: `TestOracleCapAndCache`. Remaining cost, not changed: after each restart oracle takes about `ceil(listed/150)` polls to read every ad again, and a board that restarts more often than that never completes a poll, so it closes nothing in that time. Workday has the same cap and cache (not changed; its list total is also not reported as `Listed`).

### Oracle closes on a cold cache (checked 2026-12-07 from logs and Firestore)

Cloud Run logs for the ingest service over 48 h (2026-12-05 00:35Z to 2026-12-07 00:26Z, 2,730 log lines) show 74 distinct instances. By first to last log line: 61 lived 10 minutes or less, 13 lived 25 minutes or more, 8 an hour or more (the longest 1,448 and 1,288 minutes, both ended on 2026-12-06). So the ad cache starts empty often, and most instances end before oracle can refill it.

Oracle on a cold cache reads 150 ads a poll (about 3 minutes) and polls every 5 minutes, so reading all 524 takes 4 polls (about 20 minutes), and a close needs 2 complete polls in a row (`CloseAfterMisses`). Only the 13 instances above could do that, and the logs carry no per-poll line, so how many oracle polls were complete is not measured. Firestore: all 524 oracle events (`ingest_scope` jpmc CX_1001) are `opened` (517) or `refreshed` (7), none `closed`, none has `missed` above 0, and the source holds 10 `close_shares` entries of 0 (at least 10 complete polls, none missing a job). The last close: none. The board has been ingested since 2026-12-04 16:48Z, and no evidence shows a job that should have closed; the risk is delay, not wrong closes: a job that leaves the board stays open until an instance lives long enough.

Fix (test first: `TestUnreadButListedJobsStayOpenAndDroppedOnesClose`, `TestOracleCapAndCache`, `TestOracleDetailFailure`): the listing, not the ads, says a job is open. `Result.Unread` names listed jobs whose ad was not read (cap, failed ad, 429). Oracle now returns `Complete` when the whole list was read; the pipeline keeps an unread job open, resets its miss count, and leaves it out of the breaker's close count. A cold start therefore closes jobs that left the board after two polls, with nothing persisted. Not changed: new ads still take about 4 polls to be read and opened; Workday has the same cap and still marks a capped poll incomplete.

## 3. Zero-job sources

`rss:sifted`, `rss:uktn` and `yc:directory` are signal feeds (news and the YC directory feeding the hiring_soon match). They list no jobs, so 0 jobs is expected. They polled with `fails` 0. They looked broken because the signal tick never recorded health, so `last_good_at` stayed unset and the health report counted them stale.

Changes: the signal tick now records each poll with `Health.Record` (sets `last_good_at`, `fails`, `ok_rate`; jobs stays 0), and sets `signal: true` on the state. `GET /sources/health` carries `signal` per source. The same applies to the `ch:` and `github:` sources. The signal tick only runs when someone watches a company, as before.

## Effect on daily new jobs

Steady state before: about 40 new jobs a day. Changes 2 and 3 add no jobs (lever and oracle are quiet; signals carry no jobs). Only the Workday boards could add supply, and only if Workday stops answering 429. Not measured; re-read `ingest_sources` after one deploy cycle.
