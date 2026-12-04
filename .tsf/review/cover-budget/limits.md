# Cover budget: measured limits, timings and cost (2026-12-04)

All live calls used the wl-e2e account and its fictional CV, or the tailor's fake store with a fictional CV and job. The
saved cover each walk left on wl-e2e (`tailorings/{uid}__14a4c7d22b143e88`, field `cover`) was removed afterwards.

## Cerebras limits (response headers, one synthetic call)

| Header | Limit |
|---|---|
| requests per minute | 450 |
| requests per hour | 27,000 |
| requests per day | 648,000 |
| tokens per minute | 150,000 |
| tokens per hour | 9,000,000 |
| tokens per day | 216,000,000 |

- The responses carry `remaining` headers but no `reset` header. The gate (`services/tailor/fast.py`) therefore:
  - follows `remaining-requests-minute` and `remaining-tokens-minute` while they are fresh;
  - on a 429, waits for `retry-after` (10 s if absent, 60 s at most).
- `CEREBRAS_RPM=60` and `CEREBRAS_PER_SECOND=5` are only fallback ceilings.
- Money binds, not rate.

## Step 1: one timed live rewrite on the deployed tailor (tailor-00024-zdc, 02:1xZ)

These are rewrites past the knob through `POST /cover/{id}/stream` with the first paragraph kept, as wl-e2e.

| Run | Provider | Server first token | Client first word | Server total | Client total |
|---|---|---|---|---|---|
| 1 | cerebras | 333 ms | 892 ms | 4,846 ms | 5,467 ms |
| 2 | cerebras | 278 ms | 521 ms | 10,900 ms | 11,290 ms |

Earlier, at 01:16Z on the same revision:
- The first stream in a fresh process waited 4.3 s for headers (server first token 727 ms). The cold hop is building the clients, which `/cover/warm` now does while the tab opens.
- Warm: first token 405 ms, first word at the client 685 ms.
- The draft on Gemini: first token 463 ms, first word 834 ms.

The total is mostly claim checks, which ran one paragraph after another (see "After").

## Per hop, before and after (live models, `timing.hops`, ms from request arrival)

| Stream | setup | provider call | first token | first word out | checks tail | done |
|---|---|---|---|---|---|---|
| Draft (Gemini, with research) before | 0 | 2,988 | 3,441 | 3,636 | 4,288 | 9,166 |
| Draft after | 0 | 3,487 | 3,829 | 3,950 | 734 | 6,415 |
| Release on a pre-written stop before | 0 | 0 | (cache) | 1 | 102,719 | 102,739 |
| Release on a pre-written stop after | 0 | 0 | (cache) | 0 | 5,606 | 5,614 |
| Release on a new stop (Cerebras) before | 0 | 0 | 337 | 346 | 6,401 | 7,407 |
| Release on a new stop after | 0 | 0 | 289 | 293 | 938 | 1,698 |
| Release on the Gemini fallback before | 0 | 0 | 393 | 423 | 3,523 | 5,057 |
| Release on the Gemini fallback after | 0 | 0 | 449 | 490 | 948 | 2,889 |

- **First token to first word out** is under 120 ms in every case: the claim check no longer holds words back.
- **What "after" changed:** the paragraph checks run side by side (4 at once, results still in order). The stream's end waits at most 20 s for them; a paragraph whose check is late is left unmarked, and done is not held.
- **"Before" in the pre-written row:** one stalled Gemini check call held done for 100 s.
- **Request arrival to the provider call** is 0 ms on a warm process. The draft's 3 to 3.5 s there is the company research (Gemini with grounding), cached for 7 days per company.
- **Pre-writes on Cerebras** took 477 to 934 ms each.

## Cost per letter session (from the settled usage tokens)

One session:
- a Gemini draft with research;
- two stops pre-written on Cerebras;
- a release on a pre-written stop;
- a release on a new Cerebras stop;
- a release on the Gemini fallback;
- every claim check.

