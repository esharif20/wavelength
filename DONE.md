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

## 2026-12-03 (second push: live e2e, eligibility, mail, review)

### Shipped
- **Eligibility.** Each job carries a band (eligible, have a chance, blocked, not checked) with the sentence that decided it; "About you" facts form (private) and the optional "Hide jobs I can't apply to" fold. Sample and live both checked: saving About you works on the live site after the CORS fix for PUT.
- **What you want.** Role types, interest phrases, an avoid list, skills to learn (the Market's "I want this"), Sort by pay with "pay not stated"; skip one-taps for wrong industry and pay too low.
- **Mail tracking.** Gmail accounts (up to three, one calendar writer, dry-run counts), mail suggestions in the Queue with an assessment column, ambiguous suggestions ask which application, and a keyless setup that signs in as the address and pairs by a six-digit code instead of a pasted token.
- **Live e2e fixes (web).** The upload stage says "Reading your CV..." instead of "No CV yet"; the tour opens only after 1.5 s of quiet and never swallows a click; Show anyway adds the job to today's list at once; unknown posting dates no longer print as an age of about 2,000 years; numbers carry thousands separators ("14,895 seniority"); a new account no longer fires a burst of 404s; counts never render as a dash while rolling.
- **Impeccable re-check.** Critique 27 to 30 of 40, audit 14 to 16 of 20. Fixed since: the Queue's mail block is compact (board starts about y=500 at 1512 instead of 655), the fault red moved from 3.9:1 to 5.0:1 on white.

### Measured (live, fictional test account)
- Upload of a CV: 47.8 s for `POST /profile/cv`, first job row 30 s after that (found before the stage text fix; the text now says what is happening, the time is unchanged).
- `GET /activity/summary` p50 7.2 s, max 15.6 s over 42 calls in 23 minutes; `GET /inbox` p50 4.4 s, max 19.5 s; `GET /market` max 9.8 s; adding an interest 2.9 to 4.1 s for the preview and 4.6 to 5.6 s to save.
- Model budget used by one full live walk: 4 Gemini calls (one tailoring of 5 bullets) and 15 cover calls (5 streams), about USD 0.024 of the monthly ceiling. Render PDF failed 20 of 20 calls (a nil map marshalled as null) before the fix.
- Local owner-path run: 5,170 open jobs in the archive after one tick (all Workable at that point); the dial ids for Infra and ML and AI were being dropped until the ids were fixed.

### Incident: Workable re-key (2026-12-03)
- A change that trimmed the Workable ref and company, which are inputs to the job's key, made every Workable job look new. One forced poll published 15,706 events (about 7.9k opened under new ids, about 7.9k closed for the old ones) and none refreshed.
- The embedder was paused at a backlog of about 13.4k. Before the pause 3,610 duplicate objects reached the archive, 33 old ones were marked closed, and the owner got 11 duplicate deliveries (one real card wrongly closed). No applications or pushes were affected.
- Fix: ingest keys on the raw ref again; the api treats an "opened" whose URL is already live as a refresh and ignores a "closed" whose posting is still open under another id. Recovery order and the pending data repair (about 15.8k Firestore writes, then removing the duplicates) are in `.tsf/research/workable-rekey.md`. Lesson: never normalise a key input without a migration, and count a forced republish before resuming the queue.

### Reviews
- JR-70 (email tracking): no privacy P0; P1s on delete racing queued mail, an unevidenced event start, high-confidence model answers acting without confirmation, and ambiguous proposals; the ambiguous one is fixed (confirm needs a chosen application).
- Keyless Gmail: an address could be claimed without proof of ownership, and two profiles could claim the same address at once; the pairing code closes the first. See `.tsf/review/keyless-gmail.md`.

### Budgets in force
Gemini 40 calls a day, mail model 20 calls a day, monthly ceiling USD 5 (reserve the worst case, settle the actual).

### Open
- Workable repair and duplicate cleanup (needs approval; order matters).
- Render PDF and slow reads (`/activity/summary`, `/inbox`) from the live e2e, and the funnel line that read "0 above your bar, 9 picked", are with their lanes.
- Pair-by-code UI and the script's real "make a copy" link (the Open setup link still points at the tools folder).
- Pale "Cap" label contrast (vendored component) and the 2560 stage height.
- Web Push certificate (console only) and the optional Companies House key.
- scheduler.sh is manual (CI lacks cloudscheduler.admin): run `bash deploy/scheduler.sh` by hand after a change to the Scheduler jobs (last run for the 03:45 `calibrate` job).

## 2026-12-03 evening: state when the Lead paused (usage limit)
- Live: search ranks by query; calibrated per-subscription alert bars; Steer/Tailor/Why/dock polish; 60 FPS drags (traced); opens on Jobs; Gmail pairing (keyless, fingerprint, Re-pair); eligibility; What you want.
- Landed, deploying via CI: dial-save speed-up; aim part 1 (Stretch scales interest phrases, old target role cleared); one-click Connect calendar + Docs (hidden until the owner's OAuth console steps + secrets).
- In flight: lane jobs (aim chips UI (D), then requirement dedupe, per-source poll counts, cold-start snapshot, 01:44Z duplicate-guard proof); lane editor (live CV editor: CM6 keystroke frames over budget, timeboxed fix, then Tailor stage); lane mail (live Stretch re-rank, Spaceship S2+S1+S3, band snap).
- Owner to do: Google Auth Platform console steps + GOOGLE_OAUTH_CLIENT_ID/SECRET secrets; Gmail shared-script link; set "What you're open to" once (D) lands.
- Decided: Cerebras not adopted (US-only, no quality evidence); live feel via Vertex prefetch-on-hover + sentence-level rewrite (next Spaceship batch).

## 2026-12-04 early hours: what landed since the pause
- Search: hybrid lexical (BM25, fuzzy, title+company) fused with vectors (RRF); query decides, dials tie-break. 26-query eval: P@10 .48 -> .84, typos .32 -> 1.00. Live as-you-type (150 ms pause, ~160 ms server). Cities archived (filled by normal polls). Company discovery: an unknown company name probes Ashby/Greenhouse/Lever/Workable and ingests its board (Runna: 11 roles in ~2 s).
- Seniority: an essential "2+ years" ask is never Junior/Graduate (stated requirements now reach the archive; refresh-once backfill, never re-delivers).
- Cover v2: literal Spaceship front-end port (knob playhead, pull, future knobs, HUD, sounds), owner's letter structure, per-user prompt + example letter, grounded company research with no CV text and sourced facts only, Cerebras qwen-3.8-27b for live rewrites (redacted, 5/min, 200/day, USD 1/month caps, Flash-Lite fallback), variant scrubber, Focus mode with fact-check boxes.
- Tailor: inline diff, Covers chips, changed bullets marked on the paper; text cut app-wide; New-version reload pill.
- Live dock: radar sweep with today's arrivals, removed jobs with Show anyway, pipeline view with real per-hop ms.
- Market: role families (nightly, ~10 Gemini calls/day on ad text only) with covered/missing skills and lift.
- Company chips (size band from Wikidata + hiring growth); Profile CV opens from cache in ~0.2-0.35 s; cold-start snapshot.
- Responsive pass: fluid type, container queries, Why drawer < 1400 px, no clipped text at 1024-2560.
- Fixes to the deploy path: CI never deploys on a red test; api/embedder images now redeploy their twin services (jobs-packer, embedder-live had been stale).
- 60 FPS: drags hold 16.8 ms at 6x on heavy data except single frames traced to machine load; editor typing exception recorded in plan.md.
- Owner to do: Cerebras deployer viewer grant (one gcloud line); Google OAuth console steps + 2 secrets for Connect; Gmail script link; optionally Cerebras $10 tier for full-speed prefetch.
- Pending: Workable proof poll 2026-12-04 15:30Z (opened/closed/held vs baseline; ~6k dates fill).

## 2026-12-04 02:00-05:00Z: identity pass (Spaceship writing, semantic pub/sub, visible pipeline)
- Cerebras live on the cover writer (qwen-3.8-27b). Real account limits 450 req/min, so the gate follows the provider's headers; the binding guard is money: USD 2.20/month (owner: ~30 letters/month), per-user daily share, priority live > scrubber > pre-write. Measured: rewrite first word ~0.29 s, done 1.7 s; Gemini fallback first word 0.49 s, done 2.9 s; a pre-written knob stop is instant; ~USD 0.07 per letter session. Company research starts on job dwell (first word of a draft 3.8 s -> 0.8 s when prefetched).
- Layout around the identity: Jobs opens on the steering spider with the Live pipeline always open (real per-hop ms for every arriving job, stamped by router and matcher; counts agree with the list); Cover note and Tailor CV are the job's main actions; Cover opens straight into the writer, autoplaying; live cover preview in the Why panel; no auto tour, no TRY row.
- Two independent UI reviews (impeccable / design-taste): final-3 25/40 -> final-4 27/40, then all final-4 items fixed (incl. a writer pointer bug that threw every frame). Profile bullet tags now come from embeddings vs dial vectors (no keyword lists).
- Google Connect configured (consent screen, scopes, client, Picker key, secrets); privacy page at /privacy.html.
- Pending: live Cerebras rewrite/V/Focus re-check after the e2e account's daily cover cap resets (00:00Z); Workable proof poll 15:30Z; Gmail script link (owner).
- 05:30Z: final-5 review 29/40 (no regressions; writer at 6x: 0 errors, worst frame 33 ms); its last items fixed after: hold/V at the letter's end, Esc keeps the writer open from its knobs, plain status row ('76 words | 14 of 16 left today | ?'), no clipped labels, sign-off follows the body.

## 2026-12-04 day: owner's polish round (cover spend, dials from the job, search, ingest v2, one design language)
- **Cover limit fixed (cover-v3).** Metered in letters (COVER_DAILY_LETTERS, default 15). Steering never counts. Checks run once after a 3 s settle. A reopen serves the stored letter. Retries max 2, and counter contention never kills a stream. A review found that one open could cost 2 letters; fixed with tests (refund on early failure, writer retry not fresh, partial letters stored). The limit state shows a centred card with a countdown, the last draft, and own-model / write-it-myself.
- **Dials from the job (C2+C3).**
  - Axes: 3-5 per job from its requirements, research and CV evidence. Greyed gap if there's no evidence.
  - Steering: fixed centre; PullBar shows the measured move against the one asked for, plus a word-diff ghost with Undo; tone and length sit under Style.
  - Signal check: toward +0.034, away -0.016, no-op +0.006 (sd 0.007); 14/16 right direction.
  - Claim check: 20/20 against the old dials' 20/33.
  - Cost: about 11 Cerebras calls a letter. Cerebras cap USD 1/month.
- **Tailor v2.** One page: match ring on one 0-100 scale; every bullet a row with PullBar, diff, Accept/Reject; Me<->Job slider; requirement meters; refusals shown as ghosts; honest progress; choices kept per job. The Cerebras steer route is built but OFF (TAILOR_FAST=0) until the owner says yes.
- **Search.**
  - Read: a city that titles use more than locations is not a place. Inferred filters become removable chips; BM25+vector RRF; GET /search/read suggestions.
  - Hot stages: lexicon extends instead of rebuilding (1.8 vs 91 ms), memoised verdicts, Results only for shown jobs (judge+dedupe 80 -> 41 ms cold, 20 warm).
  - Live before: p50 551 / p95 654 ms. Rust ruled out: the dot products are about 4 ms.
- **Ingest v2.**
  - Pay: stated pay from structured ATS fields, 47-49% -> 55.7% of jobs. Estimates (kNN n>=8 p20-p80, then ONS ASHE, OGL) bring stated-or-estimated to 66.5%; leave-one-out 72% in interval. Kept apart from stated pay; 'Include estimates' on pay sort.
  - Pipeline: job.upserted/closed contract, DLQ + replay, raw postings in GCS, source health + breaker, mass-vanish guard, close only after 2 missed full runs.
  - New sources: JSON-LD (BT, Just Eat Takeaway), Oracle (JPMorgan), Amazon UK. Paddle, Octopus Energy and Checkout.com seeded; Workday tenants now polled.
- **Embedder backlog fixed.** Ingest to embedder was 106-489 s every hour. Causes: a refresh loop republished every job on every poll (11,956 of 12,056), and the embedder was capped at 2 instances. Store fix plus max 6; backlog 0/0 s since 15:58Z.
- **Workable fixes.**
  - The 60 s client timeout cut the feed; it now has a 10 min budget.
  - A failed poll waited 24 h; it now retries after 1 h, doubling.
  - The due check ignored next_due_at.
- **One design language.** Scaffold in web/src/index.css: overview, pill, key/value rows, numbered steps, expand, motion tokens; patterns studied from Protocol Explorer, nothing copied. The Jobs page is rebuilt on it:
  - Job overview panel; Why it fits as numbered Met/Partial/Missing rows;
  - Steer rail with rank moves; a Cover card that grows into the writer;
  - J/K, 1/2/3 and ? keys; sounds on steer, tabs and Keep/Skip; MIT fx ports.
  - Prod build at 6x CPU: frame p95 16.7 ms.
- **Also:** resizable panes; Gmail mail-only script, second account, clearer connect; the owner stuck on Sample after sign-in (fixed).
- **Owner to do / decide:**
  - Run `bash deploy/bootstrap.sh` (new Pub/Sub topics; the agent was not permitted).
  - Decide: Cerebras first drafts when the letters run out; Cerebras for tailoring (TAILOR_FAST); letters per day.

## 2026-12-04 evening: cover v4, tailor v3, type pass, Workable live
- **Cover v4.** The bar: more control than pasting an example letter, the job description and the CV into Claude.
  - Controls: lock (sentence or paragraph, survives steers and reopen), aim (select a span and choose a CV line or fact; only that span changes, with Undo), outline before prose (requirement → CV line → one fact; reorder, swap, drop), requirement cards (in letter / evidence unused / gap), grounding on hover, paragraph versions (3 in one call on request, ←/→, Use), "in your style" from the example letter, device memory of accepted swaps, highlight-to-emphasise (closed loop, 0.7 decay, fact/angle licence, 4-gram copy check).
  - Writing: stop-slop ban list plus a local post-check that rewrites only the offending sentence; no stock opener; one fact per paragraph tied to evidence.
  - Fixes:
    - the duplicated opening (splice guard);
    - unchecked sentences shown as failures;
    - checks and research starved by the old per-call cap (now COVER_DAILY_CHECKS 120 and COVER_DAILY_RESEARCH 20, inside the Gemini ceiling);
    - the 429 client loop;
    - axes 503 (embedder-live max 3, retry and cache);
    - the JSON echo from the fast model (plain-text prompts and unwrap);
    - restore 400 on letters over 4000 B (edits were lost on reopen).
  - Cost: rewrite prompts 12.4 KB → 3.3 KB, about 2.8x cheaper per call; endings and prewrites only above 50% of the day share; quiet underline flags; plain "Live rewrites paused until 00:00 · drafts still work".
  - Live e2e on the e2e account: write, check, lock, aim, steer, versions and reopen all clean (.tsf/review/cover-v4/live.md). 60 FPS on a prod build, with 0 overlaps in 6 states.
- **Tailor v3.** The CV page is the stage and changes live as you steer, with changed words highlighted; one status line; fills 2560; sounds.
- **Type pass.** One set of text roles, ≤3-word labels derived from the source text (lib/shortlabel.ts), contrast ≥4.5:1 in light and dark, a 13 px floor, click sounds on Search, Queue and Profile.
- **Workable proof PASS** after three fixes: 10 min body budget, spool-then-parse, and due ordering. 7,760 jobs; 177 opened, 0 wrongly closed; zero dates 5,967 → under 3,000. Ingest at 1Gi.
- **Pub/Sub v2 topics live** (owner ran bootstrap). Workday tenants stay off (all 429 from GCP).
- **Search live:** p50 281 / p95 430 ms (was 551/654). Meilisearch tested and not adopted.
- **Cerebras cap USD 3/month (~£2.40),** owner's call.
- **Owner to decide:** Cerebras first drafts when letters run out; Cerebras for tailoring (TAILOR_FAST); gap questions that store answers.

## 2026-12-05 overnight (owner asleep 05:00–09:00Z): every problem researched, diagnosed, fixed and checked live
Research notes are in .tsf/research/: search-intel.md, cover-cerebras-next.md, radar-steer.md, tailor-best.md, coverage.md. Live reports are in .tsf/review/.

- **Cover note: select to steer (v7), live.**
  - Select words in the letter, or a phrase in the job ad, and the nearest 1–2 sentences re-form in place as Cerebras streams, with no button. Esc reverts.
  - Live (e2e): letter words 0.8–1.0 s from mouse-up to first change, 0.10p a selection; ad phrase 0.48 s from mouse-up even as the first call on a fresh instance (CV vectors kept warm per process), 0.12p.
  - **Requirement map** in the empty right column: up to 6 job themes, each linked by a curved line to the sentence covering it. Hovering either side lights the other; uncovered themes are hollow, with "gap: ask me". It has a "Why here" pin from the company research, and selecting an ad phrase there steers.
  - **Hold the circle:** a single press-and-hold now opens the fan (it needed a double press before). The fan shows the job's spokes plus up to 3 of your own highlights as "More: …". Fan in 0.5 s, text in 2–2.7 s.
  - **Fixed:**
    - hover lag (p95 33 → 16.8 ms at 6x CPU);
    - the blank gap between paragraphs on reopened letters;
    - stray crosshair lines (now shown only while steering);
    - UK English everywhere: prompts + a word-list pass, saved letters included ("specialized" → "specialised").
  - **Data-loss bugs fixed:** a CV tailoring that finished after a letter was saved could wipe the letter, its checks and its dials (two places).
  - **Video:** .tsf/review/cover-v6/live/{v7,hold}/*.webm.
- **Search v4, live.**
  - "ai engineer" is read as the role "AI engineer", not "engineer". The same goes for data analyst, product designer, quant researcher, SRE and others.
  - Synonyms (AI/ML/LLM/GenAI, SWE, PM, SRE, front-end, quant…).
  - Semantic role families learned daily from 17,850 job titles, so new roles are picked up without lists, with "New roles" chips.
  - Unstated-level jobs that ask 0–2 years show under Graduate/Junior as "Likely entry level".
  - "N matching jobs hidden by your rules (show them)".
  - **Eval:** 82 queries / 123 runs, P@10 0.71 → 0.73, nDCG 0.79 → 0.82, 13 better, 0 worse.
  - **Speed (live, uncached):** Your rules p50 280 ms, Everything 380 ms (was 570 ms / 2,060 ms).
  - **Why "ai engineer" still looks thin for you:** the archive has 216 open AI/ML-titled jobs, but very few state graduate/junior, and your rules hide most jobs (~19.7k).
- **Radar dials (v2), live.**
  - **Root cause:** dials were "X versus Y" directions folded into one vector, so raising Frontend actively subtracted ML. The bar was also re-ranked on every save, and the top-8 had no stickiness.
  - **Now:**
    - each dial only adds a boost;
    - the bar comes from your CV match alone;
    - each raised dial reserves its own slots;
    - picks hold unless clearly beaten;
    - jobs under the bar show in "Below your bar" rather than vanishing;
    - a pill says which dial lifted each pick.
  - **Live video:** ML max, then Frontend max. The same 4 picks throughout, with the ML Graduate kept (.tsf/review/radar-v2/live/).
- **Tailor v4, live.**
  - The coverage header with requirement chips (hollow when your CV has no evidence) on one score scale.
  - Only meaningful suggestions, inline word diffs with the requirement and source bullet, Keep/Undo on the row, J/K/Y/N, "Keep all (n)".
  - Click a requirement chip to steer the nearest bullets.
  - An optional recruiter-skim view, grey one-line refusals, the PDF button with its count, UK English.
  - **Chip-steer fix:** the model was bolting the requirement's claims onto bullets, so every chip was refused. Now it re-orders and re-words only, retries once, and says "stays as written" when the bullet has no evidence.
- **Coverage.**
  - 42 more UK-hiring boards (84 seeded).
  - Entry level inferred at ingest for unstated jobs, and kept by the api, so the Jobs inbox's Graduate/Junior chips include them.
  - Workday stays off (blocked from every network we tried).
  - A pay bug fixed: "weekly lunch stipend of $75" no longer shows as pay.
- **Speed and robustness.**
  - The embedder runs on onnxruntime with identical vectors (min cosine above 0.99999): image 563 → 229 MB, cold start 9–12 s → ~3 s in tests.
  - The model now loads at start-up (concurrent first requests had each loaded a copy: 33–44 s).
  - CI builds images alongside the tests (~1 min faster).
- **Cold start now (live 07:38Z, every service scaled to zero):** Cover dials drawn 2.2 s after opening (was 52 s); first draft stream 2.3 s; first search after idle ~5 s.
- **Also fixed:**
  - pasted or linked jobs open themselves (they used to open another job);
  - pasted ads read the company from structured data or 'at <Company>', not the ad's 2nd line.
- **Fixed 09:00Z:**
  - Write note (or Tailor CV) on a pasted job you haven't kept now keeps it and opens the writer: first Cover call 180 ms after the click, live.
  - Search 'Everything' live p50 297–362 ms (was 380); Your rules 263–309 ms. Eval unchanged.
- **Not done or not enabled (your call):**
  - LLM enrichment of every job at ingest would cost £17–34/month, over your £5 cap, so it's off.
  - Keeping instances warm (10p/month ping; ~£4–6 for a warm embedder) is off.
  - The style card from your example letter works in-session but stores nothing until you say yes.
  - Sweeping the radar on YOUR profile needs your OK to read it.

## 2026-12-05 midday: owner's live reports fixed
- **Fan stuck on "Finding spokes…".** The page re-asked for spokes while the fan was open and dropped the answers. Fixed, with a test.
- **Drafts leaked labels and notes, and restated the ad** ("Version 1", "Paragraph 2: …", "I will rewrite the entire…"). Fixed:
  - guards on every output path and on saved letters;
  - a restated-ad paragraph shows a one-click Redraft.
  - Live: 10 letters with 0 leaks (the guard rewrote 8 bad pieces on the way).
- **Hover lag.** The real case was during a streamed rewrite: two renders per token plus a forced layout. Fixed: slow frames during a rewrite 6 → 1 at 4x CPU.
- **Visuals:**
  - one plain "Finding spokes…";
  - highlight boxes snap to whole words with a soft fill;
  - the crosshair only while held;
  - Endings as a plain list;
  - the chips no longer on the line.
- **Tour** (5 steps, "?" to replay), and the **Requirement map follows the scroll**: rows level with their sentences, off-screen ones as edge markers.

## 2026-12-06: Tailor requirement-click (live, e2e, 2 jobs)
- **Overnight test (00:13Z):** 2 of 6 clicks rewrote a bullet (7.5 s and 3.1 s); two showed "busy". Causes: two bullets reserving the same usage doc at once (Firestore contention), and an evidence check that read missing cosines as "no evidence".
- **Fixes:**
  - retry the reservation on contention;
  - backfill missing cosines;
  - background asks (degree, years, right to work) become info chips with no model call;
  - skill chips steer only bullets that name the skill, otherwise "Not in your CV" plus the gap question;
  - model meta-prose is read as unchanged.
- **After (438e3a6):**
  - rewrites shown in 0.69 s p50 (was 3–7.5 s);
  - 0 busy errors;
  - 3 of 4 steerable chips gave a checked, keepable rewrite (the miss: a bullet already saying Python, left as it was);
  - "Not in your CV" 2 of 2, instant;
  - about 0.065p per steered chip.

## 2026-12-06: Tailor whole-CV evidence (live, e2e, 6 jobs, c48fe87)
- **What changed:**
  - A skill chip with no matching bullet in the tailored set now looks across the whole CV and offers "Your <section> bullet … covers X: add it?".
  - Pasted jobs and jobs with no requirements repair themselves once.
- **Review defects fixed, each with a failing test written first:**
  - A repair could drop kept drafts. Drafts now carry through, and a failed repair restores the previous doc.
  - A repair could be requested again on every open. It now runs once per doc, inside a transaction.
  - Two adopts at the same moment could lose one. Adopts are now atomic.
- **Gate results:**
  - Chips show on 6 of 6 jobs, pressable in 34–148 ms.
  - Kept drafts lost: 0.
  - Keepable rewrites: 9 of 15 = 60% pooled. 75% in the second run, once the adopted rows were in place.
  - First result in 784 ms (p50) and 1.19 s (max).
  - Each click gives one outcome, at about 0.06p per model chip.
- **Misses:** 4 rewrites came back unchanged, and 1 claim-check refusal survived its repair round. One job's three chips are honestly "no evidence", because the CV has none for those skills.
- **Logs:** .tsf/review/tsteer-live/run3.log and run4.log.

## 2026-12-06 morning: Cover = Spaceship (release 1), then grounded in the job and CV (release 2)

**Release 1 (dc56e94): Cover matches upstream Spaceship.** Upstream modules are ported under MIT. Matching was proven by replaying the five gestures from the demo video on upstream and on ours (`web/qa/spaceship-up.mjs`, `qa/spaceship-parity.mjs`; shots are in `.tsf/review/spaceship-parity/`). The five gestures:
- the knob discards text on a drag back and rewrites it on a 100 ms rest;
- the left rail;
- attention boxes;
- the hold-to-open vector fan with direction and strength, and parked vectors;
- realisation pins in the right margin.

The influence, relevance and realisation scores come from Gemini Decisions through the owner's AI Studio key, which stays server-side, with bge and Cerebras as fallbacks.

Cost per scripted session:
- Cerebras: 2.5–3.6p (cap 8p);
- Decisions: about 0.2p;
- peak rate: 3 calls/s.

The review found and fixed two metering defects:
- a reply with missing usage was settled at worst case instead of 0;
- a duplicate sentence index no longer pays twice.

**Release 2 (08eba80, cf8cecb): better than Spaceship for a letter.**

| Feature | Live result on wl-e2e |
|---|---|
| Vector-menu dimensions from the job, offered only where the CV backs them, tagged "from the ad" | Shown first on a job with backed requirements |
| Requirement pins with "Covers N of M" | Pass |
| Evidence on each pin; clicking a pin makes it a box | Pass |
| Versions | Pass |
| Trimmed when a steered pass invents a number or organisation | 10–12 numbers per letter, all from CV, ad or research |
| Vector pins at 0.70 (letter vectors score lower than story ones) | "tone: formal 90%" pinned |

The 6x-CPU scrub A/B against release 1 shows no regression.

**Search (dc56e94):**
- Role matches no longer hide in a closed "older" fold. It auto-opens on 6 of 7 queries that have no jobs inside the window.
- A tighter role gate: wrong-role jobs shown went from 6 to 2, and shown precision from 0.59 to 0.67.
- Eval: P@10 0.73 → 0.75, nDCG 0.82 → 0.84, MRR 0.88 → 0.90.
- Ingest logs a "source silent" warning. Workday backs off for 24 h and is then retried politely.

**Tailor (dc56e94):**
- An honest "already covers it" result when the bullet already leads with the term.
- A single retry that names the late term.

The live keepable-rate gate waits for the e2e Gemini claim-check share to reset at 00:10Z.

**Fix f41ea32 (live):**
- **Letter length.** A live letter had grown to 794 words with no sign-off. Letters now stop at the structure's target (about 380, 500 or 620 words including the header lines), with a 15% cap:
  - the server makes no call once the letter is full;
  - a continuation closes with the sign-off;
  - the word count turns amber from 90% of the target.
- **Double-click reveal.** When the request is refused, the reveal waits for any call still in flight, then shows the newest earlier phrases that are still in the text.

## Cover feel 3, live 51205f5 (2026-12-06)

This release fixes the problems in the owner's live recording (`.tsf/research/cover-recording-1206.md`).

**Controls**
- Spaceship's exact gestures, including the double press-hold for vectors, with a test that the constants match.
- Dragging no longer selects page text.

**Working without the look-ahead model call**
- The vector fan and boxes work when the look-ahead is refused (job axes and catalogue dims; links-scored boxes; back-off after a refusal).

**Fixes**
- Dragging forward after a drag-back writes again.
- Labels, leaders and the fan stay clear of the text, and the view follows the knob.

**Showing what drives the text**
- Each new sentence shows what it answers to while it streams.
- The steer's changed words are now underlined on the live site.

**Letter quality**
- The prompt lists what's already been said.
- Seams join cleanly.
- Paragraphs are capped at about 90 words.

**Spaceship polish**
- The rail ledger, ink lines and one accent colour.
- Sentence tools are in the toolbar.

**Testing**
- QA passes in normal mode and with the look-ahead refused.

## Live checks at 00:16Z on 2026-12-07 (e2e account, 51205f5)

**Tailor chip-steer gate (6 jobs, 18 chips)**
- Chip outcomes:
  - 6 became a rewrite;
  - 10 showed "No evidence" without calling the model;
  - 2 were not rewritten.
- All 9 /steer calls returned 200.
- Cost: Cerebras 979 micro-USD, Gemini 2,211 micro-USD (about 0.25p).
- More than half the chips have no CV evidence. That points at chip choice, which is follow-up work.

**Cover live script: FAIL**
- Part of the failure is the script, which predates the user-driven write-on.
- Part is real:
  - the toolbar row overlaps the requirement map;
  - the job axis is missing from the fan on live.
- These are being fixed in lane clive4 (`.tsf/briefs/cover-live-4.md`).

## Cover live 4 and search supply 2, live 7243493 (2026-12-07)

**Cover live script on the e2e account: PASS**
- The script now drives the cover by dragging the knob.
- Checks that pass:
  - the count and requirement pins;
  - the double-click reveal of boxes;
  - pin evidence, and adding a box from a pin;
  - the ad axis is first in the fan, and tagged;
  - steered versions, and restoring an earlier one;
  - no invented numbers.
- Fixes in this release:
  - the toolbar is kept off the requirement map;
  - job axes lead the fan once known;
  - the box count updates after a reveal at the letter's end;
  - sample realisation is seeded.

**Ingest**
- A rate-limited Workday board now backs off 1 h → 4 h → 12 h → 24 h (honouring Retry-After), with 10 s spacing per host, and the back-off holds past the source interval.
- Signal feeds are marked as signals.
- A cold Oracle poll can close jobs from the full listing, with unread ads kept open and two misses needed before a close.
- Source health reports the listed size.

## Search precision 5, live 248930d (2026-12-07)

**Role gate:** a job's title role family now decides before its vector rank (`rolefamily.go`).

**Live, on the 12 health queries:**
- Wrong-role jobs among the visible role jobs: 3 of 9 → 0 of 8.
- Older fold: 0 wrong of 45, with 1 borderline.

**Eval:** P@10 / nDCG / MRR went from 0.75 / 0.84 / 0.90 to 0.76 / 0.85 / 0.90. No query got worse.

**CI:**
- `make test-go` was skipping router, matcher and api, because the `ls` guard failed.
- With those running again, CI turned up three tests that only fail on CI's setup: two golden files that depended on the CPU architecture, and one comparison that differed between Go versions. All three are fixed and checked on arm64, amd64 and Go 1.26.
