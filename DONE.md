# DONE: Job Radar (M5) and the 2026-12-04 pull-in

Live: https://wavelength-es01.web.app (demo1-ff0f7, europe-west1). All services min-instances 0; only api and briefing public; tailor and latex IAM-only; budget alert 5 GBP.

## Shipped
| Area | Issues | Key commit |
|---|---|---|
| Job sources, events, matching rules, packs, deploy | JR-1..4, 15..21, 20b, 17 | 198b4b9 |
| Truth guard | JR-9a | 7e44fb1 |
| Profile, CV, latex service, Gemini tailoring ladder | JR-5..9 | 67ea1e5 |
| Cover note writer (streamed Gemini, dials, claim check) | JR-24, JR-25 | b78874c |
| What-if and Taste Mirror | JR-26, JR-28 | 54e3f5d |
| Deadlines calendar feed | JR-27 | 3cbfb69 |
| Company signals and hiring soon; company watch | JR-22, JR-29 | 3d8efad |
| Spaceship feel (sound on by default, word landing, status strip) | JR-23 | 07c14df |
| Push notifications and installable app | JR-32 | 3cbfb69 |
| Briefing cold start (weights 81 s -> 1.3 s) | JR-31 | ad8d345 |
| Job Radar docs, diagram 07 | JR-30 | fa03cc2 |

## Reviews (all findings fixed with a failing test first)
- JR-5, JR-8 (earlier), JR-9 (8 findings), JR-27/32a (3 findings + 2 checks): .tsf/review/.
- Integration QA on the local stack: .tsf/review/integration-qa.md; all B and C items fixed.

## Measured
- Live: match delivered 1.3 s after publish; first full cloud pass of 81 boards in 4 ticks (778 s total, each under the 4-min budget), 12,205 jobs, 0 DLQ, no OOM.
- Cold /search over 12k jobs: 12.8 s -> 0.63 s with day packs (warm 0.24 s).
- Gemini 3.1 Flash-Lite (eu): claim check caught 15/15 fabrications, passed 86/86 faithful rewrites; tailoring about USD 0.008 per job; cover note first token about 1.2 s, whole note 3-4 s.

## Waiting on the owner
- Sign in once and try search and paste (the only checks that need the owner's login).
- Web Push certificate (console only) to switch push on.
- Cover note cap: keep 16 calls/day, or 40/day with a 4 GBP monthly Gemini ceiling.
- Yes/no on a Gmail Apps Script for LinkedIn alert emails.
- Optional Companies House API key (funding signal).

## Known limits
- The sharded, replicated matchers do not speed up a single user (README says so).
- A Lab run redelivered after its 600 s ack deadline could replay twice across the two ingest instances.
- Cloud Run request logs record the calendar feed URL; rotate it if logs are shared.

## Added after the first deploy (2026-12-03)
- Monthly Gemini ceiling GBP 4 (reserve worst case, settle actual), cover cap 40/day: 15769db.
- LinkedIn alert emails via the owner's Gmail Apps Script, with review fixes: a11223d, 9e651d6.
- Cross-radar privacy fix (job Events reached sandbox research subs; 6,566 wrong deliveries deleted, recount 0): 2e6e0a1.
- Streaming day packs and api at 1 GiB after two OOMs: d3af286.
- Measured: ~90-100 genuine UK entry-level CS jobs in the archive today; title-only alert jobs clear the 0.69 bar 3 times in 8.

## 2026-12-03 push

| Issue | What | Verify |
|---|---|---|
| JR-37 | LinkedIn alert jobs reach the alert owner below the bar, in a "From LinkedIn" group; no push below the bar; refreshed when a board posting upgrades them | go test (scope, no push, refresh) + replay diff |
| JR-38a | first_seen set once by ingest; baseline sightings for alerts and captures | go test (duplicate alert: lead > 0; new alert: missed) |
| JR-38b | GET /baselines and the "Vs LinkedIn and Trackr" panel | go test + vitest |
| JR-39 | Probe public ATS boards for missed and captured companies; learned and watched boards polled every 5 min | go test with fixtures |
| JR-40, JR-42 | Jobs stage never empty; Profile shows the CV as it prints | vitest |
| JR-41 | New-profile inbox fill from the archive, async, with fill_stats | go test |
| JR-43 | CV parse: dates no longer read as locations; empty target_role filled from the CV | pytest (synthetic .tex) + go test + fill replay (top 20 identical at stretch 0) |
| JR-44 | Posted-date recency and hard rules on by default in inbox, fill and search | go test + vitest |
| JR-45 | One-box add (link or ad text) on /jobs/capture; ATS public APIs only, host allowlist, no redirects, size cap; bookmarklet and share target | go test (fixture ATS responses) + vitest + one live Greenhouse fetch |
| JR-46 | One path through Tailor, Search and Profile; extras behind More | vitest |
| JR-47 | Requirement spider in Tailor, no model call on drag | vitest |
| JR-48, JR-53 | Route animation on the Jobs dock; rows move to their new place (FLIP, reduced motion respected) | vitest |
| JR-49 | Own spokes and live in-browser re-rank, saved on release | go test + vitest |
| JR-50 | 14-inch and phone layouts | screenshots at 1512 and 390 |
| JR-51 | Role types allow-list through ingest, router, matcher, inbox, fill and search | go test + dry-run counts per type |
| JR-52 | Cover letters via the owner's own Claude or ChatGPT: packet, paste-back claim check (one Gemini call), Docs copy; prompt and example private, deleted with the profile; review fixes | go test + pytest + vitest (60 KB clipboard) |
| JR-54 | Market "What to learn next" from near-miss jobs | go test + market replay diff |