| | micro-USD |
|---|---|
| Gemini (draft, research, claim checks, fallback) | 64,649 (first run: 107,918 with the stalled check) |
| Cerebras (3 calls) | 5,644 (first run: 7,444) |
| Session | about USD 0.07 |

- This confirms the ~$0.07 estimate.
- Cerebras is under a tenth of it: about USD 0.002 a call.
- At `FAST_MONTHLY_MICRO_USD=2200000`, the Cerebras cap covers far more than 30 letters. The Gemini side (draft, research, checks) is what the cost estimate rests on.

## 60 FPS trace (6x CPU, heavy mock with a ~540-word letter, 1512x982)

Each run: the knob drag, the pull, and the future-knob drag that now fires the pre-writes. "Slow frames" counts frames
over 16.7 ms.

| Build | Knob drag: slow frames / max | Pull | Future knob: slow frames / max |
|---|---|---|---|
| HEAD without this change (2 runs) | 2, 2 / 33 ms | 0 / 16.8 ms | 2, 4 / 33 to 50 ms |
| This change, onSteer made lazy (3 runs) | 2 to 3 / 33 ms | 0 / 16.8 ms | 3 to 5 / 33 to 67 ms (one 67) |

- **Not a regression, but not 60 FPS either:** the 60 FPS rule is not met in either build.
- **What the slow frames are:** the same single dropped frames, one of them always at 633 ms, when the future knob spawns.
- **Where the time goes:** in a CPU profile of the future-knob step, JS is under 0.4 s of about 5 s. The rest is native style, layout and paint. The pre-write path does no work until the snapped stop changes.
- **The playhead's source colour** is a colour and animation-speed change only, with no layout.
- **Every run ended with `data-source="cache"`:** the release after the drag was served from the pre-written stop.

## Company research on job open (follow-up, live models, fake store)

The job stage calls `POST /cover/{id}/research` after a 1.2 s dwell, through `useCompanyResearch` in `web/src/lib/coverresearch.ts`. The tailor starts the 7-day-cached search behind the scenes. A draft that arrives while the search is still running waits for it rather than paying for a second search.

| Open to Write | Research wait in the draft | First word | Done |
|---|---|---|---|
| None (before) | 2,988 to 3,487 ms | 3,636 to 3,950 ms | 6,415 to 9,166 ms |
| 1.5 s | 2,035 ms (the search was still running) | 2,548 ms | 5,612 ms |
| 4.5 s | 253 ms | 784 ms | 3,380 ms |

Limits on the search:
- At most 30 an hour per user (api).
- Each search counts as one cover call; it starts only while over half of the day's cover calls are left (tailor).
- Once per job per page load (web).

## Frames follow-up (6x CPU, heavy mock; load average 7 to 10 from other lanes, so counts vary by run)

| Step | Before (3 runs) | After (4 runs) |
|---|---|---|
| Knob drag: slow frames | 2 to 8 | 0, 0, 1, 2 (only at the drag's start or one stray) |
| Pull | 0 | 0 to 1 |
| Future knob | 3 to 8, max 33 to 67 ms | 2 to 5, max 33 to 50 ms |

What changed:
1. **The writer's ResizeObserver (`writer.ts`) now acts only on a new width or font.** The text grows a line at a time as the knob reveals it, and every line re-broke the whole letter mid-drag. That was about 200 ms of each drag's slow frames, and it cleared the box cache, which forced layout reads in the cursor rAF.
2. **The future knob's size is measured once, a frame after it spawns (`futureknobs.ts`).** Reading `offsetWidth` right after the append forced a 7.7 ms layout inside the spawn frame.
3. **The future-knob HUD patches its SVG nodes in place (`patch.ts`)** instead of replacing them on every pointer move.

Left:
- **The spawn frame (about 650 ms, one frame of 33 to 50 ms):** its JS is about 8 ms, 6 of it the hold-sweep sound building its Web Audio nodes. The rest is native style, layout and paint, which a 6x-throttled, loaded machine cannot separate further.
- **One major GC (about 32 ms)** in some future-knob runs.
